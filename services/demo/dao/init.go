package dao

import (
	"fmt"

	"example.com/backend-scaffold/pkg/boot"
	"example.com/backend-scaffold/services/demo/dao/item"
)

type Stores struct {
	Items item.Store
}

func Init(driver string, database boot.Database) (*Stores, error) {
	switch driver {
	case "memory":
		return &Stores{Items: item.NewMemory()}, nil
	case "postgres":
		if database == nil {
			return nil, fmt.Errorf("PostgreSQL 数据库未初始化")
		}
		return &Stores{Items: item.NewPostgres(database.GORM())}, nil
	default:
		return nil, fmt.Errorf("不支持的存储驱动 %q", driver)
	}
}
