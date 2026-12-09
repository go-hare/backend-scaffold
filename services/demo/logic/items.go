package logic

import (
	"context"
	"strings"
	"unicode/utf8"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/services/demo/dao"
	"example.com/backend-scaffold/services/demo/model"
	"github.com/google/uuid"
)

type Logic struct{ store dao.Store }

func New(store dao.Store) *Logic { return &Logic{store: store} }

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "", errno.Invalid("名称去除首尾空白后必须为 1 到 100 个字符")
	}
	return name, nil
}

func validID(id string) (string, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", errno.Invalid("id 必须为 UUID")
	}
	return parsed.String(), nil
}

func (l *Logic) Create(ctx context.Context, name string) (model.Item, error) {
	name, err := validName(name)
	if err != nil {
		return model.Item{}, err
	}
	item := model.Item{ID: uuid.NewString(), Name: name}
	if err := l.store.Create(ctx, item); err != nil {
		return model.Item{}, err
	}
	return item, nil
}

func (l *Logic) Get(ctx context.Context, id string) (model.Item, error) {
	id, err := validID(id)
	if err != nil {
		return model.Item{}, err
	}
	return l.store.Get(ctx, id)
}

func (l *Logic) List(ctx context.Context) ([]model.Item, error) { return l.store.List(ctx) }

func (l *Logic) Update(ctx context.Context, id, name string) (model.Item, error) {
	id, err := validID(id)
	if err != nil {
		return model.Item{}, err
	}
	name, err = validName(name)
	if err != nil {
		return model.Item{}, err
	}
	item := model.Item{ID: id, Name: name}
	if err := l.store.Update(ctx, item); err != nil {
		return model.Item{}, err
	}
	return item, nil
}

func (l *Logic) Delete(ctx context.Context, id string) error {
	id, err := validID(id)
	if err != nil {
		return err
	}
	return l.store.Delete(ctx, id)
}
