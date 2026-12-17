package localfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// Store persists uploaded media assets on the local filesystem so uploads
// survive backend restarts when S3 object storage is not configured.
type Store struct {
	mu   sync.RWMutex
	root string
}

func New(rootDir string) (*Store, error) {
	abs, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil, fmt.Errorf("media/localfs: resolve root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("media/localfs: mkdir root: %w", err)
	}
	return &Store{root: abs}, nil
}

func (s *Store) resolvePath(workspaceID id.ID, key string) (string, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if _, err := domain.ValidateKey(workspaceID, clean); err != nil {
		return "", errx.ErrForbidden
	}
	full := filepath.Join(s.root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(s.root, full)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errx.ErrForbidden
	}
	return full, nil
}

func (s *Store) SaveAsset(ctx context.Context, asset domain.Asset) error {
	if err := asset.Validate(); err != nil {
		return err
	}
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != asset.WorkspaceID.String() {
		return errx.ErrForbidden
	}
	full, err := s.resolvePath(asset.WorkspaceID, asset.Key)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return fmt.Errorf("media/localfs: mkdir: %w", err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, asset.Bytes, 0o640); err != nil {
		return fmt.Errorf("media/localfs: write temp: %w", err)
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("media/localfs: rename: %w", err)
	}
	return nil
}

func (s *Store) GetAsset(ctx context.Context, workspaceID id.ID, key string) (domain.Asset, error) {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return domain.Asset{}, errx.ErrNotFound
	}
	full, err := s.resolvePath(workspaceID, key)
	if err != nil {
		return domain.Asset{}, errx.ErrNotFound
	}

	s.mu.RLock()
	f, err := os.Open(full)
	var raw []byte
	if err == nil {
		raw, err = io.ReadAll(io.LimitReader(f, domain.MaxBytes+1))
		_ = f.Close()
	}
	s.mu.RUnlock()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.Asset{}, errx.ErrNotFound
		}
		return domain.Asset{}, fmt.Errorf("media/localfs: read %s: %w", key, err)
	}
	if len(raw) > domain.MaxBytes {
		return domain.Asset{}, errx.New("media_too_large", "stored image exceeds max size", errx.ErrInvalid)
	}

	ct := domain.DetectImage(raw)
	if ct == "" {
		return domain.Asset{}, errx.ErrNotFound
	}

	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	var assetID id.ID
	if parts := strings.Split(cleanKey, "/"); len(parts) == 3 {
		if parsed, err := id.Parse(parts[2]); err == nil {
			assetID = parsed
		}
	}
	return domain.Asset{
		ID:          assetID,
		WorkspaceID: workspaceID,
		Key:         cleanKey,
		Kind:        parseKind(cleanKey),
		ContentType: ct,
		Bytes:       raw,
	}, nil
}

func (s *Store) DeleteAsset(ctx context.Context, workspaceID id.ID, key string) error {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return errx.ErrForbidden
	}
	full, err := s.resolvePath(workspaceID, key)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("media/localfs: remove %s: %w", key, err)
	}
	return nil
}

func parseKind(key string) domain.Kind {
	parts := strings.Split(key, "/")
	if len(parts) >= 2 {
		if k, err := domain.ParseKind(parts[1]); err == nil {
			return k
		}
	}
	return domain.KindOther
}
