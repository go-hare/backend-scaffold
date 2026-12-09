package service_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"maps"
	"strings"
	"testing"
	"time"

	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/services/demo/logic/item"
	"example.com/backend-scaffold/services/demo/logic/item/dto"
	"example.com/backend-scaffold/services/demo/service"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/connpool"
	remotepool "github.com/cloudwego/kitex/pkg/remote/connpool"
	"github.com/cloudwego/kitex/server"
)

type errorLogic struct{ item.Logic }

func (errorLogic) Create(_ context.Context, req dto.CreateRequest) (dto.ItemResponse, error) {
	if req.Name == "internal" {
		return dto.ItemResponse{}, errors.New("private database SQL/DSN")
	}
	return dto.ItemResponse{}, fmt.Errorf("业务调用失败: %w", errno.New(http.StatusBadRequest, "INVALID_NAME", "名称无效").
		WithMetadata(map[string]string{"field": "name", "reason": "metadata-value", "private-metadata": "private-value"}).
		WithCause(errors.New("private-cause")))
}

func (errorLogic) Delete(context.Context, dto.DeleteRequest) error { return nil }

func TestErrnoSurvivesGeneratedRPCClient(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	qps := 0
	opts, err := boot.KitexServerOptionsFrom(boot.KitexServerSpec{ServiceName: "business-error-test", Addr: listener.Addr().String(), MaxQPS: &qps})
	if err != nil {
		t.Fatal(err)
	}
	opts = append(opts, server.WithListener(listener), server.WithExitWaitTime(time.Second))
	srv := demoservice.NewServer(service.New(errorLogic{}), opts...)
	done := make(chan error, 1)
	go func() { done <- srv.Run() }()
	t.Cleanup(func() {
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
	clientOpts, err := boot.KitexClientOptionsFrom(boot.KitexClientSpec{DirectAddr: listener.Addr().String(), DisableFailureRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	pool := remotepool.NewLongPool("business-error-test", *connpool.CheckPoolConfig(connpool.IdleConfig{}))
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	clientOpts = append(clientOpts, client.WithConnPool(pool))
	cli, err := demoservice.NewClient("business-error-test", clientOpts...)
	if err != nil {
		t.Fatal(err)
	}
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
	if err := cli.Delete(ctx, "success"); err != nil {
		t.Fatalf("void 成功没有返回实际 nil: %T %v", err, err)
	}
	for _, tc := range []struct {
		name     string
		code     int32
		reason   string
		msg      string
		metadata map[string]string
	}{
		{"business", http.StatusBadRequest, "INVALID_NAME", "名称无效", map[string]string{"field": "name", "reason": "metadata-value", "private-metadata": "private-value"}},
		{"internal", http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cli.Create(ctx, tc.name)
			domain, ok := err.(*errno.Error)
			if !ok || domain.Code != tc.code || domain.Reason != tc.reason || domain.Message != tc.msg || !maps.Equal(domain.Metadata, tc.metadata) {
				t.Fatalf("生成客户端未返回完整 errno: %T %+v", err, err)
			}
			if strings.Contains(err.Error(), "private-cause") || strings.Contains(err.Error(), "private database") {
				t.Fatal("服务端 cause 跨越网络")
			}
		})
	}
}
