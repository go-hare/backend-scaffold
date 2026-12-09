package boot

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/opentracing/opentracing-go"
	"github.com/uber/jaeger-client-go"
	"github.com/uber/jaeger-client-go/thrift"
	jaegerthrift "github.com/uber/jaeger-client-go/thrift-gen/jaeger"
)

func TestInitJaegerCollectorAndClose(t *testing.T) {
	previous := opentracing.GlobalTracer()
	defer opentracing.SetGlobalTracer(previous)
	batches := make(chan *jaegerthrift.Batch, 16)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/traces" || r.Header.Get("Content-Type") != "application/x-thrift" {
			t.Error("unexpected collector request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		buffer := thrift.NewTMemoryBuffer()
		if _, err := io.Copy(buffer, r.Body); err != nil {
			t.Error(err)
			return
		}
		batch := new(jaegerthrift.Batch)
		if err := batch.Read(context.Background(), thrift.NewTBinaryProtocolTransport(buffer)); err != nil {
			t.Error(err)
			return
		}
		batches <- batch
		w.WriteHeader(http.StatusAccepted)
	}))
	defer collector.Close()
	// 显式 YAML 配置不受环境开关覆盖。
	t.Setenv("JAEGER_DISABLED", "true")
	t.Setenv("JAEGER_SAMPLER_PARAM", "invalid")
	closer, err := InitJaeger("collector-test", JaegerConf{Endpoint: collector.URL + "/api/traces"})
	if err != nil {
		t.Fatal(err)
	}
	parent := opentracing.StartSpan("request")
	ctx := opentracing.ContextWithSpan(context.Background(), parent)
	child, _ := opentracing.StartSpanFromContext(ctx, "database")
	parentContext := parent.Context().(jaeger.SpanContext)
	childContext := child.Context().(jaeger.SpanContext)
	child.Finish()
	parent.Finish()
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	if !parentContext.IsSampled() || childContext.TraceID() != parentContext.TraceID() || childContext.ParentID() != parentContext.SpanID() {
		t.Fatal("parent/child context was not retained")
	}
	select {
	case batch := <-batches:
		if batch.Process.ServiceName != "collector-test" || len(batch.Spans) != 2 {
			t.Fatalf("service=%s span count=%d", batch.Process.ServiceName, len(batch.Spans))
		}
		for _, span := range batch.Spans {
			if span.TraceIdLow != int64(parentContext.TraceID().Low) {
				t.Fatal("wrong exported trace ID")
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not flush spans to the collector")
	}
}

func TestInitJaegerExplicitZeroSampling(t *testing.T) {
	previous := opentracing.GlobalTracer()
	defer opentracing.SetGlobalTracer(previous)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unsampled spans must not be exported")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer collector.Close()
	for _, sampler := range []string{"const", "probabilistic"} {
		t.Run(sampler, func(t *testing.T) {
			closer, err := InitJaeger("sampling-test", JaegerConf{Endpoint: collector.URL + "/api/traces", SamplerType: sampler, SamplerParam: 0})
			if err != nil {
				t.Fatal(err)
			}
			span := opentracing.StartSpan("unsampled")
			sampled := span.Context().(jaeger.SpanContext).IsSampled()
			span.Finish()
			if err := closer.Close(); err != nil {
				t.Fatal(err)
			}
			if sampled {
				t.Fatal("explicit zero sampling was overwritten")
			}
		})
	}
}

func TestInitJaegerRejectsInvalidConfiguration(t *testing.T) {
	for _, cfg := range []JaegerConf{{}, {Endpoint: "jaeger:14268"}, {Endpoint: "ftp://jaeger/api/traces"}, {Endpoint: "http:///api/traces"}, {Endpoint: "http://127.0.0.1:1/api/traces", SamplerType: "invalid"}} {
		previous := opentracing.GlobalTracer()
		if _, err := InitJaeger("invalid-config", cfg); err == nil {
			t.Error("错误配置被接受")
		}
		if previous != opentracing.GlobalTracer() {
			t.Error("错误配置替换了 global tracer")
		}
	}
}
func TestInitJaegerLegacyEnvironmentErrors(t *testing.T) {
	t.Setenv("JAEGER_SAMPLER_PARAM", "invalid")
	if _, err := InitJaeger("legacy"); err == nil {
		t.Error("错误环境配置被接受")
	}
}
