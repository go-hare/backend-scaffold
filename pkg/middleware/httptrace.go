package middleware

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/opentracing/opentracing-go"
	"github.com/opentracing/opentracing-go/ext"
)

// HertzTracing 创建 HTTP server span，并将上下文传给后续同步 RPC 调用。
// 使用 NoopTracer 时不产生 spans。
func HertzTracing() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if ctx == nil {
			ctx = context.Background()
		}

		tracer := opentracing.GlobalTracer()
		operation := "HTTP " + string(c.Method())
		options := make([]opentracing.StartSpanOption, 0, 1)
		if parent, err := tracer.Extract(opentracing.HTTPHeaders, newHertzHeaderCarrier(c)); err == nil && parent != nil {
			options = append(options, opentracing.ChildOf(parent))
		}

		span := tracer.StartSpan(operation, options...)
		ext.SpanKindRPCServer.Set(span)
		ext.Component.Set(span, "hertz")
		ext.HTTPMethod.Set(span, string(c.Method()))

		requestCtx := opentracing.ContextWithSpan(ctx, span)
		defer func() {
			route := c.FullPath()
			if route != "" {
				span.SetTag("http.route", route)
			}

			status := c.Response.StatusCode()
			span.SetTag(string(ext.HTTPStatusCode), uint16(status))
			if status >= 500 {
				ext.Error.Set(span, true)
			}
			span.Finish()
		}()

		c.Next(requestCtx)
	}
}

type hertzHeaderCarrier struct {
	c *app.RequestContext
}

func newHertzHeaderCarrier(c *app.RequestContext) hertzHeaderCarrier {
	return hertzHeaderCarrier{c: c}
}

func (h hertzHeaderCarrier) ForeachKey(handler func(key, val string) error) error {
	var err error
	h.c.VisitAllHeaders(func(key, value []byte) {
		if err == nil {
			err = handler(string(key), string(value))
		}
	})
	return err
}
