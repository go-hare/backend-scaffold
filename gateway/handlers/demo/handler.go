package demo

import (
	"context"

	"example.com/backend-scaffold/pkg/response"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"github.com/cloudwego/hertz/pkg/app"
)

type Handler struct{ client demoservice.Client }

func New(client demoservice.Client) *Handler { return &Handler{client: client} }

func (h *Handler) Ping(ctx context.Context, c *app.RequestContext) {
	result, err := h.client.Ping(ctx)
	response.Reply(c, result, err)
}
