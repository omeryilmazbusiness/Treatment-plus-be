package s3_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	medias3 "github.com/treatment-plus/treatment-plus-be/internal/media/s3"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type fakeObject struct {
	body        []byte
	contentType string
	meta        map[string]string
}

type handlerTransport struct {
	handler http.Handler
}

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if clone.Host == "" {
		clone.Host = clone.URL.Host
	}
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, clone)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func newFakeS3Client(t *testing.T, expectedBucket string, pathStyle bool) *http.Client {
	t.Helper()
	var mu sync.RWMutex
	objects := make(map[string]fakeObject)

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var key string
		trimmed := strings.TrimPrefix(r.URL.Path, "/")
		if pathStyle {
			prefix := expectedBucket + "/"
			if !strings.HasPrefix(trimmed, prefix) {
				http.Error(w, "wrong bucket", http.StatusNotFound)
				return
			}
			key = strings.TrimPrefix(trimmed, prefix)
		} else {
			if !strings.HasPrefix(r.Host, expectedBucket+".") {
				http.Error(w, "wrong virtual host: "+r.Host, http.StatusNotFound)
				return
			}
			key = trimmed
		}

		switch r.Method {
		case http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			meta := make(map[string]string)
			for k, vals := range r.Header {
				lower := strings.ToLower(k)
				if strings.HasPrefix(lower, "x-amz-meta-") && len(vals) > 0 {
					meta[strings.TrimPrefix(lower, "x-amz-meta-")] = vals[0]
				}
			}
			mu.Lock()
			objects[key] = fakeObject{
				body:        body,
				contentType: r.Header.Get("Content-Type"),
				meta:        meta,
			}
			mu.Unlock()
			w.Header().Set("ETag", `"fake-etag"`)
			w.WriteHeader(http.StatusOK)

		case http.MethodGet:
			mu.RLock()
			obj, ok := objects[key]
			mu.RUnlock()
			if !ok {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>Not found</Message></Error>`))
				return
			}
			w.Header().Set("Content-Type", obj.contentType)
			for k, v := range obj.meta {
				w.Header().Set("X-Amz-Meta-"+k, v)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(obj.body)

		case http.MethodDelete:
			mu.Lock()
			delete(objects, key)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	return &http.Client{Transport: handlerTransport{handler: h}}
}

func TestStore_SaveAndGetAsset_RailwayVirtualHostStyle(t *testing.T) {
	const bucket = "railway-test-bucket"
	httpClient := newFakeS3Client(t, bucket, false)

	store, err := medias3.NewWithHTTPClient(config.Object{
		Endpoint:  "https://t3.storageapi.dev",
		Region:    "auto",
		Bucket:    bucket,
		AccessKey: "test-access-key",
		SecretKey: "test-secret-key",
		PathStyle: false,
	}, httpClient)
	if err != nil {
		t.Fatalf("NewWithHTTPClient: %v", err)
	}

	wsA := id.New()
	wsB := id.New()
	assetID := id.New()
	jpegBytes := append([]byte{0xFF, 0xD8, 0xFF, 0xDB}, bytes.Repeat([]byte{0xAB}, 64)...)
	key := wsA.String() + "/logo/" + assetID.String()

	ctxA := ctxkey.WithClinicID(context.Background(), wsA.String())
	ctxB := ctxkey.WithClinicID(context.Background(), wsB.String())

	asset := domain.Asset{
		ID:          assetID,
		WorkspaceID: wsA,
		Key:         key,
		Kind:        domain.KindLogo,
		ContentType: "image/jpeg",
		Bytes:       jpegBytes,
	}

	if err := store.SaveAsset(ctxA, asset); err != nil {
		t.Fatalf("SaveAsset: %v", err)
	}

	got, err := store.GetAsset(ctxA, wsA, key)
	if err != nil {
		t.Fatalf("GetAsset: %v", err)
	}
	if got.ID != assetID || got.WorkspaceID != wsA || got.Kind != domain.KindLogo || got.ContentType != "image/jpeg" {
		t.Fatalf("unexpected asset metadata: %+v", got)
	}
	if !bytes.Equal(got.Bytes, jpegBytes) {
		t.Fatalf("downloaded bytes mismatch")
	}

	// Missing key -> ErrNotFound
	if _, err := store.GetAsset(ctxA, wsA, wsA.String()+"/logo/missing"); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing key, got %v", err)
	}

	// Cross-tenant read -> ErrNotFound
	if _, err := store.GetAsset(ctxB, wsA, key); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant context, got %v", err)
	}
	if _, err := store.GetAsset(ctxB, wsB, key); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for wrong key prefix, got %v", err)
	}

	// Cross-tenant write -> ErrForbidden
	if err := store.SaveAsset(ctxB, asset); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for cross-tenant save, got %v", err)
	}

	// Cross-tenant delete -> ErrForbidden
	if err := store.DeleteAsset(ctxB, wsA, key); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for cross-tenant delete, got %v", err)
	}
	if err := store.DeleteAsset(ctxB, wsB, key); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong-prefix delete, got %v", err)
	}

	// Owner delete removes object from S3
	if err := store.DeleteAsset(ctxA, wsA, key); err != nil {
		t.Fatalf("DeleteAsset: %v", err)
	}
	if _, err := store.GetAsset(ctxA, wsA, key); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	// Deleting again is idempotent
	if err := store.DeleteAsset(ctxA, wsA, key); err != nil {
		t.Fatalf("idempotent DeleteAsset: %v", err)
	}
}
