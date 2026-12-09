package boot

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/kitex/pkg/limiter"
	"github.com/cloudwego/kitex/server"

	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
)

type observedConnectionLimiter struct {
	limiter.ConcurrencyLimiter
	accepted atomic.Int64
}

func (l *observedConnectionLimiter) Acquire(ctx context.Context) bool {
	allowed := l.ConcurrencyLimiter.Acquire(ctx)
	l.accepted.Add(1)
	return allowed
}

// TCP 探针不发送 RPC。关闭后必须释放配额，避免健康服务耗尽连接。
func TestKitexClosedHealthProbesReleaseConnectionQuota(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	options, err := KitexServerOptionsFrom(KitexServerSpec{ServiceName: "connection-probe-test", Addr: listener.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	connections := &observedConnectionLimiter{ConcurrencyLimiter: limiter.NewConnectionLimiter(2)}
	options = append(options, server.WithListener(listener), server.WithConcurrencyLimiter(connections), server.WithExitWaitTime(time.Second))
	srv := demoservice.NewServer(&qpsCountingPing{}, options...)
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
			t.Error("RPC server did not stop")
		}
	})
	for probe := range 5 {
		conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for {
			_, occupied := connections.Status(context.Background())
			if connections.accepted.Load() > int64(probe) && occupied == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("closed TCP probe %d still occupies %d connection slots", probe+1, occupied)
			}
			time.Sleep(time.Millisecond)
		}
	}
	// 被拒连接也增加计数。释放它不能影响仍在使用的两条连接。
	holds := make([]net.Conn, 0, 2)
	for range 2 {
		conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		holds = append(holds, conn)
		defer conn.Close()
	}
	waitConnectionCount(t, connections, 7, 2)
	rejected, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer rejected.Close()
	_ = rejected.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := rejected.Read(make([]byte, 1)); err == nil {
		t.Fatal("connection above the limit was not closed")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("connection above the limit remained open")
	}
	waitConnectionCount(t, connections, 8, 2)
	for _, conn := range holds {
		_ = conn.Close()
	}
	waitConnectionCount(t, connections, 8, 0)
}

func waitConnectionCount(t *testing.T, connections *observedConnectionLimiter, accepted int64, wantOccupied int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		_, occupied := connections.Status(context.Background())
		if connections.accepted.Load() >= accepted && occupied == wantOccupied {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("connection quota: accepted=%d occupied=%d; want accepted=%d occupied=%d", connections.accepted.Load(), occupied, accepted, wantOccupied)
		}
		time.Sleep(time.Millisecond)
	}
}
