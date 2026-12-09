package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/errno"
	"github.com/cloudwego/hertz/pkg/app"
)

type Handler struct{ client demoservice.Client }

func New(client demoservice.Client) *Handler { return &Handler{client: client} }

type Envelope struct {
	Code int32  `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func Success(c *app.RequestContext, data any) {
	c.JSON(200, Envelope{Code: 200, Msg: "OK", Data: data})
}

func ErrorResponse(err error) (int, Envelope) {
	if errno.IsRPCRateLimited(err) {
		return 503, Envelope{Code: errno.RateLimitedCode, Msg: "请求额度暂时耗尽，请稍后重试"}
	}
	var business *demo.BusinessError
	if errors.As(err, &business) {
		switch business.Code {
		case errno.InvalidCode:
			return 400, Envelope{Code: business.Code, Msg: business.Message}
		case errno.NotFoundCode:
			return 404, Envelope{Code: business.Code, Msg: "记录不存在"}
		default:
			return 500, Envelope{Code: errno.InternalCode, Msg: "服务内部错误"}
		}
	}
	return 503, Envelope{Code: errno.UnavailableCode, Msg: "下游服务暂不可用"}
}

func reply(c *app.RequestContext, data any, err error) {
	if err != nil {
		status, body := ErrorResponse(err)
		c.JSON(status, body)
		return
	}
	Success(c, data)
}

func readName(c *app.RequestContext) (string, bool) {
	var body struct {
		Name string `json:"name"`
	}
	decoder := json.NewDecoder(bytes.NewReader(c.Request.Body()))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&body)
	var extra any
	if err != nil || decoder.Decode(&extra) != io.EOF {
		c.JSON(400, Envelope{Code: errno.InvalidCode, Msg: "请求体必须为只包含 name 字符串的 JSON 对象"})
		return "", false
	}
	return body.Name, true
}

func (h *Handler) Ping(ctx context.Context, c *app.RequestContext) {
	result, err := h.client.Ping(ctx)
	reply(c, result, err)
}

func (h *Handler) Create(ctx context.Context, c *app.RequestContext) {
	name, ok := readName(c)
	if !ok {
		return
	}
	result, err := h.client.Create(ctx, name)
	reply(c, result, err)
}

func (h *Handler) Get(ctx context.Context, c *app.RequestContext) {
	result, err := h.client.Get(ctx, c.Param("id"))
	reply(c, result, err)
}

func (h *Handler) List(ctx context.Context, c *app.RequestContext) {
	result, err := h.client.List(ctx)
	reply(c, result, err)
}

func (h *Handler) Update(ctx context.Context, c *app.RequestContext) {
	name, ok := readName(c)
	if !ok {
		return
	}
	result, err := h.client.Update(ctx, c.Param("id"), name)
	reply(c, result, err)
}

func (h *Handler) Delete(ctx context.Context, c *app.RequestContext) {
	reply(c, map[string]bool{"deleted": true}, h.client.Delete(ctx, c.Param("id")))
}
