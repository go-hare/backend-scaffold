package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/backend-scaffold/gateway/config"
	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/pkg/response"
	"example.com/backend-scaffold/services/demo/logic/item"
	"example.com/backend-scaffold/services/demo/logic/item/dto"
	"example.com/backend-scaffold/services/demo/service"
	"github.com/cloudwego/hertz/pkg/app"
	hertz "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	kitex "github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/cloudwego/kitex/pkg/connpool"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/cloudwego/kitex/pkg/remote"
	remotepool "github.com/cloudwego/kitex/pkg/remote/connpool"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
)

type rpcErrorLogic struct{ item.Logic }

func (rpcErrorLogic) Create(_ context.Context, req dto.CreateRequest) (dto.ItemResponse, error) {
	switch req.Name {
	case "internal":
		return dto.ItemResponse{}, errors.New("private database SQL/DSN")
	case "missing":
		return dto.ItemResponse{}, errno.New(http.StatusNotFound, "", "商品不存在").
			WithMetadata(map[string]string{"private-store-id": "42"}).
			WithCause(errors.New("private-store-id"))
	default:
		return dto.ItemResponse{}, fmt.Errorf("业务调用失败: %w", errno.New(http.StatusBadRequest, "INVALID_NAME", "名称无效").
			WithMetadata(map[string]string{"field": "name", "reason": "metadata-value", "private-metadata": "private-value"}).
			WithCause(errors.New("private-cause")))
	}
}

type rpcConnections struct {
	mu    sync.Mutex
	conns []net.Conn
}

func (c *rpcConnections) OnActive(ctx context.Context, conn net.Conn) (context.Context, error) {
	c.mu.Lock()
	c.conns = append(c.conns, conn)
	c.mu.Unlock()
	return ctx, nil
}

func (*rpcConnections) OnRead(ctx context.Context, _ net.Conn) (context.Context, error) {
	return ctx, nil
}

func (*rpcConnections) OnInactive(ctx context.Context, _ net.Conn) context.Context {
	return ctx
}

func (*rpcConnections) OnMessage(ctx context.Context, _, _ remote.Message) (context.Context, error) {
	return ctx, nil
}

func (c *rpcConnections) close() {
	c.mu.Lock()
	conns := append([]net.Conn(nil), c.conns...)
	c.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

func startRPCServer(t *testing.T, handler demo.DemoService, maxQPS int) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	opts, err := boot.KitexServerOptionsFrom(boot.KitexServerSpec{ServiceName: "rpc-boundary-test", Addr: listener.Addr().String(), MaxQPS: &maxQPS})
	if err != nil {
		t.Fatal(err)
	}
	connections := &rpcConnections{}
	opts = append(opts, server.WithListener(listener), server.WithExitWaitTime(time.Second), server.WithBoundHandler(connections))
	srv := demoservice.NewServer(handler, opts...)
	done := make(chan error, 1)
	go func() { done <- srv.Run() }()
	t.Cleanup(func() {
		connections.close()
		if err := srv.Stop(); err != nil {
			t.Error(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("测试RPC服务未退出")
		}
	})
	return listener.Addr().String()
}

func newRPCClient(t *testing.T, addr string) demoservice.Client {
	t.Helper()
	cli, err := New(config.Config{RPC: boot.RPCConf{Name: "rpc-boundary-test", Addr: addr, TimeoutMS: 2000, ConnectTimeoutMS: 1000, DisableFailureRetry: true}})
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

func TestNewNormalizesBusinessErrorsBeforeHTTP(t *testing.T) {
	addr := startRPCServer(t, service.New(rpcErrorLogic{}), 0)
	cli := newRPCClient(t, addr)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, err := cli.Ping(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("测试RPC服务未就绪")
		case <-time.After(time.Millisecond):
		}
	}
	h := hertz.New()
	h.GET("/items/:name", func(ctx context.Context, c *app.RequestContext) {
		result, err := cli.Create(ctx, c.Param("name"))
		response.Reply(c, result, err)
	})
	for _, tc := range []struct {
		name       string
		code       int32
		reason     string
		message    string
		metadata   map[string]string
		httpReason string
		httpMsg    string
	}{
		{"business", http.StatusBadRequest, "INVALID_NAME", "名称无效", map[string]string{"field": "name", "reason": "metadata-value", "private-metadata": "private-value"}, "INVALID_NAME", "名称无效"},
		{"internal", http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误", nil, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"missing", http.StatusNotFound, "", "商品不存在", map[string]string{"private-store-id": "42"}, "NOT_FOUND", "商品不存在"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cli.Create(ctx, tc.name)
			domain, ok := err.(*errno.Error)
			if !ok || domain.Code != tc.code || domain.Reason != tc.reason || domain.Message != tc.message || !maps.Equal(domain.Metadata, tc.metadata) {
				t.Fatalf("New入口未统一真实RPC错误: %T %+v", err, err)
			}
			if strings.Contains(err.Error(), "private-cause") || strings.Contains(err.Error(), "private database") {
				t.Fatal("服务端 cause 跨越网络")
			}
			w := ut.PerformRequest(h.Engine, http.MethodGet, "/items/"+tc.name, nil)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"code": float64(tc.code), "reason": tc.httpReason, "msg": tc.httpMsg}
			if w.Code != int(tc.code) || !reflect.DeepEqual(body, want) {
				t.Fatalf("真实RPC的HTTP响应=%d %s", w.Code, w.Body.String())
			}
			for _, private := range []string{"metadata", "cause", "private", "SQL/DSN"} {
				if strings.Contains(w.Body.String(), private) {
					t.Fatalf("HTTP响应暴露内部详情: %s", w.Body.String())
				}
			}
		})
	}
}

