package item

import (
	"context"

	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/request"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app"
)

type Handler struct{ client demoservice.Client }

func New(client demoservice.Client) *Handler { return &Handler{client: client} }

func (h *Handler) Create(ctx context.Context, c *app.RequestContext) {
	var req CreateRequest
	if err := request.BindAndValidate(c, &req); err != nil {
		response.Reply(c, nil, err)
		return
	}
	result, err := h.client.Create(ctx, req.Name)
	response.Reply(c, result, err)
}

func (h *Handler) Get(ctx context.Context, c *app.RequestContext) {
	var req GetRequest
	if err := request.BindAndValidate(c, &req); err != nil {
		response.Reply(c, nil, err)
		return
	}
	result, err := h.client.Get(ctx, req.ID)
	response.Reply(c, result, err)
}

func (h *Handler) List(ctx context.Context, c *app.RequestContext) {
	result, err := h.client.List(ctx)
	response.Reply(c, result, err)
}

func (h *Handler) Update(ctx context.Context, c *app.RequestContext) {
	var req UpdateRequest
	if err := request.BindAndValidate(c, &req); err != nil {
		response.Reply(c, nil, err)
		return
	}
	result, err := h.client.Update(ctx, req.ID, req.Name)
	response.Reply(c, result, err)
}

func (h *Handler) Delete(ctx context.Context, c *app.RequestContext) {
	var req DeleteRequest
	if err := request.BindAndValidate(c, &req); err != nil {
		response.Reply(c, nil, err)
		return
	}
	response.Reply(c, map[string]bool{"deleted": true}, h.client.Delete(ctx, req.ID))
}
