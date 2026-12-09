package router

import (
	"context"

	"example.com/backend-scaffold/gateway/handlers"
	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/pkg/middleware"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
)

func Register(h *server.Hertz, handler *handlers.Handler, secret []byte) {
	h.GET("/api/health", func(_ context.Context, c *app.RequestContext) {
		handlers.Success(c, map[string]string{"status": "ok"})
	})
	h.GET("/ready", func(_ context.Context, c *app.RequestContext) {
		handlers.Success(c, map[string]string{"status": "ready", "scope": "process"})
	})
	h.GET("/v1/demo/ping", handler.Ping)
	items := h.Group("/v1/items", middleware.JWT(secret))
	items.POST("", handler.Create)
	items.GET("", handler.List)
	items.GET("/:id", handler.Get)
	items.PUT("/:id", handler.Update)
	items.DELETE("/:id", handler.Delete)
	h.NoRoute(func(_ context.Context, c *app.RequestContext) {
		c.JSON(404, handlers.Envelope{Code: errno.NotFoundCode, Msg: "路由不存在"})
	})
	h.NoMethod(func(_ context.Context, c *app.RequestContext) {
		c.JSON(405, handlers.Envelope{Code: errno.InvalidCode, Msg: "请求方法不支持"})
	})
}
