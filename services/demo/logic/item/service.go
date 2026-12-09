package item

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"example.com/backend-scaffold/pkg/errno"
	itemdao "example.com/backend-scaffold/services/demo/dao/item"
	"example.com/backend-scaffold/services/demo/logic/item/dto"
	"example.com/backend-scaffold/services/demo/model"
	"github.com/google/uuid"
)

type Logic interface {
	Create(context.Context, dto.CreateRequest) (dto.ItemResponse, error)
	Get(context.Context, dto.GetRequest) (dto.ItemResponse, error)
	List(context.Context) ([]dto.ItemResponse, error)
	Update(context.Context, dto.UpdateRequest) (dto.ItemResponse, error)
	Delete(context.Context, dto.DeleteRequest) error
}

type logic struct{ store itemdao.Store }

func New(store itemdao.Store) Logic { return &logic{store: store} }

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "", errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "名称去除首尾空白后必须为 1 到 100 个字符")
	}
	return name, nil
}

func validID(id string) (string, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "id 必须为 UUID")
	}
	return parsed.String(), nil
}

func (l *logic) Create(ctx context.Context, req dto.CreateRequest) (dto.ItemResponse, error) {
	name, err := validName(req.Name)
	if err != nil {
		return dto.ItemResponse{}, err
	}
	item := model.Item{ID: uuid.NewString(), Name: name}
	if err := l.store.Create(ctx, item); err != nil {
		return dto.ItemResponse{}, err
	}
	return dto.ItemResponse{ID: item.ID, Name: item.Name}, nil
}

func (l *logic) Get(ctx context.Context, req dto.GetRequest) (dto.ItemResponse, error) {
	id, err := validID(req.ID)
	if err != nil {
		return dto.ItemResponse{}, err
	}
	item, err := l.store.Get(ctx, id)
	if err != nil {
		return dto.ItemResponse{}, err
	}
	return dto.ItemResponse{ID: item.ID, Name: item.Name}, nil
}

func (l *logic) List(ctx context.Context) ([]dto.ItemResponse, error) {
	items, err := l.store.List(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]dto.ItemResponse, 0, len(items))
	for _, item := range items {
		result = append(result, dto.ItemResponse{ID: item.ID, Name: item.Name})
	}
	return result, nil
}

func (l *logic) Update(ctx context.Context, req dto.UpdateRequest) (dto.ItemResponse, error) {
	id, err := validID(req.ID)
	if err != nil {
		return dto.ItemResponse{}, err
	}
	name, err := validName(req.Name)
	if err != nil {
		return dto.ItemResponse{}, err
	}
	item := model.Item{ID: id, Name: name}
	if err := l.store.Update(ctx, item); err != nil {
		return dto.ItemResponse{}, err
	}
	return dto.ItemResponse{ID: item.ID, Name: item.Name}, nil
}

func (l *logic) Delete(ctx context.Context, req dto.DeleteRequest) error {
	id, err := validID(req.ID)
	if err != nil {
		return err
	}
	return l.store.Delete(ctx, id)
}
