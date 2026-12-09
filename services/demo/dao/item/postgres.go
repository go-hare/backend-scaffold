package item

import (
	"context"
	"errors"
	"net/http"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/services/demo/model"
	"gorm.io/gorm"
)

type PostgresStore struct{ db *gorm.DB }

func NewPostgres(db *gorm.DB) Store { return &PostgresStore{db: db} }

func (s *PostgresStore) Create(ctx context.Context, item model.Item) error {
	return s.db.WithContext(ctx).Create(&item).Error
}

func (s *PostgresStore) Get(ctx context.Context, id string) (model.Item, error) {
	var item model.Item
	err := s.db.WithContext(ctx).First(&item, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Item{}, errno.New(http.StatusNotFound, "NOT_FOUND", "记录不存在")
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
		return errno.New(http.StatusNotFound, "NOT_FOUND", "记录不存在")
	}
	return nil
}

func (s *PostgresStore) Delete(ctx context.Context, id string) error {
	result := s.db.WithContext(ctx).Delete(&model.Item{}, "id = ?", id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errno.New(http.StatusNotFound, "NOT_FOUND", "记录不存在")
	}
	return nil
}
