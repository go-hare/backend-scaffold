package boot

import (
	"context"
	"example.com/backend-scaffold/gateway/handlers"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/errno"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	"math"
	"net"
	"testing"
	"time"
)

func TestRPCMaxQPSBoundaries(t *testing.T) {
	if got, err := ResolveRPCMaxQPS(nil); err != nil || got != 1000 {
		t.Fatalf("缺省额度=%d %v", got, err)
	}
	for _, value := range []int{-1, math.MaxInt32 + 1} {
		if _, err := ResolveRPCMaxQPS(&value); err == nil {
			t.Fatalf("接受非法额度 %d", value)
		}
	}
	for _, value := range []int{0, 1, 19, math.MaxInt32} {
		if got, err := ResolveRPCMaxQPS(&value); err != nil || got != value {
			t.Fatalf("额度=%d %v", got, err)
		}
	}
}

func TestFramedRateLimitKeepsConnectionAndRecovers(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	qps := 1
	opts, err := KitexServerOptionsFrom(KitexServerSpec{ServiceName: "framed-test", Addr: listener.Addr().String(), MaxQPS: &qps})
	if err != nil {
		t.Fatal(err)
	}
	handler := &qpsCountingPing{}
	opts = append(opts, server.WithListener(listener), server.WithExitWaitTime(time.Second))
	srv := demoservice.NewServer(handler, opts...)
	done := make(chan error, 1)
	go func() { done <- srv.Run() }()
	t.Cleanup(func() {
		srv.Stop()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("RPC 未退出")
		}
	})
	clientOpts, err := KitexClientOptionsFrom(KitexClientSpec{DirectAddr: listener.Addr().String(), DisableFailureRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	clientOpts = append(clientOpts, client.WithTransportProtocol(transport.Framed))
	cli, err := demoservice.NewClient("framed-test", clientOpts...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, err := cli.Create(ctx, "ready"); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(time.Millisecond)
	}
	_, err = cli.Create(ctx, "rejected")
	if !errno.IsRPCRateLimited(err) || errno.IsRPCRateLimited(context.DeadlineExceeded) {
		t.Fatalf("Framed 限流不可识别: %T %v", err, err)
	}
	if status, body := handlers.ErrorResponse(err); status != 503 || body.Code != errno.RateLimitedCode {
		t.Fatalf("真实Framed解码错误映射=%d %+v", status, body)
	}
	if handler.calls.Load() != 0 {
		t.Fatal("拒绝请求进入了业务")
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := cli.Create(ctx, "recovered"); err != nil {
		t.Fatalf("限流后连接未恢复: %v", err)
	}
	if handler.calls.Load() != 1 {
		t.Fatal("业务调用数不符")
	}
}
