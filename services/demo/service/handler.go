package service

import (
	"context"
	"errors"

	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/pkg/errno"
	applog "example.com/backend-scaffold/pkg/log"
	"example.com/backend-scaffold/services/demo/logic"
	"example.com/backend-scaffold/services/demo/model"
)

type Handler struct{ logic *logic.Logic }

func New(l *logic.Logic) *Handler { return &Handler{logic: l} }

func businessError(err error) error {
	if err == nil {
		return nil
	}
	var domain *errno.Error
	if errors.As(err, &domain) {
		return &demo.BusinessError{Code: domain.Code, Message: domain.Message}
	}
	internal := errno.Internal()
	return &demo.BusinessError{Code: internal.Code, Message: internal.Message}
}

func itemResponse(item model.Item, err error) (*demo.Item, error) {
	if err != nil {
		return nil, businessError(err)
	}
	return &demo.Item{Id: item.ID, Name: item.Name}, nil
}

func (h *Handler) Ping(ctx context.Context) (*demo.PingResponse, error) {
	return &demo.PingResponse{Message: "pong", RequestId: applog.RequestID(ctx)}, nil
}

func (h *Handler) Create(ctx context.Context, name string) (*demo.Item, error) {
	return itemResponse(h.logic.Create(ctx, name))
}

func (h *Handler) Get(ctx context.Context, id string) (*demo.Item, error) {
	return itemResponse(h.logic.Get(ctx, id))
}

func (h *Handler) List(ctx context.Context) ([]*demo.Item, error) {
	items, err := h.logic.List(ctx)
	if err != nil {
		return nil, businessError(err)
	}
	result := make([]*demo.Item, 0, len(items))
	for _, item := range items {
		result = append(result, &demo.Item{Id: item.ID, Name: item.Name})
	}
	return result, nil
}

func (h *Handler) Update(ctx context.Context, id, name string) (*demo.Item, error) {
	return itemResponse(h.logic.Update(ctx, id, name))
}

func (h *Handler) Delete(ctx context.Context, id string) error {
	return businessError(h.logic.Delete(ctx, id))
}
