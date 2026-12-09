package item_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	dao "example.com/backend-scaffold/services/demo/dao/item"
	"example.com/backend-scaffold/services/demo/model"
)

func TestMemoryConcurrentAndStableList(t *testing.T) {
	store := dao.NewMemory()
	ctx := context.Background()
	var wg sync.WaitGroup
	for n := range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item := model.Item{ID: fmt.Sprintf("%03d", n), Name: "初始"}
			if err := store.Create(ctx, item); err != nil {
				t.Error(err)
			}
			item.Name = "更新"
			if err := store.Update(ctx, item); err != nil {
				t.Error(err)
			}
			if _, err := store.List(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for range 5 {
		items, err := store.List(ctx)
		if err != nil || len(items) != 64 {
			t.Fatalf("列表数量 = %d，错误 = %v", len(items), err)
		}
		for n, item := range items {
			if item.ID != fmt.Sprintf("%03d", n) || item.Name != "更新" {
				t.Fatalf("列表顺序或更新读回错误: %+v", item)
			}
		}
		items[0].Name = "外部修改"
	}
}

func TestMemoryMissingAndCancellation(t *testing.T) {
	store := dao.NewMemory()
	ctx := context.Background()
	_, err := store.Get(ctx, "missing")
	var domain *errno.Error
	if !errors.As(err, &domain) || domain.Code != http.StatusNotFound || domain.Reason != "NOT_FOUND" {
		t.Fatalf("未找到错误 = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.Create(cancelled, model.Item{ID: "cancelled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误 = %v", err)
	}
	items, err := store.List(ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("取消写入仍产生记录: %+v，%v", items, err)
	}
}
