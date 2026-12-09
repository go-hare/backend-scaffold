package boot_test

import (
	"context"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	"github.com/opentracing/opentracing-go"
	"github.com/uber/jaeger-client-go/thrift"
	jaegerthrift "github.com/uber/jaeger-client-go/thrift-gen/jaeger"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestRealHTTPToRPCCollectorTraceAndFlush(t *testing.T) {
	previous := opentracing.GlobalTracer()
	defer opentracing.SetGlobalTracer(previous)
	var mu sync.Mutex
	var batches []*jaegerthrift.Batch
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buffer := thrift.NewTMemoryBuffer()
		io.Copy(buffer, r.Body)
		batch := new(jaegerthrift.Batch)
		if err := batch.Read(context.Background(), thrift.NewTBinaryProtocolTransport(buffer)); err != nil {
			t.Error(err)
			http.Error(w, "invalid thrift", 400)
			return
		}
		mu.Lock()
		batches = append(batches, batch)
		mu.Unlock()
		w.WriteHeader(202)
	}))
	defer collector.Close()
	conf := boot.JaegerConf{Endpoint: collector.URL + "/api/traces"}
	rpcCloser, err := boot.InitJaeger("collector-rpc", conf)
	if err != nil {
		t.Fatal(err)
	}
	defer rpcCloser.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	opts, err := boot.KitexServerOptionsFrom(boot.KitexServerSpec{ServiceName: "collector-rpc", Addr: listener.Addr().String(), MaxQPS: &zero})
	if err != nil {
		t.Fatal(err)
	}
	opts = append(opts, server.WithListener(listener), server.WithExitWaitTime(time.Second))
	srv := demoservice.NewServer(&tracedPing{contexts: make(chan opentracing.SpanContext, 16)}, opts...)
	rpcDone := make(chan error, 1)
	go func() { rpcDone <- srv.Run() }()
	defer func() {
		srv.Stop()
		select {
		case <-rpcDone:
		case <-time.After(3 * time.Second):
			t.Error("RPC 未退出")
		}
	}()
	httpCloser, err := boot.InitJaeger("collector-http", conf)
	if err != nil {
		t.Fatal(err)
	}
	defer httpCloser.Close()
	clientOpts, err := boot.KitexClientOptionsFrom(boot.KitexClientSpec{DirectAddr: listener.Addr().String(), DisableFailureRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	clientOpts = append(clientOpts, client.WithShortConnection())
	cli, err := demoservice.NewClient("collector-rpc", clientOpts...)
	if err != nil {
		t.Fatal(err)
	}
	httpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h, err := boot.NewHertz(boot.HertzOptions{Listener: httpListener, Addr: httpListener.Addr().String(), TracingEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	h.GET("/trace", func(ctx context.Context, c *app.RequestContext) {
		result, err := cli.Create(ctx, "through-real-http")
		if err != nil {
			c.String(503, "RPC unavailable")
			return
		}
		c.String(200, result.Name)
	})
	ctx, cancel := context.WithCancel(context.Background())
	httpDone := make(chan error, 1)
	go func() { httpDone <- boot.RunHertz(ctx, h) }()
	stopped := false
	defer func() {
		if !stopped {
			cancel()
			select {
			case <-httpDone:
			case <-time.After(7 * time.Second):
				h.Close()
				t.Error("HTTP 未退出")
			}
		}
	}()
	httpClient := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: time.Second}
	defer httpClient.CloseIdleConnections()
	deadline := time.Now().Add(3 * time.Second)
	for {
		response, err := httpClient.Get("http://" + httpListener.Addr().String() + "/trace")
		if err == nil {
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode == 200 && string(body) == "through-real-http" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("真实 HTTP->RPC 请求未成功: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
	httpClient.CloseIdleConnections()
	cancel()
	err = <-httpDone
	stopped = true
	if err != nil {
		t.Fatal(err)
	}
	if err := httpCloser.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rpcCloser.Close(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, httpBatch := range batches {
		if httpBatch.Process.ServiceName != "collector-http" {
			continue
		}
		for _, entry := range httpBatch.Spans {
			if entry.OperationName != "HTTP GET" {
				continue
			}
			for _, rpcBatch := range batches {
				if rpcBatch.Process.ServiceName != "collector-rpc" {
					continue
				}
				for _, remote := range rpcBatch.Spans {
					if remote.TraceIdHigh == entry.TraceIdHigh && remote.TraceIdLow == entry.TraceIdLow {
						found = true
					}
				}
			}
		}
	}
	if !found {
		t.Fatal("collector 未收到同 trace 的真实 HTTP 和 RPC spans，或 Close 未 flush")
	}
}
