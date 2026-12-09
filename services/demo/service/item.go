package service

import (
	"context"

	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/services/demo/logic/item/dto"
)

func itemResponse(item dto.ItemResponse, err error) (*demo.Item, error) {
	if err != nil {
		return nil, err
	}
	return &demo.Item{Id: item.ID, Name: item.Name}, nil
}

func (h *Handler) Create(ctx context.Context, name string) (*demo.Item, error) {
	return itemResponse(h.items.Create(ctx, dto.CreateRequest{Name: name}))
}

func (h *Handler) Get(ctx context.Context, id string) (*demo.Item, error) {
	return itemResponse(h.items.Get(ctx, dto.GetRequest{ID: id}))
}

func (h *Handler) List(ctx context.Context) ([]*demo.Item, error) {
	items, err := h.items.List(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]*demo.Item, 0, len(items))
	for _, item := range items {
		result = append(result, &demo.Item{Id: item.ID, Name: item.Name})
	}
	return result, nil
}

func (h *Handler) Update(ctx context.Context, id, name string) (*demo.Item, error) {
	return itemResponse(h.items.Update(ctx, dto.UpdateRequest{ID: id, Name: name}))
}

func (h *Handler) Delete(ctx context.Context, id string) error {
	return h.items.Delete(ctx, dto.DeleteRequest{ID: id})
}
