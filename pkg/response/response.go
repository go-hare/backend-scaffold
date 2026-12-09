package response

import (
	"net/http"

	"example.com/backend-scaffold/pkg/errno"
	"github.com/cloudwego/hertz/pkg/app"
)

type Envelope struct {
	Code   int32  `json:"code"`
	Msg    string `json:"msg"`
	Data   any    `json:"data,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func Write(c *app.RequestContext, status int, body Envelope) {
	c.JSON(status, body)
}

func Success(c *app.RequestContext, data any) {
	Write(c, http.StatusOK, Envelope{Code: http.StatusOK, Msg: "OK", Data: data})
}

func ErrorResponse(err error) (int, Envelope) {
	domain := errno.FromError(err)
	if domain == nil {
		return http.StatusInternalServerError, Envelope{Code: http.StatusInternalServerError, Reason: "INTERNAL_SERVER_ERROR", Msg: "服务内部错误"}
	}
	code := int(domain.Code)
	if code < http.StatusBadRequest || code > 599 || http.StatusText(code) == "" || code == http.StatusInternalServerError {
		return http.StatusInternalServerError, Envelope{Code: http.StatusInternalServerError, Reason: "INTERNAL_SERVER_ERROR", Msg: "服务内部错误"}
	}
	body := Envelope{Code: domain.Code, Reason: domain.Reason, Msg: domain.Message}
	switch code {
	case http.StatusBadRequest:
		if body.Reason == "" {
			body.Reason = "INVALID_ARGUMENT"
		}
	case http.StatusUnauthorized:
		if body.Reason == "" {
			body.Reason = "UNAUTHORIZED"
		}
	case http.StatusNotFound:
		if body.Msg == "" {
			body.Msg = "资源不存在"
		}
		if body.Reason == "" {
			body.Reason = "NOT_FOUND"
		}
	case http.StatusMethodNotAllowed:
		if body.Reason == "" {
			body.Reason = "METHOD_NOT_ALLOWED"
		}
	case http.StatusServiceUnavailable:
		if body.Reason == "" {
			body.Reason = "SERVICE_UNAVAILABLE"
		}
	}
	return code, body
}

func Reply(c *app.RequestContext, data any, err error) {
	if err != nil {
		status, body := ErrorResponse(err)
		Write(c, status, body)
		return
	}
	Success(c, data)
}

func Abort(c *app.RequestContext, err error) {
	c.Abort()
	status, body := ErrorResponse(err)
	Write(c, status, body)
}
