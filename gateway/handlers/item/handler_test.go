package item_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"example.com/backend-scaffold/gateway/handlers/item"
	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
)

type rpcCall struct {
	method string
	id     string
	name   string
}

type recordingClient struct {
	calls []rpcCall
}

func (c *recordingClient) Ping(context.Context, ...callopt.Option) (*demo.PingResponse, error) {
	c.calls = append(c.calls, rpcCall{method: "Ping"})
	return &demo.PingResponse{}, nil
}

func (c *recordingClient) Create(_ context.Context, name string, _ ...callopt.Option) (*demo.Item, error) {
	c.calls = append(c.calls, rpcCall{method: "Create", name: name})
	return &demo.Item{Id: "created-id", Name: name}, nil
}

func (c *recordingClient) Get(_ context.Context, id string, _ ...callopt.Option) (*demo.Item, error) {
	c.calls = append(c.calls, rpcCall{method: "Get", id: id})
	return &demo.Item{Id: id}, nil
}

func (c *recordingClient) List(context.Context, ...callopt.Option) ([]*demo.Item, error) {
	c.calls = append(c.calls, rpcCall{method: "List"})
	return []*demo.Item{}, nil
}

func (c *recordingClient) Update(_ context.Context, id, name string, _ ...callopt.Option) (*demo.Item, error) {
	c.calls = append(c.calls, rpcCall{method: "Update", id: id, name: name})
	return &demo.Item{Id: id, Name: name}, nil
}

func (c *recordingClient) Delete(_ context.Context, id string, _ ...callopt.Option) error {
	c.calls = append(c.calls, rpcCall{method: "Delete", id: id})
	return nil
}

func newHTTPHandler(t *testing.T, client demoservice.Client) *server.Hertz {
	t.Helper()
	h, err := boot.NewHertz(boot.HertzOptions{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	handler := item.New(client)
	h.POST("/items", handler.Create)
	h.PUT("/items/:id", handler.Update)
	h.GET("/items/:id", handler.Get)
	h.DELETE("/items/:id", handler.Delete)
	return h
}

func TestJSONRequestsBindBodyAndPath(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		want   rpcCall
	}{
		{"创建保留原始名称", http.MethodPost, "/items?name=query-name", `{"name":"  原始名称  "}`, rpcCall{method: "Create", name: "  原始名称  "}},
		{"更新只取路由ID", http.MethodPut, "/items/path-id?id=query-id&name=query-name", `{"name":"updated"}`, rpcCall{method: "Update", id: "path-id", name: "updated"}},
		{"创建缺失名称交给业务层", http.MethodPost, "/items?name=query-name", `{}`, rpcCall{method: "Create"}},
		{"创建空名称交给业务层", http.MethodPost, "/items", `{"name":""}`, rpcCall{method: "Create"}},
		{"创建无正文交给业务层", http.MethodPost, "/items?name=query-name", "", rpcCall{method: "Create"}},
		{"创建null保持原语义", http.MethodPost, "/items", `null`, rpcCall{method: "Create"}},
		{"更新缺失名称交给业务层", http.MethodPut, "/items/path-id?name=query-name", `{}`, rpcCall{method: "Update", id: "path-id"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &recordingClient{}
			h := newHTTPHandler(t, client)
			w := ut.PerformRequest(h.Engine, tc.method, tc.path, &ut.Body{Body: strings.NewReader(tc.body), Len: len(tc.body)}, ut.Header{Key: "Content-Type", Value: "application/json"})
			var body response.Envelope
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || body.Code != http.StatusOK || body.Reason != "" {
				t.Fatalf("绑定后的响应 = %d %s", w.Code, w.Body.String())
			}
			if len(client.calls) != 1 || client.calls[0] != tc.want {
				t.Fatalf("RPC收到 %v，期望 %v", client.calls, tc.want)
			}
		})
	}
}

func TestInvalidJSONDoesNotCallRPC(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		for _, tc := range []struct {
			name string
			body string
		}{
			{"JSON不完整", `{"name":`},
			{"名称类型错误", `{"name":7}`},
			{"未知字段", `{"name":"ok","unknown":true}`},
			{"请求体ID", `{"name":"ok","id":"body-id"}`},
			{"尾随JSON", `{"name":"ok"} {}`},
			{"数组请求体", `[{"name":"ok"}]`},
		} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				client := &recordingClient{}
				h := newHTTPHandler(t, client)
				path := "/items"
				if method == http.MethodPut {
					path += "/path-id"
				}
				w := ut.PerformRequest(h.Engine, method, path, &ut.Body{Body: strings.NewReader(tc.body), Len: len(tc.body)}, ut.Header{Key: "Content-Type", Value: "application/json"})
				var body response.Envelope
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if w.Code != http.StatusBadRequest || body.Code != http.StatusBadRequest || body.Reason != "INVALID_ARGUMENT" || body.Msg != "请求参数无效" || body.Data != nil {
					t.Fatalf("无效请求响应 = %d %s", w.Code, w.Body.String())
				}
				if len(client.calls) != 0 {
					t.Fatalf("无效请求触发RPC %v", client.calls)
				}
			})
		}
	}
}

func TestPathRequestsIgnoreQuery(t *testing.T) {
	for _, tc := range []struct {
		method string
		want   rpcCall
	}{
		{http.MethodGet, rpcCall{method: "Get", id: "path-id"}},
		{http.MethodDelete, rpcCall{method: "Delete", id: "path-id"}},
	} {
		t.Run(tc.method, func(t *testing.T) {
			client := &recordingClient{}
			h := newHTTPHandler(t, client)
			w := ut.PerformRequest(h.Engine, tc.method, "/items/path-id?id=query-id&ID=other-query-id", nil, ut.Header{Key: "Content-Type", Value: "application/json"})
			if w.Code != http.StatusOK {
				t.Fatalf("路径请求响应 = %d %s", w.Code, w.Body.String())
			}
			if len(client.calls) != 1 || client.calls[0] != tc.want {
				t.Fatalf("RPC收到 %v，期望 %v", client.calls, tc.want)
			}
		})
	}
}
