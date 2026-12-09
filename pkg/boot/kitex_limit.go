package boot

import (
	"context"
	"sync/atomic"

	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/klog"
	"github.com/cloudwego/kitex/pkg/rpcinfo"

	"example.com/backend-scaffold/pkg/errno"
)

func rpcQPSMiddleware(service string, maxQPS int) endpoint.Middleware {
	limiter := NewRPCQPSLimiter(maxQPS)
	var rejected atomic.Uint64
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp any) error {
			if limiter.Acquire(ctx) {
				return next(ctx, req, resp)
			}
			method := ""
			if info := rpcinfo.GetRPCInfo(ctx); info != nil && info.Invocation() != nil {
				method = info.Invocation().MethodName()
			}
			klog.CtxWarnf(ctx, "RPC请求限流 service=%s method=%s max_qps=%d rejected_total=%d", service, method, maxQPS, rejected.Add(1))
			return errno.RPCRateLimitedErr
		}
	}
}
