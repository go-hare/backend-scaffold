package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"example.com/backend-scaffold/pkg/errno"
	applog "example.com/backend-scaffold/pkg/log"
	"example.com/backend-scaffold/pkg/response"
	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func RequestLog(logger *slog.Logger) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := uuid.NewString()
		ctx = metainfo.WithPersistentValue(ctx, "request_id", id)
		ctx = applog.With(ctx, applog.KeyRequestID, id)
		c.Response.Header.Set("X-Request-ID", id)
		start := time.Now()
		c.Next(ctx)
		subject, _ := c.Get("authenticated_subject")
		logger.InfoContext(ctx, "HTTP 请求完成", "request_id", id, "subject", subject,
			"method", string(c.Method()), "path", string(c.Path()), "status", c.Response.StatusCode(), "duration_ms", time.Since(start).Milliseconds())
	}
}

func JWT(secret []byte) app.HandlerFunc {
	parser := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	return func(ctx context.Context, c *app.RequestContext) {
		parts := strings.Fields(string(c.GetHeader("Authorization")))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			unauthorized(c)
			return
		}
		claims := new(jwt.RegisteredClaims)
		token, err := parser.ParseWithClaims(parts[1], claims, func(*jwt.Token) (any, error) { return secret, nil })
		if err != nil || !token.Valid || strings.TrimSpace(claims.Subject) == "" {
			unauthorized(c)
			return
		}
		c.Set("authenticated_subject", claims.Subject)
		ctx = applog.With(ctx, applog.KeyUserID, claims.Subject)
		ctx = metainfo.WithPersistentValue(ctx, "user_id", claims.Subject)
		c.Next(ctx)
	}
}

func unauthorized(c *app.RequestContext) {
	c.Header("WWW-Authenticate", "Bearer")
	response.Abort(c, errno.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要有效的 Bearer token"))
}
