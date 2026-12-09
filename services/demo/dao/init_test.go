package dao_test

import (
	"context"
	"testing"

	"example.com/backend-scaffold/services/demo/dao"
	"example.com/backend-scaffold/services/demo/model"
)

func TestMemoryStoresIsolation(t *testing.T) {
	ctx := context.Background()
	first, err := dao.Init("memory", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := dao.Init("memory", nil)
	if err != nil {
		t.Fatal(err)
	}
	item := model.Item{ID: "local", Name: "示例"}
	if err := first.Items.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	got, err := first.Items.Get(ctx, item.ID)
	if err != nil || got != item {
		t.Fatalf("组装后的Store读回 = %+v，错误 = %v", got, err)
	}
	items, err := second.Items.List(ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("独立组装共享了状态 = %+v，错误 = %v", items, err)
	}
}

func TestStoresRejectUnknownDriverAndMissingDatabase(t *testing.T) {
	for _, driver := range []string{"unknown", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			stores, err := dao.Init(driver, nil)
			if err == nil || stores != nil {
				t.Fatalf("无效组装返回 stores=%v，错误=%v", stores, err)
			}
		})
	}
}
