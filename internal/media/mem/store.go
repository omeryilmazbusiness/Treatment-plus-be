package mem

import (
	"context"
	"strings"
	"sync"

	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Store struct {
	mu   sync.RWMutex
	data map[string]domain.Asset
}

func New() *Store {
	return &Store{data: make(map[string]domain.Asset)}
}

func denyRead(ctx context.Context, wsID id.ID) bool {
	raw := ctxkey.ClinicID(ctx)
	return raw != "" && raw != wsID.String()
}

func (s *Store) SaveAsset(ctx context.Context, asset domain.Asset) error {
	if err := asset.Validate(); err != nil {
		return err
	}
	if denyRead(ctx, asset.WorkspaceID) {
		return errx.ErrForbidden
	}
	cleanKey := strings.TrimPrefix(strings.TrimSpace(asset.Key), "/")
	if _, err := domain.ValidateKey(asset.WorkspaceID, cleanKey); err != nil {
		return errx.ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := asset
	cp.Key = cleanKey
	cp.Bytes = append([]byte(nil), asset.Bytes...)
	s.data[asset.WorkspaceID.String()+"|"+cleanKey] = cp
	return nil
}

func (s *Store) GetAsset(ctx context.Context, workspaceID id.ID, key string) (domain.Asset, error) {
	if denyRead(ctx, workspaceID) {
		return domain.Asset{}, errx.ErrNotFound
	}
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if _, err := domain.ValidateKey(workspaceID, cleanKey); err != nil {
		return domain.Asset{}, errx.ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.data[workspaceID.String()+"|"+cleanKey]
	if !ok {
		return domain.Asset{}, errx.ErrNotFound
	}
	a.Bytes = append([]byte(nil), a.Bytes...)
	return a, nil
}

func (s *Store) DeleteAsset(ctx context.Context, workspaceID id.ID, key string) error {
	if denyRead(ctx, workspaceID) {
		return errx.ErrForbidden
	}
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if _, err := domain.ValidateKey(workspaceID, cleanKey); err != nil {
		return errx.ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, workspaceID.String()+"|"+cleanKey)
	return nil
}
