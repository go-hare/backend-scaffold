package tracing

import (
	"bytes"
	"github.com/opentracing/opentracing-go"
	"github.com/uber/jaeger-client-go"
	"io"
)

// ReceiverTracer 兼容未启用追踪的调用方发送的空 Binary 头。
func ReceiverTracer() opentracing.Tracer {
	tracer := opentracing.GlobalTracer()
	if _, ok := tracer.(opentracing.NoopTracer); ok {
		return untracedReceiver{tracer}
	}
	return receiverTracer{tracer}
}

type receiverTracer struct{ opentracing.Tracer }

func (t receiverTracer) Extract(format, carrier any) (opentracing.SpanContext, error) {
	if format == opentracing.Binary {
		if reader, ok := carrier.(io.Reader); ok {
			var first [1]byte
			n, err := reader.Read(first[:])
			if n == 0 && err == io.EOF {
				return jaeger.SpanContext{}, nil
			}
			if n == 0 && err != nil {
				return nil, err
			}
			return t.Tracer.Extract(format, io.MultiReader(bytes.NewReader(first[:n]), reader))
		}
	}
	return t.Tracer.Extract(format, carrier)
}

type untracedReceiver struct{ opentracing.Tracer }

func (t untracedReceiver) Extract(format, carrier any) (opentracing.SpanContext, error) {
	return nil, nil
}