type timeoutHandler struct {
	demo.DemoService
	release <-chan struct{}
}

func (*timeoutHandler) Ping(context.Context) (*demo.PingResponse, error) {
	return &demo.PingResponse{Message: "ready"}, nil
}

func (h *timeoutHandler) Create(context.Context, string) (*demo.Item, error) {
	<-h.release
	return &demo.Item{Name: "completed"}, nil
}

func (h *timeoutHandler) Delete(context.Context, string) error {
	<-h.release
	return nil
}

func TestCallOptionTimeoutUsesCommonErrnoEntry(t *testing.T) {
	release := make(chan struct{})
	addr := startRPCServer(t, &timeoutHandler{release: release}, 0)
	t.Cleanup(func() { close(release) })
	cli := newRPCClient(t, addr)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, err := cli.Ping(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("测试RPC服务未就绪")
		case <-time.After(time.Millisecond):
		}
	}
	for _, tc := range []struct {
		name string
		call func(context.Context) error
	}{
		{"Create", func(ctx context.Context) error {
			_, err := cli.Create(ctx, "timeout", callopt.WithRPCTimeout(50*time.Millisecond))
			return err
		}},
		{"Delete", func(ctx context.Context) error {
			return cli.Delete(ctx, "timeout", callopt.WithRPCTimeout(50*time.Millisecond))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(ctx)
			if !errors.Is(err, kerrors.ErrRPCTimeout) {
				t.Fatalf("callopt 未产生真实 Kitex 超时: %T %v", err, err)
			}
			domain := errno.FromError(err)
			if domain.Code != http.StatusServiceUnavailable || domain.Reason != "SERVICE_UNAVAILABLE" || domain.Message != "下游服务暂不可用" || !errors.Is(domain, err) {
				t.Fatalf("真实超时没有经过统一入口: %+v", domain)
			}
			h := hertz.New()
			h.GET("/timeout", func(ctx context.Context, c *app.RequestContext) {
				response.Reply(c, nil, tc.call(ctx))
			})
			w := ut.PerformRequest(h.Engine, http.MethodGet, "/timeout", nil)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"code": float64(503), "reason": "SERVICE_UNAVAILABLE", "msg": "下游服务暂不可用"}
			if w.Code != http.StatusServiceUnavailable || !reflect.DeepEqual(body, want) {
				t.Fatalf("真实超时的HTTP响应=%d %s", w.Code, w.Body.String())
			}
		})
	}
}

type rateLimitHandler struct {
	demo.DemoService
	calls atomic.Int64
}

func (h *rateLimitHandler) Create(_ context.Context, name string) (*demo.Item, error) {
	if name != "ready" {
		h.calls.Add(1)
	}
	return &demo.Item{Name: name}, nil
}

func TestClientNormalizesRealRateLimits(t *testing.T) {
	for _, protocol := range []string{"TTHeaderFramed", "Framed"} {
		t.Run(protocol, func(t *testing.T) {
			handler := &rateLimitHandler{}
			addr := startRPCServer(t, handler, 1)
			var cli demoservice.Client
			if protocol == "TTHeaderFramed" {
				cli = newRPCClient(t, addr)
			} else {
				opts, err := boot.KitexClientOptionsFrom(boot.KitexClientSpec{DirectAddr: addr, DisableFailureRetry: true})
				if err != nil {
					t.Fatal(err)
				}
				pool := remotepool.NewLongPool("rpc-framed-boundary-test", *connpool.CheckPoolConfig(connpool.IdleConfig{}))
				t.Cleanup(func() {
					if err := pool.Close(); err != nil {
						t.Error(err)
					}
				})
				opts = append(opts, kitex.WithTransportProtocol(transport.Framed), kitex.WithConnPool(pool))
				raw, err := demoservice.NewClient("rpc-boundary-test", opts...)
				if err != nil {
					t.Fatal(err)
				}
				cli = raw
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for {
				if _, err := cli.Create(ctx, "ready"); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("测试RPC服务未就绪")
				case <-time.After(time.Millisecond):
				}
			}
			h := hertz.New()
			h.POST("/items", func(ctx context.Context, c *app.RequestContext) {
				result, err := cli.Create(ctx, "rejected")
				domain, ok := err.(*errno.Error)
				if !ok || domain.Code != http.StatusServiceUnavailable || domain.Reason != "RATE_LIMITED" || !errno.IsRPCRateLimited(domain) {
					t.Errorf("真实限流未统一为errno: %T %v", err, err)
				}
				response.Reply(c, result, err)
			})
			w := ut.PerformRequest(h.Engine, http.MethodPost, "/items", nil)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"code": float64(503), "reason": "RATE_LIMITED", "msg": "请求额度暂时耗尽，请稍后重试"}
			if w.Code != http.StatusServiceUnavailable || !reflect.DeepEqual(body, want) {
				t.Fatalf("真实限流的HTTP响应=%d %s", w.Code, w.Body.String())
			}
			if handler.calls.Load() != 0 {
				t.Fatal("拒绝请求进入了业务")
			}
			time.Sleep(1100 * time.Millisecond)
			if _, err := cli.Create(ctx, "recovered"); err != nil {
				t.Fatalf("限流恢复后调用失败: %v", err)
			}
			if handler.calls.Load() != 1 {
				t.Fatal("恢复后业务调用数不符")
			}
		})
	}
}
