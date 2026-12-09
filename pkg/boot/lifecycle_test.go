package boot

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHertzCancelsBlockedConsulRequestsAndClosesListener(t *testing.T) {
	for _, blocked := range []string{"注册", "注销"} {
		t.Run(blocked, func(t *testing.T) {
			entered, requestCanceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			registered := make(chan struct{})
			var present atomic.Bool
			consul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				register := r.URL.Path == "/v1/agent/service/register"
				deregister := strings.HasPrefix(r.URL.Path, "/v1/agent/service/deregister/")
				if register {
					present.Store(true)
					close(registered)
				} else if deregister {
					present.Store(false)
				}
				if (register && blocked == "注册") || (deregister && blocked == "注销") {
					close(entered)
					select {
					case <-r.Context().Done():
						close(requestCanceled)
					case <-release:
					}
				}
			}))
			defer consul.Close()
			defer close(release)
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			addr := listener.Addr().String()
			h, err := NewHertz(HertzOptions{Listener: listener, Addr: addr, ServiceName: "blocked-consul", ConsulEnable: true, ConsulAddr: consul.URL})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- RunHertz(ctx, h) }()
			if blocked == "注册" {
				select {
				case <-entered:
				case <-time.After(2 * time.Second):
					t.Fatal("未进入注册请求")
				}
			} else {
				select {
				case <-registered:
				case <-time.After(2 * time.Second):
					t.Fatal("未进入注册请求")
				}
				client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: time.Second}
				defer client.CloseIdleConnections()
				response, err := client.Get("http://" + addr + "/api/health")
				if err != nil {
					t.Fatal(err)
				}
				io.Copy(io.Discard, response.Body)
				response.Body.Close()
			}
			cancel()
			select {
			case err := <-done:
				want := context.Canceled
				if blocked == "注销" {
					want = context.DeadlineExceeded
				}
				if !errors.Is(err, want) {
					t.Fatalf("退出错误=%v，期望%v", err, want)
				}
			case <-time.After(7 * time.Second):
				h.Close()
				t.Fatal("Consul请求阻塞了退出")
			}
			select {
			case <-requestCanceled:
			case <-time.After(time.Second):
				t.Fatal("退出没有取消实际Consul请求")
			}
			if present.Load() {
				t.Fatal("退出没有回收可能已写入的注册")
			}
			if conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond); err == nil {
				conn.Close()
				t.Fatal("退出后listener仍可连接")
			}
		})
	}
}

func TestHertzFailedStartsCloseListenersAndDoNotRegisterLate(t *testing.T) {
	for _, scenario := range []string{"预取消", "端口占用", "注册失败"} {
		t.Run(scenario, func(t *testing.T) {
			var registrations atomic.Int32
			consul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/agent/service/register" {
					registrations.Add(1)
					if scenario == "注册失败" {
						http.Error(w, "test registration rejected", http.StatusInternalServerError)
					}
				}
			}))
			defer consul.Close()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			addr := listener.Addr().String()
			opt := HertzOptions{Addr: addr, ServiceName: "failed-start", ConsulEnable: true, ConsulAddr: consul.URL}
			if scenario != "端口占用" {
				opt.Listener = listener
			}
			h, err := NewHertz(opt)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "预取消" {
				cancel()
			}
			done := make(chan error, 1)
			go func() { done <- RunHertz(ctx, h) }()
			select {
			case err := <-done:
				if (err == nil) != (scenario == "预取消") {
					t.Fatalf("退出错误=%v，场景=%s", err, scenario)
				}
			case <-time.After(5 * time.Second):
				cancel()
				h.Close()
				t.Fatal("失败启动未退出")
			}
			if scenario == "端口占用" {
				listener.Close()
			}
			conn, dialErr := net.DialTimeout("tcp", addr, 100*time.Millisecond)
			if dialErr == nil {
				conn.Close()
				t.Fatal("退出后listener仍可连接")
			}
			probe, err := net.Listen("tcp", addr)
			if err != nil {
				t.Fatalf("退出后端口未释放: %v", err)
			}
			probe.Close()
			<-time.After(1100 * time.Millisecond)
			want := int32(0)
			if scenario == "注册失败" {
				want = 1
			}
			if got := registrations.Load(); got != want {
				t.Fatalf("注册次数=%d，期望%d，存在提前或延迟注册", got, want)
			}
		})
	}
}
