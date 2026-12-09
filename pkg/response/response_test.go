package response_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/pkg/kerrors"
)

func TestTypedErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		code   int
		reason string
		msg    string
	}{
		{"本地错误", errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "名称无效"), http.StatusBadRequest, "INVALID_ARGUMENT", "名称无效"},
		{"包装本地错误", fmt.Errorf("调用失败: %w", errno.New(http.StatusNotFound, "NOT_FOUND", "商品不存在")), http.StatusNotFound, "NOT_FOUND", "商品不存在"},
		{"官方业务状态", kerrors.NewBizStatusErrorWithExtra(400, "名称无效", map[string]string{"reason": "INVALID_NAME"}), http.StatusBadRequest, "INVALID_NAME", "名称无效"},
		{"包装官方业务状态", fmt.Errorf("调用失败: %w", kerrors.NewBizStatusError(404, "商品不存在")), http.StatusNotFound, "NOT_FOUND", "商品不存在"},
		{"官方内部信息不泄漏", kerrors.NewBizStatusError(500, "SQL/DSN"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"本地内部信息不泄漏", errno.New(http.StatusInternalServerError, "DATABASE_ERROR", "SQL/DSN").WithCause(errors.New("private-cause")), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"未知业务码", errno.New(123, "INVALID", "内部信息"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"未定义HTTP状态码", errno.New(499, "INVALID", "内部信息"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"业务错误使用成功码", errno.New(http.StatusOK, "INVALID", "内部信息"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"统一格式限流", errno.New(http.StatusServiceUnavailable, "RATE_LIMITED", "请求额度暂时耗尽，请稍后重试"), http.StatusServiceUnavailable, "RATE_LIMITED", "请求额度暂时耗尽，请稍后重试"},
		{"统一格式不可用", errno.New(http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "下游服务暂不可用").WithCause(io.EOF), http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "下游服务暂不可用"},
		{"原始限流", errno.RPCRateLimitedErr, http.StatusServiceUnavailable, "RATE_LIMITED", "请求额度暂时耗尽，请稍后重试"},
		{"包装限流", fmt.Errorf("调用失败: %w", errno.RPCRateLimitedErr), http.StatusServiceUnavailable, "RATE_LIMITED", "请求额度暂时耗尽，请稍后重试"},
		{"原始Kitex超时", kerrors.ErrRPCTimeout.WithCause(errors.New("private timeout")), http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "下游服务暂不可用"},
		{"包装Kitex网络故障", fmt.Errorf("调用失败: %w", kerrors.ErrRemoteOrNetwork.WithCause(io.EOF)), http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "下游服务暂不可用"},
		{"不分类EOF", io.EOF, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"不解析限流文本", errors.New(errno.RPCRateLimitedErr.Error()), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"不分类传输错误", errors.New("connection refused"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
		{"不解析文本", errors.New("private SQL/DSN"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := response.ErrorResponse(tc.err)
			if status != tc.code || body.Code != int32(tc.code) || body.Reason != tc.reason || body.Msg != tc.msg {
				t.Fatalf("错误映射 = %d %+v", status, body)
			}
		})
	}
}

func TestNotFoundMessages(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason string
		msg    string
	}{
		{"业务消息", errno.New(http.StatusNotFound, "ITEM_DELETED", "商品已删除").WithMetadata(map[string]string{"private-id": "42"}).WithCause(errors.New("private-cause")), "ITEM_DELETED", "商品已删除"},
		{"包装本地错误", fmt.Errorf("调用失败: %w", errno.New(http.StatusNotFound, "", "商品不存在")), "NOT_FOUND", "商品不存在"},
		{"包装官方业务状态", fmt.Errorf("调用失败: %w", kerrors.NewBizStatusErrorWithExtra(404, "商品不存在", map[string]string{"reason": "ITEM_NOT_FOUND", "metadata": `{"private-id":"42"}`})), "ITEM_NOT_FOUND", "商品不存在"},
		{"空消息", errno.New(http.StatusNotFound, "", ""), "NOT_FOUND", "资源不存在"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, envelope := response.ErrorResponse(tc.err)
			if status != http.StatusNotFound || envelope.Code != http.StatusNotFound || envelope.Reason != tc.reason || envelope.Msg != tc.msg {
				t.Fatalf("404映射 = %d %+v", status, envelope)
			}
			h := server.New()
			h.GET("/missing", func(_ context.Context, c *app.RequestContext) {
				response.Reply(c, nil, tc.err)
			})
			w := ut.PerformRequest(h.Engine, http.MethodGet, "/missing", nil)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"code": float64(404), "reason": tc.reason, "msg": tc.msg}
			if w.Code != http.StatusNotFound || !reflect.DeepEqual(body, want) {
				t.Fatalf("404 HTTP响应 = %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestErrorEnvelopeDoesNotExposeMetadataOrCause(t *testing.T) {
	for _, err := range []error{
		errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "名称无效").WithMetadata(map[string]string{"private-metadata": "SQL/DSN"}).WithCause(errors.New("private-cause")),
		kerrors.NewBizStatusErrorWithExtra(400, "名称无效", map[string]string{"metadata": `{"private-metadata":"SQL/DSN"}`}),
	} {
		_, body := response.ErrorResponse(err)
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{"metadata", "cause", "SQL/DSN"} {
			if strings.Contains(string(encoded), private) {
				t.Fatalf("响应暴露内部详情: %s", encoded)
			}
		}
	}
}

func TestHTTPResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		write  app.HandlerFunc
		status int
		body   map[string]any
	}{
		{
			"Write",
			func(_ context.Context, c *app.RequestContext) {
				response.Write(c, http.StatusCreated, response.Envelope{Code: http.StatusCreated, Msg: "Created", Data: "created"})
			},
			http.StatusCreated,
			map[string]any{"code": float64(201), "msg": "Created", "data": "created"},
		},
		{
			"Success",
			func(_ context.Context, c *app.RequestContext) { response.Success(c, true) },
			http.StatusOK,
			map[string]any{"code": float64(200), "msg": "OK", "data": true},
		},
		{
			"Reply成功",
			func(_ context.Context, c *app.RequestContext) { response.Reply(c, nil, nil) },
			http.StatusOK,
			map[string]any{"code": float64(200), "msg": "OK"},
		},
		{
			"Reply错误",
			func(_ context.Context, c *app.RequestContext) {
				response.Reply(c, "private-data", errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "名称无效"))
			},
			http.StatusBadRequest,
			map[string]any{"code": float64(400), "msg": "名称无效", "reason": "INVALID_ARGUMENT"},
		},
		{
			"Abort",
			func(_ context.Context, c *app.RequestContext) {
				response.Abort(c, errno.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要登录"))
			},
			http.StatusUnauthorized,
			map[string]any{"code": float64(401), "msg": "需要登录", "reason": "UNAUTHORIZED"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := server.New()
			continued := false
			h.GET("/response", tc.write, func(context.Context, *app.RequestContext) { continued = true })
			w := ut.PerformRequest(h.Engine, http.MethodGet, "/response", nil)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || !reflect.DeepEqual(body, tc.body) || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
				t.Fatalf("HTTP响应 = %d %s %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
			}
			if continued != (tc.name != "Abort") {
				t.Fatalf("后续handler执行 = %v", continued)
			}
		})
	}
}
