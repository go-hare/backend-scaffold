package middleware

import (
	"context"
	"errors"
	"net/http"

	"example.com/backend-scaffold/pkg/errno"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
)

func ServerErrorMiddleware(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		err := next(ctx, req, resp)
		if err == nil || errno.IsRPCRateLimited(err) {
			return err
		}
		var domain *errno.Error
		if !errors.As(err, &domain) {
			domain = errno.New(http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误").WithCause(err)
		}
		if info := rpcinfo.GetRPCInfo(ctx); info != nil && info.Invocation() != nil {
			if setter, ok := info.Invocation().(rpcinfo.InvocationSetter); ok {
				setter.SetBizStatusErr(domain)
				return nil
			}
		}
		return domain
	}
}

func ClientErrorMiddleware(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		err := next(ctx, req, resp)
		if err == nil {
			if info := rpcinfo.GetRPCInfo(ctx); info != nil && info.Invocation() != nil {
				err = info.Invocation().BizStatusErr()
			}
		}
		if err == nil {
			return nil
		}
		return errno.FromError(err)
	}
}
