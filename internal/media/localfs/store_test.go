package localfs_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/media/localfs"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

func TestStorePersistsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	wsID := id.New()
	assetID := id.New()
	key := wsID.String() + "/logo/" + assetID.String() + ".png"
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01}

	store1, err := localfs.New(dir)
	if err != nil {
		t.Fatalf("New store1: %v", err)
	}

	ctx := ctxkey.WithClinicID(context.Background(), wsID.String())
	err = store1.SaveAsset(ctx, domain.Asset{
		ID:          assetID,
		WorkspaceID: wsID,
		Key:         key,
		Kind:        domain.KindLogo,
		ContentType: "image/png",
		Bytes:       pngBytes,
	})
	if err != nil {
		t.Fatalf("SaveAsset: %v", err)
	}

	// Simulate process restart with a fresh Store pointing to the same directory.
	store2, err := localfs.New(dir)
	if err != nil {
		t.Fatalf("New store2: %v", err)
	}

	got, err := store2.GetAsset(ctx, wsID, key)
	if err != nil {
		t.Fatalf("GetAsset after restart: %v", err)
	}
	if !bytes.Equal(got.Bytes, pngBytes) {
		t.Fatalf("bytes mismatch: got %v want %v", got.Bytes, pngBytes)
	}
	if got.ContentType != "image/png" {
		t.Fatalf("content type: got %q want image/png", got.ContentType)
	}
	if got.Kind != domain.KindLogo {
		t.Fatalf("kind: got %q want logo", got.Kind)
	}

	// Cross-tenant isolation check.
	otherCtx := ctxkey.WithClinicID(context.Background(), id.New().String())
	if _, err := store2.GetAsset(otherCtx, wsID, key); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for other workspace, got %v", err)
	}

	// Delete check.
	if err := store2.DeleteAsset(ctx, wsID, key); err != nil {
		t.Fatalf("DeleteAsset: %v", err)
	}
	if _, err := store2.GetAsset(ctx, wsID, key); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
