package middleware_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/pkg/middleware"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
)

func TestRPCClientErrors(t *testing.T) {
	domain := errno.New(http.StatusConflict, "CONFLICT", "记录已存在")
	native := kerrors.NewBizStatusErrorWithExtra(400, "名称无效", map[string]string{"reason": "INVALID_NAME", "metadata": `{"field":"name","reason":"metadata-value"}`})
	for _, tc := range []struct {
		name            string
		err             error
		code            int32
		reason, message string
	}{
		{"成功", nil, 0, "", ""},
		{"errno", domain, 409, "CONFLICT", "记录已存在"},
		{"包装errno", fmt.Errorf("调用失败: %w", domain), 409, "CONFLICT", "记录已存在"},
		{"官方业务状态", native, 400, "INVALID_NAME", "名称无效"},
		{"包装官方业务状态", fmt.Errorf("调用失败: %w", native), 400, "INVALID_NAME", "名称无效"},
		{"明确限流", errno.RPCRateLimitedErr, 503, "RATE_LIMITED", "请求额度暂时耗尽，请稍后重试"},
		{"包装限流", fmt.Errorf("调用失败: %w", errno.RPCRateLimitedErr), 503, "RATE_LIMITED", "请求额度暂时耗尽，请稍后重试"},
		{"Kitex传输故障", kerrors.ErrRemoteOrNetwork.WithCause(io.EOF), 503, "SERVICE_UNAVAILABLE", "下游服务暂不可用"},
		{"普通EOF", io.EOF, 500, "", "EOF"},
		{"不解析限流文本", errors.New(errno.RPCRateLimitedErr.Error()), 500, "", errno.RPCRateLimitedErr.Error()},
		{"不解析错误文本", errors.New("private SQL/DSN"), 500, "", "private SQL/DSN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := middleware.ClientErrorMiddleware(func(context.Context, any, any) error { return tc.err })
			err := call(context.Background(), nil, nil)
			if tc.err == nil {
				if err != nil {
					t.Fatalf("成功返回非 nil: %T %v", err, err)
				}
				return
			}
			got, ok := err.(*errno.Error)
			if !ok || got.Code != tc.code || got.Reason != tc.reason || got.Message != tc.message || tc.code != 500 && !errors.Is(got, tc.err) {
				t.Fatalf("RPC错误未统一: %T %+v", err, err)
			}
			if errors.Is(tc.err, domain) && got != domain {
				t.Fatal("已有 errno 未保留")
			}
		})
	}
}

func TestRPCClientReadsInvocationWhenEndpointReturnsNil(t *testing.T) {
	invocation := rpcinfo.NewInvocation("demo", "Create")
	invocation.SetBizStatusErr(kerrors.NewBizStatusErrorWithExtra(400, "名称无效", map[string]string{"reason": "INVALID_NAME"}))
	ctx := rpcinfo.NewCtxWithRPCInfo(context.Background(), rpcinfo.NewRPCInfo(nil, nil, invocation, nil, nil))
	call := middleware.ClientErrorMiddleware(func(context.Context, any, any) error { return nil })
	err := call(ctx, nil, nil)
	got, ok := err.(*errno.Error)
	if !ok || got.Code != 400 || got.Reason != "INVALID_NAME" {
		t.Fatalf("遗漏 Invocation 中的业务错误: %T %v", err, err)
	}
}

func TestRPCServerMasksInternalErrorsAndPreservesRateSignal(t *testing.T) {
	internal := errors.New("private SQL/DSN")
	domain := errno.New(400, "INVALID_NAME", "名称无效")
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"成功", nil},
		{"业务错误", domain},
		{"内部错误", internal},
		{"限流线信号", errno.RPCRateLimitedErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invocation := rpcinfo.NewInvocation("demo", "Create")
			ctx := rpcinfo.NewCtxWithRPCInfo(context.Background(), rpcinfo.NewRPCInfo(nil, nil, invocation, nil, nil))
			call := middleware.ServerErrorMiddleware(func(context.Context, any, any) error { return tc.err })
			err := call(ctx, nil, nil)
			if tc.err == nil || tc.err == errno.RPCRateLimitedErr {
				if err != tc.err || invocation.BizStatusErr() != nil {
					t.Fatalf("成功或限流状态改变: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("未交给官方 Invocation: %v", err)
			}
			got := errno.FromError(invocation.BizStatusErr())
			if tc.err == domain && got != domain {
				t.Fatal("领域错误未原样交给 Kitex")
			}
			if tc.err == internal && (got.Code != 500 || got.Reason != "INTERNAL_SERVER_ERROR" || got.Message != "服务内部错误" || !errors.Is(got, internal)) {
				t.Fatalf("内部错误没有遮蔽并保留本地原因: %+v", got)
			}
		})
	}
}
