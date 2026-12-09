package boot

import (
	"context"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/connpool"
	remotepool "github.com/cloudwego/kitex/pkg/remote/connpool"
	"github.com/cloudwego/kitex/server"

	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/errno"
)

type qpsCountingPing struct {
	demo.DemoService
	calls atomic.Int64
}

func (h *qpsCountingPing) Create(_ context.Context, name string) (*demo.Item, error) {
	if name != "ready" {
		h.calls.Add(1)
	}
	return &demo.Item{Name: name}, nil
}

func TestRPCQPSLimiterPreservesNonDecimalLimits(t *testing.T) {
	for _, qps := range []int{1, 5, 9, 19} {
		t.Run(strconv.Itoa(qps), func(t *testing.T) {
			limiter := NewRPCQPSLimiter(qps)
			ctx := context.Background()
			for i := range qps {
				if !limiter.Acquire(ctx) {
					t.Fatalf("配置额度=%d，只放行%d次", qps, i)
				}
			}
			if limiter.Acquire(ctx) {
				t.Fatalf("配置额度=%d，耗尽后仍放行", qps)
			}
		})
	}
}

func TestKitexServerQPSUsesConfiguredLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		qps        int
		wantReject bool
	}{
		{name: "最小额度拒绝超限", qps: 1, wantReject: true},
		{name: "低额度拒绝超限", qps: 5, wantReject: true},
		{name: "低额度上界拒绝超限", qps: 9, wantReject: true},
		{name: "非十倍数保留完整额度", qps: 19, wantReject: true},
		{name: "旧百次额度返回明确限流", qps: 100, wantReject: true},
		{name: "提高额度突破旧默认值", qps: 10000},
		{name: "零值关闭限流", qps: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = listener.Close() })
			opts, err := KitexServerOptionsFrom(KitexServerSpec{ServiceName: "qps-config-test", Addr: listener.Addr().String(), MaxQPS: &tc.qps})
			if err != nil {
				t.Fatal(err)
			}
			// Go net 传输层每 100ms 检查连接退出，测试关闭超时需覆盖此轮询周期。
			opts = append(opts, server.WithListener(listener), server.WithExitWaitTime(time.Second))
			handler := &qpsCountingPing{}
			srv := demoservice.NewServer(handler, opts...)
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
				case <-time.After(5 * time.Second):
					t.Error("测试RPC服务未退出")
				}
			})
			clientOptions, err := KitexClientOptionsFrom(KitexClientSpec{DirectAddr: listener.Addr().String(), DisableFailureRetry: true})
			if err != nil {
				t.Fatal(err)
			}
			// 先释放测试持有的长连接，再执行前面注册的服务清理，避免空闲连接阻塞退出。
			pool := remotepool.NewLongPool("qps-config-test", *connpool.CheckPoolConfig(connpool.IdleConfig{}))
			t.Cleanup(func() {
				if err := pool.Close(); err != nil {
					t.Error(err)
				}
			})
			clientOptions = append(clientOptions, client.WithConnPool(pool))
			cli, err := demoservice.NewClient("qps-config-test", clientOptions...)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			for {
				if _, err := cli.Create(ctx, "ready"); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("测试RPC服务未就绪")
				case <-time.After(10 * time.Millisecond):
				}
			}
			var accepted, rejected atomic.Int64
			var workers sync.WaitGroup
			start := make(chan struct{})
			// 以有限连接发送短突发，避免把监听队列溢出当作QPS拒绝。
			for range 12 {
				workers.Go(func() {
					<-start
					for range 10 {
						if _, err := cli.Create(ctx, "load"); err == nil {
							accepted.Add(1)
						} else {
							if !errno.IsRPCRateLimited(err) {
								t.Errorf("真实RPC拒绝不是明确限流：%v", err)
							}
							rejected.Add(1)
						}
					}
				})
			}
			close(start)
			workers.Wait()
			if got := rejected.Load(); (got > 0) != tc.wantReject {
				t.Fatalf("拒绝数=%d，期望出现拒绝=%v", got, tc.wantReject)
			}
			if tc.wantReject {
				time.Sleep(1100 * time.Millisecond)
				if _, err := cli.Create(ctx, "recovered"); err != nil {
					t.Fatalf("额度%d补充后真实RPC未恢复：%v", tc.qps, err)
				}
				accepted.Add(1)
			}
			if got := handler.calls.Load(); got != accepted.Load() {
				t.Fatalf("实际handler调用数=%d，成功回执数=%d", got, accepted.Load())
			}
			t.Logf("额度=%d，成功回执=%d，明确拒绝=%d，handler调用=%d", tc.qps, accepted.Load(), rejected.Load(), handler.calls.Load())
		})
	}
}
