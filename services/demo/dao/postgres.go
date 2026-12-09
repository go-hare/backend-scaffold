package dao

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/services/demo/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type PostgresStore struct{ db *gorm.DB }

func OpenPostgres(ctx context.Context, dsn string) (*PostgresStore, *sql.DB, error) {
	if dsn == "" {
		return nil, nil, fmt.Errorf("使用 Postgres 时必须设置 DATABASE_DSN")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		return nil, nil, fmt.Errorf("打开 Postgres 失败，请检查 DATABASE_DSN")
	}
	pool, err := db.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("获取 Postgres 连接池失败")
	}
	pool.SetMaxOpenConns(10)
	pool.SetMaxIdleConns(2)
	pool.SetConnMaxLifetime(30 * time.Minute)
	if err := pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("连接 Postgres 失败，请检查数据库状态和 DATABASE_DSN")
	}
	return &PostgresStore{db: db}, pool, nil
}

func (s *PostgresStore) Create(ctx context.Context, item model.Item) error {
	return s.db.WithContext(ctx).Create(&item).Error
}

func (s *PostgresStore) Get(ctx context.Context, id string) (model.Item, error) {
	var item model.Item
	err := s.db.WithContext(ctx).First(&item, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Item{}, errno.NotFound()
	}
	return item, err
}

func (s *PostgresStore) List(ctx context.Context) ([]model.Item, error) {
	items := make([]model.Item, 0)
	err := s.db.WithContext(ctx).Order("id ASC").Find(&items).Error
	return items, err
}

func (s *PostgresStore) Update(ctx context.Context, item model.Item) error {
	result := s.db.WithContext(ctx).Model(&model.Item{}).Where("id = ?", item.ID).Update("name", item.Name)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errno.NotFound()
	}
	return nil
}

func (s *PostgresStore) Delete(ctx context.Context, id string) error {
	result := s.db.WithContext(ctx).Delete(&model.Item{}, "id = ?", id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errno.NotFound()
	}
	return nil
}
