package router

import (
	"context"
	"net/http"

	"example.com/backend-scaffold/gateway/handlers/demo"
	"example.com/backend-scaffold/gateway/handlers/item"
	"example.com/backend-scaffold/pkg/middleware"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
)

func Register(h *server.Hertz, itemHandler *item.Handler, demoHandler *demo.Handler, secret []byte) {
	h.GET("/v1/demo/ping", demoHandler.Ping)
	items := h.Group("/v1/items", middleware.JWT(secret))
	items.POST("", itemHandler.Create)
	items.GET("", itemHandler.List)
	items.GET("/:id", itemHandler.Get)
	items.PUT("/:id", itemHandler.Update)
	items.DELETE("/:id", itemHandler.Delete)
	h.NoRoute(func(_ context.Context, c *app.RequestContext) {
		response.Write(c, http.StatusNotFound, response.Envelope{Code: http.StatusNotFound, Reason: "NOT_FOUND", Msg: "路由不存在"})
	})
	h.NoMethod(func(_ context.Context, c *app.RequestContext) {
		response.Write(c, http.StatusMethodNotAllowed, response.Envelope{Code: http.StatusMethodNotAllowed, Reason: "METHOD_NOT_ALLOWED", Msg: "请求方法不支持"})
	})
}
