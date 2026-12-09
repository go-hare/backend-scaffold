package boot_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	kitexclient "github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	"github.com/opentracing/opentracing-go"
	"github.com/uber/jaeger-client-go"

	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	"example.com/backend-scaffold/pkg/middleware"
)

type tracedPing struct {
	demo.DemoService
	contexts chan opentracing.SpanContext
}

func (p *tracedPing) Create(ctx context.Context, name string) (*demo.Item, error) {
	p.contexts <- opentracing.SpanFromContext(ctx).Context()
	return &demo.Item{Name: name}, nil
}

// 使用真实 Jaeger tracer，验证仅一方启用 Tracing 时 RPC 仍可调用。
func TestJaegerOptionalTracingRPC(t *testing.T) {
	for _, tc := range []struct {
		name               string
		serverOn, clientOn bool
	}{
		{"both", true, true}, {"server-only", true, false}, {"client-only", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := opentracing.GlobalTracer()
			defer opentracing.SetGlobalTracer(previous)
			collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) }))
			defer collector.Close()
			config := boot.JaegerConf{Endpoint: collector.URL + "/api/traces"}
			opentracing.SetGlobalTracer(opentracing.NoopTracer{})
			if tc.serverOn {
				closer, err := boot.InitJaeger("test-server", config)
				if err != nil {
					t.Fatal(err)
				}
				defer closer.Close()
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			zero := 0
			options, err := boot.KitexServerOptionsFrom(boot.KitexServerSpec{ServiceName: "test-server", Addr: listener.Addr().String(), MaxQPS: &zero})
			if err != nil {
				listener.Close()
				t.Fatal(err)
			}
			options = append(options, server.WithListener(listener), server.WithExitWaitTime(time.Second))
			handler := &tracedPing{contexts: make(chan opentracing.SpanContext, 16)}
			srv := demoservice.NewServer(handler, options...)
			done := make(chan error, 1)
			go func() { done <- srv.Run() }()
			defer func() {
				if err := srv.Stop(); err != nil {
					t.Error(err)
				}
				select {
				case err := <-done:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(3 * time.Second):
					t.Error("RPC server did not exit")
				}
			}()
			opentracing.SetGlobalTracer(opentracing.NoopTracer{})
			if tc.clientOn {
				closer, err := boot.InitJaeger("test-client", config)
				if err != nil {
					t.Fatal(err)
				}
				defer closer.Close()
			}
			clientOptions, err := boot.KitexClientOptionsFrom(boot.KitexClientSpec{DirectAddr: listener.Addr().String(), DisableFailureRetry: true})
			if err != nil {
				t.Fatal(err)
			}
			clientOptions = append(clientOptions, kitexclient.WithShortConnection())
			client, err := demoservice.NewClient("test-server", clientOptions...)
			if err != nil {
				t.Fatal(err)
			}
			root := opentracing.StartSpan("request")
			defer root.Finish()
			ctx, cancel := context.WithTimeout(opentracing.ContextWithSpan(context.Background(), root), 5*time.Second)
			defer cancel()
			for {
				response, err := client.Create(ctx, "hello")
				if err == nil {
					if response.Name != "hello" {
						t.Fatal("business response changed")
					}
					break
				}
				if ctx.Err() != nil {
					t.Fatalf("mixed tracing RPC failed: %v", err)
				}
				time.Sleep(10 * time.Millisecond)
			}
			remote := <-handler.contexts
			if tc.serverOn {
				remoteContext, ok := remote.(jaeger.SpanContext)
				if !ok || !remoteContext.IsValid() {
					t.Fatal("server did not create a valid Jaeger span")
				}
				if tc.clientOn {
					rootContext := root.Context().(jaeger.SpanContext)
					if remoteContext.TraceID() != rootContext.TraceID() || remoteContext.ParentID() == 0 {
						t.Fatal("RPC did not propagate its parent trace")
					}
				}
			} else if _, ok := remote.(jaeger.SpanContext); ok {
				t.Fatal("unconfigured server unexpectedly enabled Jaeger")
			}
		})
	}
}

func TestHertzToKitexTracePropagation(t *testing.T) {
	previous := opentracing.GlobalTracer()
	t.Cleanup(func() { opentracing.SetGlobalTracer(previous) })
	reports := make(chan int64, 8)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			t.Errorf("read Jaeger report: %v", err)
		}
		reports <- n
		w.WriteHeader(http.StatusAccepted)
	}))
	defer collector.Close()
	closer, err := boot.InitJaeger("test-gateway", boot.JaegerConf{Endpoint: collector.URL + "/api/traces"})
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	serverOptions, err := boot.KitexServerOptionsFrom(boot.KitexServerSpec{
		ServiceName: "test-rpc", Addr: listener.Addr().String(), MaxQPS: &zero,
	})
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	serverOptions = append(serverOptions, server.WithListener(listener), server.WithExitWaitTime(time.Second))
	pingHandler := &tracedPing{contexts: make(chan opentracing.SpanContext, 1)}
	rpcServer := demoservice.NewServer(pingHandler, serverOptions...)
	done := make(chan error, 1)
	go func() { done <- rpcServer.Run() }()
	defer func() {
		if err := rpcServer.Stop(); err != nil {
			t.Error(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("RPC server did not exit")
		}
	}()

	clientOptions, err := boot.KitexClientOptionsFrom(boot.KitexClientSpec{
		DirectAddr: listener.Addr().String(), DisableFailureRetry: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	clientOptions = append(clientOptions, kitexclient.WithShortConnection())
	client, err := demoservice.NewClient("test-rpc", clientOptions...)
	if err != nil {
		t.Fatal(err)
	}

	c := app.NewContext(0)
	c.Request.Header.SetMethod("GET")
	c.Request.SetRequestURI("/ping")
	c.SetFullPath("/ping")
	var httpSpanContext opentracing.SpanContext
	var responseMessage string
	var callErr error
	c.SetHandlers(app.HandlersChain{func(ctx context.Context, c *app.RequestContext) {
		httpSpanContext = opentracing.SpanFromContext(ctx).Context()
		response, err := client.Create(ctx, "from-http")
		if err != nil {
			callErr = err
			c.SetStatusCode(consts.StatusInternalServerError)
			return
		}
		responseMessage = response.GetName()
		c.SetStatusCode(consts.StatusOK)
	}})
	middleware.HertzTracing()(context.Background(), c)
	if callErr != nil {
		t.Fatalf("HTTP-context Kitex call failed: %v", callErr)
	}
	if responseMessage != "from-http" {
		t.Fatalf("business response=%q", responseMessage)
	}

	gatewayContext, ok := httpSpanContext.(jaeger.SpanContext)
	if !ok || !gatewayContext.IsValid() {
		t.Fatalf("HTTP entry span is invalid: %T", httpSpanContext)
	}
	remote := <-pingHandler.contexts
	remoteContext, ok := remote.(jaeger.SpanContext)
	if !ok || !remoteContext.IsValid() {
		t.Fatalf("RPC server did not receive a Jaeger span context: %T", remote)
	}
	if remoteContext.TraceID() != gatewayContext.TraceID() || remoteContext.ParentID() == 0 {
		t.Fatal("HTTP entry trace context was not propagated through Kitex")
	}

	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case size := <-reports:
		if size == 0 {
			t.Fatal("Jaeger collector received an empty trace report")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no trace data was exported to Jaeger")
	}
}
