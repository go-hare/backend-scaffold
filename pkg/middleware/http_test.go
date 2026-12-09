package middleware_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"example.com/backend-scaffold/pkg/middleware"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/golang-jwt/jwt/v5"
)

func TestJWTStopsUnauthorizedRequests(t *testing.T) {
	secret := []byte("test-secret-for-jwt-response")
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   "test-user",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	}).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		header string
		status int
	}{
		{"缺少token", "", http.StatusUnauthorized},
		{"无效token", "Bearer invalid", http.StatusUnauthorized},
		{"有效token", "Bearer " + token, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := server.New()
			called := false
			h.GET("/protected", middleware.JWT(secret), func(_ context.Context, c *app.RequestContext) {
				called = true
				response.Success(c, true)
			})
			w := ut.PerformRequest(h.Engine, http.MethodGet, "/protected", nil, ut.Header{Key: "Authorization", Value: tc.header})
			if w.Code != tc.status || called != (tc.status == http.StatusOK) {
				t.Fatalf("JWT响应 = %d handler执行=%v body=%s", w.Code, called, w.Body.String())
			}
			if tc.status == http.StatusOK {
				return
			}
			var body response.Envelope
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Header().Get("WWW-Authenticate") != "Bearer" || body.Code != 401 || body.Reason != "UNAUTHORIZED" || body.Msg != "需要有效的 Bearer token" || body.Data != nil {
				t.Fatalf("未认证响应改变: header=%s body=%s", w.Header().Get("WWW-Authenticate"), w.Body.String())
			}
		})
	}
}
