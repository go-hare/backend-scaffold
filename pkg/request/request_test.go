package request_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"example.com/backend-scaffold/pkg/boot"
	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/pkg/request"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

type jsonRequest struct {
	ID    int    `path:"id" json:"-"`
	Title string `json:"title" vd:"len($)>0"`
}

type queryRequest struct {
	ID    int `path:"id" query:"id" json:"-"`
	Limit int `query:"limit" vd:"$>0"`
}

type formRequest struct {
	ID     int                   `path:"id" form:"id" query:"id"`
	Title  string                `form:"title" vd:"len($)>0"`
	Upload *multipart.FileHeader `form:"upload"`
}

func bindRequest(t *testing.T, method, target, contentType, body string, req any) error {
	t.Helper()
	h, err := boot.NewHertz(boot.HertzOptions{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	var bindErr error
	called := false
	h.Handle(method, "/values/:id", func(_ context.Context, c *app.RequestContext) {
		called = true
		bindErr = request.BindAndValidate(c, req)
		if c.IsAborted() || len(c.Response.Body()) != 0 || c.Response.StatusCode() != http.StatusOK {
			t.Fatal("绑定入口写入了响应或中断了 Handler")
		}
		c.String(http.StatusAccepted, "handler continued")
	})
	w := ut.PerformRequest(h.Engine, method, target, &ut.Body{Body: strings.NewReader(body), Len: len(body)}, ut.Header{Key: "Content-Type", Value: contentType})
	if !called || w.Code != http.StatusAccepted || w.Body.String() != "handler continued" {
		t.Fatalf("Handler 未继续执行，响应 = %d %s", w.Code, w.Body.String())
	}
	return bindErr
}

func TestBindAndValidateJSON(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodGet, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			var req jsonRequest
			err := bindRequest(t, method, "/values/41?id=99&title=query-title", "application/json", `{"title":"body-title"}`, &req)
			if err != nil {
				t.Fatalf("绑定成功应返回实际 nil，收到 %T %v", err, err)
			}
			if req.ID != 41 || req.Title != "body-title" {
				t.Fatalf("绑定结果 = %+v", req)
			}
		})
	}
}

func TestBindAndValidateContentTypes(t *testing.T) {
	for _, contentType := range []string{"Application/JSON; Charset=utf-8", "application/vnd.example+json; charset=utf-8"} {
		t.Run(contentType, func(t *testing.T) {
			var req jsonRequest
			if err := bindRequest(t, http.MethodGet, "/values/41", contentType, `{"title":"body-title"}`, &req); err != nil {
				t.Fatalf("声明 JSON 的请求绑定失败: %v", err)
			}
			if req.ID != 41 || req.Title != "body-title" {
				t.Fatalf("绑定结果 = %+v", req)
			}
		})
	}
}

func TestBindAndValidateQueryAndPath(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodOptions, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			var req queryRequest
			err := bindRequest(t, method, "/values/41?id=99&limit=7", "", "", &req)
			if err != nil {
				t.Fatalf("绑定成功应返回实际 nil，收到 %T %v", err, err)
			}
			if req.ID != 41 || req.Limit != 7 {
				t.Fatalf("绑定结果 = %+v", req)
			}
		})
	}
}

func TestBodylessJSONRequestsBindQueryAndPath(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			var req queryRequest
			if err := bindRequest(t, method, "/values/41?id=99&limit=7", "application/json", "", &req); err != nil {
				t.Fatalf("无正文请求不应被当作空JSON拒绝: %v", err)
			}
			if req.ID != 41 || req.Limit != 7 {
				t.Fatalf("绑定结果 = %+v", req)
			}
		})
	}
}

