package app

import (
	"context"
	"strings"

	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Service struct {
	store AssetStore
}

func NewService(store AssetStore) *Service {
	return &Service{store: store}
}

func (s *Service) Upload(ctx context.Context, workspaceID id.ID, kind, contentType string, raw []byte) (domain.Asset, error) {
	if workspaceID.IsZero() {
		return domain.Asset{}, errx.New("invalid_workspace_id", "workspace id is required", errx.ErrInvalid)
	}
	k, err := domain.ParseKind(kind)
	if err != nil {
		return domain.Asset{}, err
	}
	ct := sniff(contentType, raw)
	assetID := id.New()
	asset := domain.Asset{
		ID:          assetID,
		WorkspaceID: workspaceID,
		Key:         workspaceID.String() + "/" + k.String() + "/" + assetID.String(),
		Kind:        k,
		ContentType: ct,
		Bytes:       raw,
	}
	if err := asset.Validate(); err != nil {
		return domain.Asset{}, err
	}
	if err := s.store.SaveAsset(ctx, asset); err != nil {
		return domain.Asset{}, err
	}
	return asset, nil
}

func (s *Service) Get(ctx context.Context, workspaceID id.ID, key string) (domain.Asset, error) {
	if workspaceID.IsZero() || strings.TrimSpace(key) == "" {
		return domain.Asset{}, errx.New("invalid_id", "workspace and key required", errx.ErrInvalid)
	}
	return s.store.GetAsset(ctx, workspaceID, key)
}

func (s *Service) Resolve(ctx context.Context, workspaceID id.ID, key string) ([]byte, error) {
	a, err := s.Get(ctx, workspaceID, key)
	if err != nil {
		return nil, err
	}
	return a.Bytes, nil
}

func (s *Service) Delete(ctx context.Context, workspaceID id.ID, key string) error {
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	if workspaceID.IsZero() || key == "" {
		return errx.New("invalid_id", "workspace and key required", errx.ErrInvalid)
	}
	return s.store.DeleteAsset(ctx, workspaceID, key)
}

func sniff(_ string, raw []byte) string {
	return domain.DetectImage(raw)
}
