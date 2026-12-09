package middleware

import (
	"context"
	"example.com/backend-scaffold/pkg/log"
	"fmt"
	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/klog"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"time"
)

func InjectKitexLogContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, key := range log.DefaultExtraKeys() {
		if value := log.Get(ctx, key); value != nil {
			ctx = metainfo.WithPersistentValue(ctx, string(key), fmt.Sprint(value))
		} else if value, ok := metainfo.GetPersistentValue(ctx, string(key)); ok && value != "" {
			ctx = log.With(ctx, key, value)
		}
	}
	return ctx
}

func CommonMiddleware(next endpoint.Endpoint) endpoint.Endpoint { return rpcLog("server")(next) }
func ClientMiddleware(next endpoint.Endpoint) endpoint.Endpoint { return rpcLog("client")(next) }
func rpcLog(side string) endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp any) error {
			ctx = InjectKitexLogContext(ctx)
			start := time.Now()
			err := next(ctx, req, resp)
			service, method := "unknown", "unknown"
			if ri := rpcinfo.GetRPCInfo(ctx); ri != nil && ri.Invocation() != nil {
				service = ri.Invocation().ServiceName()
				method = ri.Invocation().MethodName()
			}
			if err != nil {
				klog.CtxWarnf(ctx, "RPC 请求结束 side=%s service=%s method=%s duration_ms=%d success=false error=%s", side, service, method, time.Since(start).Milliseconds(), FormatRPCBody(err))
			} else {
				klog.CtxInfof(ctx, "RPC 请求结束 side=%s service=%s method=%s duration_ms=%d success=true", side, service, method, time.Since(start).Milliseconds())
			}
			return err
		}
	}
}