func multipartRequest(t *testing.T, title string) (string, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("title", title); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("id", "99"); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("upload", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "uploaded-content"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return writer.FormDataContentType(), body.String()
}

func TestBindAndValidateForm(t *testing.T) {
	multipartType, multipartBody := multipartRequest(t, "form-title")
	for _, tc := range []struct {
		name        string
		contentType string
		body        string
		wantUpload  bool
	}{
		{"urlencoded", "application/x-www-form-urlencoded", "title=form-title&id=99", false},
		{"multipart", multipartType, multipartBody, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req formRequest
			if err := bindRequest(t, http.MethodPost, "/values/41", tc.contentType, tc.body, &req); err != nil {
				t.Fatalf("表单绑定失败: %v", err)
			}
			if req.ID != 41 || req.Title != "form-title" || (req.Upload != nil) != tc.wantUpload {
				t.Fatalf("表单绑定结果 = %+v", req)
			}
			if tc.wantUpload {
				file, err := req.Upload.Open()
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				content, err := io.ReadAll(file)
				if err != nil || req.Upload.Filename != "note.txt" || string(content) != "uploaded-content" {
					t.Fatalf("文件绑定结果 = %q %q %v", req.Upload.Filename, content, err)
				}
			}
		})
	}
}

func TestBindAndValidateErrors(t *testing.T) {
	multipartType, multipartBody := multipartRequest(t, "")
	for _, tc := range []struct {
		name        string
		method      string
		target      string
		contentType string
		body        string
		req         any
		wantCause   bool
	}{
		{"空JSON", http.MethodPost, "/values/41", "application/json", "", &jsonRequest{}, false},
		{"不完整JSON", http.MethodPut, "/values/41", "application/json", `{"title":`, &jsonRequest{}, false},
		{"GET非法JSON", http.MethodGet, "/values/41?limit=7", "application/json", `{"limit":`, &queryRequest{}, false},
		{"尾随JSON", http.MethodPatch, "/values/41", "application/json", `{"title":"ok"} {}`, &jsonRequest{}, false},
		{"未知字段", http.MethodPost, "/values/41", "application/json", `{"title":"ok","extra":true}`, &jsonRequest{}, true},
		{"JSON字段类型", http.MethodPut, "/values/41", "application/json", `{"title":7}`, &jsonRequest{}, true},
		{"JSON标签校验", http.MethodPatch, "/values/41", "application/json", `{"title":""}`, &jsonRequest{}, true},
		{"query不能补JSON字段", http.MethodPost, "/values/41?title=query-title", "application/json", `{}`, &jsonRequest{}, true},
		{"损坏Content-Type", http.MethodPost, "/values/41", "application/json; charset", `{"title":"ok"}`, &jsonRequest{}, true},
		{"query类型转换", http.MethodGet, "/values/41?limit=invalid", "", "", &queryRequest{}, true},
		{"query标签校验", http.MethodDelete, "/values/41?limit=0", "", "", &queryRequest{}, true},
		{"path类型转换", http.MethodGet, "/values/invalid?id=41&limit=7", "", "", &queryRequest{}, true},
		{"urlencoded标签校验", http.MethodPost, "/values/41", "application/x-www-form-urlencoded", "title=", &formRequest{}, true},
		{"multipart标签校验", http.MethodPost, "/values/41", multipartType, multipartBody, &formRequest{}, true},
		{"无正文POST标签校验", http.MethodPost, "/values/41?limit=0", "", "", &queryRequest{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := bindRequest(t, tc.method, tc.target, tc.contentType, tc.body, tc.req)
			var e *errno.Error
			if !errors.As(err, &e) || e == nil {
				t.Fatalf("绑定错误类型 = %T %v，期望 *errno.Error", err, err)
			}
			if e.Code != http.StatusBadRequest || e.Reason != "INVALID_ARGUMENT" || e.Message != "请求参数无效" {
				t.Fatalf("绑定错误 = %+v", e.Status)
			}
			if tc.wantCause && errors.Unwrap(e) == nil {
				t.Fatal("框架错误未保留为内部 cause")
			}
		})
	}
}
