package logic_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/services/demo/dao"
	"example.com/backend-scaffold/services/demo/logic"
	"github.com/google/uuid"
)

func requireCode(t *testing.T, err error, code int32) {
	t.Helper()
	var domain *errno.Error
	if !errors.As(err, &domain) || domain.Code != code {
		t.Fatalf("错误 = %v，期望业务码 %d", err, code)
	}
}

func TestItemLifecycle(t *testing.T) {
	ctx := context.Background()
	l := logic.New(dao.NewMemory())
	item, err := l.Create(ctx, "  示例名称  ")
	if err != nil || item.Name != "示例名称" {
		t.Fatalf("创建结果 = %+v，错误 = %v", item, err)
	}
	if _, err := uuid.Parse(item.ID); err != nil {
		t.Fatalf("ID 不是 UUID: %q", item.ID)
	}
	got, err := l.Get(ctx, strings.ToUpper(item.ID))
	if err != nil || got != item {
		t.Fatalf("读回 = %+v，错误 = %v", got, err)
	}
	updated, err := l.Update(ctx, item.ID, "  新名称 ")
	if err != nil || updated.Name != "新名称" || updated.ID != item.ID {
		t.Fatalf("更新结果 = %+v，错误 = %v", updated, err)
	}
	got, err = l.Get(ctx, item.ID)
	if err != nil || got != updated {
		t.Fatalf("更新读回 = %+v，错误 = %v", got, err)
	}
	if err := l.Delete(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	_, err = l.Get(ctx, item.ID)
	requireCode(t, err, errno.NotFoundCode)
	_, err = l.Update(ctx, item.ID, "名称")
	requireCode(t, err, errno.NotFoundCode)
	requireCode(t, l.Delete(ctx, item.ID), errno.NotFoundCode)
}

func TestValidationDoesNotWrite(t *testing.T) {
	ctx := context.Background()
	l := logic.New(dao.NewMemory())
	for _, name := range []string{"", " \t\n", strings.Repeat("中", 101)} {
		_, err := l.Create(ctx, name)
		requireCode(t, err, errno.InvalidCode)
	}
	items, err := l.List(ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("无效创建后列表 = %+v，错误 = %v", items, err)
	}
	item, err := l.Create(ctx, strings.Repeat("中", 100))
	if err != nil {
		t.Fatalf("100 字符边界失败: %v", err)
	}
	_, err = l.Update(ctx, item.ID, " ")
	requireCode(t, err, errno.InvalidCode)
	got, err := l.Get(ctx, item.ID)
	if err != nil || got != item {
		t.Fatalf("无效更新改变数据 = %+v，错误 = %v", got, err)
	}
	_, err = l.Get(ctx, "invalid")
	requireCode(t, err, errno.InvalidCode)
	_, err = l.Update(ctx, "invalid", "名称")
	requireCode(t, err, errno.InvalidCode)
	requireCode(t, l.Delete(ctx, "invalid"), errno.InvalidCode)
}
