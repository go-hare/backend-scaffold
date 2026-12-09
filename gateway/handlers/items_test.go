package handlers_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"example.com/backend-scaffold/gateway/handlers"
	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/pkg/errno"
)

func TestTypedErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   int32
		msg    string
	}{
		{"参数", &demo.BusinessError{Code: errno.InvalidCode, Message: "名称无效"}, 400, errno.InvalidCode, "名称无效"},
		{"包装未找到", fmt.Errorf("调用失败: %w", &demo.BusinessError{Code: errno.NotFoundCode, Message: "内部信息"}), 404, errno.NotFoundCode, "记录不存在"},
		{"内部信息不泄漏", &demo.BusinessError{Code: errno.InternalCode, Message: "SQL/DSN"}, 500, errno.InternalCode, "服务内部错误"},
		{"未知业务码", &demo.BusinessError{Code: 123, Message: "内部信息"}, 500, errno.InternalCode, "服务内部错误"},
		{"明确限流", errno.RPCRateLimitedErr, 503, errno.RateLimitedCode, "请求额度暂时耗尽，请稍后重试"},
		{"包装限流", fmt.Errorf("调用失败: %w", errno.RPCRateLimitedErr), 503, errno.RateLimitedCode, "请求额度暂时耗尽，请稍后重试"},
		{"EOF不是明确拒绝", io.EOF, 503, errno.UnavailableCode, "下游服务暂不可用"},
		{"不解析限流文本", errors.New(errno.RPCRateLimitedErr.Error()), 503, errno.UnavailableCode, "下游服务暂不可用"},
		{"传输错误", errors.New("connection refused"), 503, errno.UnavailableCode, "下游服务暂不可用"},
		{"不解析文本", errors.New("BusinessError(40401): SQL/DSN"), 503, errno.UnavailableCode, "下游服务暂不可用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := handlers.ErrorResponse(tc.err)
			if status != tc.status || body.Code != tc.code || body.Msg != tc.msg {
				t.Fatalf("错误映射 = %d %+v", status, body)
			}
		})
	}
}
