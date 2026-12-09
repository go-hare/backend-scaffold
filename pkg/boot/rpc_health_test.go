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

	"github.com/cloudwego/kitex/server"

	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
)

func TestRPCHealthReadiness(t *testing.T) {
	var pingErr error
	pingCalls := 0
	h := &rpcHealth{ping: func(ctx context.Context) error {
		pingCalls++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > time.Second {
			t.Fatal("database ping must have a bounded deadline")
		}
		return pingErr
	}}
	mux := h.mux()
	request := func(path string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Fatalf("%s status = %d, want %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	request("/ready", http.StatusServiceUnavailable)
	request("/api/health", http.StatusOK)
	if pingCalls != 0 {
		t.Fatal("database must not be checked before RPC starts or for liveness")
	}
	h.started.Store(true)
	request("/ready", http.StatusOK)
	pingErr = errors.New("private database connection details")
	if body := request("/ready", http.StatusServiceUnavailable); strings.Contains(body, pingErr.Error()) {
		t.Fatal("readiness response leaked connection details")
	}
	request("/api/health", http.StatusOK)
	h.started.Store(false)
	request("/ready", http.StatusServiceUnavailable)
	if pingCalls != 2 {
		t.Fatalf("unexpected database ping calls: %d", pingCalls)
	}
	request("/unknown", http.StatusNotFound)
}

func TestRPCHealthDatabaseTimeout(t *testing.T) {
	h := &rpcHealth{ping: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	h.started.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	h.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ready", nil).WithContext(ctx))
	if w.Code != http.StatusServiceUnavailable || ctx.Err() == nil {
		t.Fatalf("timeout status = %d, context error = %v", w.Code, ctx.Err())
	}
}

func TestRPCHealthListener(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	defer listener.Close()
	if _, err := StartRPCHealth(RPCHealthConf{Addr: addr}, func(context.Context) error { return nil }); err == nil {
		t.Fatal("occupied health port must fail startup")
	}
	stop, err := StartRPCHealth(RPCHealthConf{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop()
}

type rpcHealthPing struct{ demo.DemoService }

func (*rpcHealthPing) Ping(context.Context) (*demo.PingResponse, error) {
	return &demo.PingResponse{Message: "ok"}, nil
}

func TestRPCHealthKitexLifecycle(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := reserved.Addr().String()
	_ = reserved.Close()
	var databaseDown atomic.Bool
	stopHealth, err := StartRPCHealth(RPCHealthConf{Addr: addr}, func(context.Context) error {
		if databaseDown.Load() {
			return errors.New("test database unavailable")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopHealth)
	client := &http.Client{Timeout: 2 * time.Second}
	status := func(path string) int {
		t.Helper()
		resp, err := client.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if status("/ready") != http.StatusServiceUnavailable || status("/api/health") != http.StatusOK {
		t.Fatal("HTTP health must be live but not ready before RPC starts")
	}
	rpcListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	exit := make(chan error, 1)
	srv := demoservice.NewServer(&rpcHealthPing{}, server.WithListener(rpcListener), server.WithExitSignal(func() <-chan error { return exit }))
	done := make(chan error, 1)
	go func() { done <- srv.Run() }()
	stopped := false
	stopRPC := func() {
		t.Helper()
		if stopped {
			return
		}
		exit <- nil
		select {
		case err := <-done:
			stopped = true
			if err != nil {
				t.Errorf("stop RPC: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("RPC did not stop")
		}
	}
	t.Cleanup(stopRPC)
	deadline := time.Now().Add(3 * time.Second)
	for status("/ready") != http.StatusOK {
		if time.Now().After(deadline) {
			t.Fatal("Kitex start hook did not make health ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	databaseDown.Store(true)
	if status("/ready") != http.StatusServiceUnavailable || status("/api/health") != http.StatusOK {
		t.Fatal("database failure must affect readiness only")
	}
	databaseDown.Store(false)
	if status("/ready") != http.StatusOK {
		t.Fatal("readiness must recover with database connectivity")
	}
	stopRPC()
	if status("/ready") != http.StatusServiceUnavailable {
		t.Fatal("Kitex shutdown hook must clear readiness")
	}
}
