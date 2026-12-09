package middleware

import (
	"context"
	"log/slog"
	"time"

	applog "example.com/backend-scaffold/pkg/log"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
)

func RPCLog(logger *slog.Logger) endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp any) error {
			start := time.Now()
			err := next(ctx, req, resp)
			logger.InfoContext(ctx, "RPC 请求完成", "request_id", applog.RequestID(ctx),
				"method", rpcinfo.GetRPCInfo(ctx).To().Method(), "failed", err != nil, "duration_ms", time.Since(start).Milliseconds())
			return err
		}
	}
}
