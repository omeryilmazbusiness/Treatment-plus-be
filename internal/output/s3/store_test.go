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
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/output/domain"
	outputs3 "github.com/treatment-plus/treatment-plus-be/internal/output/s3"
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

func newFakeS3Client(t *testing.T, expectedBucket string) *http.Client {
	t.Helper()
	var mu sync.RWMutex
	objects := make(map[string]fakeObject)

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, expectedBucket+".") {
			http.Error(w, "wrong virtual host", http.StatusNotFound)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")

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

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	return &http.Client{Transport: handlerTransport{handler: h}}
}

func TestStore_SaveAndGetDocument(t *testing.T) {
	const bucket = "railway-pdf-bucket"
	store, err := outputs3.NewWithHTTPClient(config.Object{
		Endpoint:  "https://t3.storageapi.dev",
		Region:    "auto",
		Bucket:    bucket,
		AccessKey: "ak",
		SecretKey: "sk",
		PathStyle: false,
	}, newFakeS3Client(t, bucket))
	if err != nil {
		t.Fatalf("NewWithHTTPClient: %v", err)
	}

	wsA := id.New()
	wsB := id.New()
	planID := id.New()
	pdfBytes := []byte("%PDF-1.4\nfake pdf content")

	ctxA := ctxkey.WithClinicID(context.Background(), wsA.String())
	ctxB := ctxkey.WithClinicID(context.Background(), wsB.String())

	doc := domain.Document{
		PlanID:      planID,
		WorkspaceID: wsA,
		ContentType: domain.ContentTypePDF,
		PageCount:   24,
		Bytes:       pdfBytes,
		CreatedAt:   time.Now().UTC(),
	}

	if err := store.SaveDocument(ctxA, doc); err != nil {
		t.Fatalf("SaveDocument: %v", err)
	}

	got, err := store.GetDocument(ctxA, wsA, planID)
	if err != nil {
		t.Fatalf("GetDocument: %v", err)
	}
	if got.PlanID != planID || got.WorkspaceID != wsA || got.PageCount != 24 || got.ContentType != domain.ContentTypePDF {
		t.Fatalf("unexpected doc metadata: %+v", got)
	}
	if !bytes.Equal(got.Bytes, pdfBytes) {
		t.Fatalf("pdf bytes mismatch")
	}

	// Missing plan -> ErrNotFound
	if _, err := store.GetDocument(ctxA, wsA, id.New()); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing pdf, got %v", err)
	}

	// Cross-tenant read/write blocked
	if _, err := store.GetDocument(ctxB, wsA, planID); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant read, got %v", err)
	}
	if err := store.SaveDocument(ctxB, doc); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for cross-tenant save, got %v", err)
	}
}

