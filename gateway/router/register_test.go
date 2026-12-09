package router_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"example.com/backend-scaffold/gateway/handlers/demo"
	"example.com/backend-scaffold/gateway/handlers/item"
	"example.com/backend-scaffold/gateway/router"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestFallbackResponses(t *testing.T) {
	h := server.New(server.WithHandleMethodNotAllowed(true))
	router.Register(h, item.New(nil), demo.New(nil), []byte("test-secret"))
	for _, tc := range []struct {
		name   string
		method string
		path   string
		status int
		reason string
		msg    string
	}{
		{"路由不存在", http.MethodGet, "/not-a-route", http.StatusNotFound, "NOT_FOUND", "路由不存在"},
		{"请求方法不支持", http.MethodPost, "/v1/demo/ping", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不支持"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := ut.PerformRequest(h.Engine, tc.method, tc.path, nil)
			var body response.Envelope
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || body.Code != int32(tc.status) || body.Reason != tc.reason || body.Msg != tc.msg || body.Data != nil {
				t.Fatalf("路由响应 = %d %s", w.Code, w.Body.String())
			}
		})
	}
}
