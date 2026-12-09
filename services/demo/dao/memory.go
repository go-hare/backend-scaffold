package dao

import (
	"context"
	"sort"
	"sync"

	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/services/demo/model"
)

type MemoryStore struct {
	mu    sync.RWMutex
	items map[string]model.Item
}

func NewMemory() *MemoryStore { return &MemoryStore{items: make(map[string]model.Item)} }

func (s *MemoryStore) Create(ctx context.Context, item model.Item) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[item.ID] = item
	return nil
}

func (s *MemoryStore) Get(ctx context.Context, id string) (model.Item, error) {
	if err := ctx.Err(); err != nil {
		return model.Item{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[id]
	if !ok {
		return model.Item{}, errno.NotFound()
	}
	return item, nil
}

func (s *MemoryStore) List(ctx context.Context) ([]model.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	items := make([]model.Item, 0, len(s.items))
	for _, item := range s.items {
		items = append(items, item)
	}
	s.mu.RUnlock()
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *MemoryStore) Update(ctx context.Context, item model.Item) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[item.ID]; !ok {
		return errno.NotFound()
	}
	s.items[item.ID] = item
	return nil
}

func (s *MemoryStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[id]; !ok {
		return errno.NotFound()
	}
	delete(s.items, id)
	return nil
}
