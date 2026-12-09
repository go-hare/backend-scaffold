package item_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	itemdao "example.com/backend-scaffold/services/demo/dao/item"
	"example.com/backend-scaffold/services/demo/logic/item"
	"example.com/backend-scaffold/services/demo/logic/item/dto"
	"github.com/google/uuid"
)

func requireStatus(t *testing.T, err error, code int32, reason string) {
	t.Helper()
	var domain *errno.Error
	if !errors.As(err, &domain) || domain.Code != code || domain.Reason != reason {
		t.Fatalf("错误 = %v，期望状态 %d/%s", err, code, reason)
	}
}

func TestItemLifecycle(t *testing.T) {
	ctx := context.Background()
	l := item.New(itemdao.NewMemory())
	item, err := l.Create(ctx, dto.CreateRequest{Name: "  示例名称  "})
	if err != nil || item.Name != "示例名称" {
		t.Fatalf("创建结果 = %+v，错误 = %v", item, err)
	}
	if _, err := uuid.Parse(item.ID); err != nil {
		t.Fatalf("ID 不是 UUID: %q", item.ID)
	}
	got, err := l.Get(ctx, dto.GetRequest{ID: strings.ToUpper(item.ID)})
	if err != nil || got != item {
		t.Fatalf("读回 = %+v，错误 = %v", got, err)
	}
	updated, err := l.Update(ctx, dto.UpdateRequest{ID: item.ID, Name: "  新名称 "})
	if err != nil || updated.Name != "新名称" || updated.ID != item.ID {
		t.Fatalf("更新结果 = %+v，错误 = %v", updated, err)
	}
	got, err = l.Get(ctx, dto.GetRequest{ID: item.ID})
	if err != nil || got != updated {
		t.Fatalf("更新读回 = %+v，错误 = %v", got, err)
	}
	if err := l.Delete(ctx, dto.DeleteRequest{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = l.Get(ctx, dto.GetRequest{ID: item.ID})
	requireStatus(t, err, http.StatusNotFound, "NOT_FOUND")
	_, err = l.Update(ctx, dto.UpdateRequest{ID: item.ID, Name: "名称"})
	requireStatus(t, err, http.StatusNotFound, "NOT_FOUND")
	requireStatus(t, l.Delete(ctx, dto.DeleteRequest{ID: item.ID}), http.StatusNotFound, "NOT_FOUND")
}

func TestValidationDoesNotWrite(t *testing.T) {
	ctx := context.Background()
	l := item.New(itemdao.NewMemory())
	for _, name := range []string{"", " \t\n", strings.Repeat("中", 101)} {
		_, err := l.Create(ctx, dto.CreateRequest{Name: name})
		requireStatus(t, err, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	items, err := l.List(ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("无效创建后列表 = %+v，错误 = %v", items, err)
	}
	item, err := l.Create(ctx, dto.CreateRequest{Name: strings.Repeat("中", 100)})
	if err != nil {
		t.Fatalf("100 字符边界失败: %v", err)
	}
	_, err = l.Update(ctx, dto.UpdateRequest{ID: item.ID, Name: " "})
	requireStatus(t, err, http.StatusBadRequest, "INVALID_ARGUMENT")
	got, err := l.Get(ctx, dto.GetRequest{ID: item.ID})
	if err != nil || got != item {
		t.Fatalf("无效更新改变数据 = %+v，错误 = %v", got, err)
	}
	_, err = l.Get(ctx, dto.GetRequest{ID: "invalid"})
	requireStatus(t, err, http.StatusBadRequest, "INVALID_ARGUMENT")
	_, err = l.Update(ctx, dto.UpdateRequest{ID: "invalid", Name: "名称"})
	requireStatus(t, err, http.StatusBadRequest, "INVALID_ARGUMENT")
	requireStatus(t, l.Delete(ctx, dto.DeleteRequest{ID: "invalid"}), http.StatusBadRequest, "INVALID_ARGUMENT")
}
