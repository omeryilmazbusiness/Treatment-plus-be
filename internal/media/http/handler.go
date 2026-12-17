package http

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/media/app"
	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/httpx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type ShareTokenVerifier func(ctx context.Context, rawToken string, clinicID id.ID) error

type Handler struct {
	svc           *app.Service
	auth          *authn.JWT
	shareVerifier ShareTokenVerifier
}

func NewHandler(svc *app.Service, auth *authn.JWT) *Handler {
	return &Handler{svc: svc, auth: auth}
}

func (h *Handler) WithShareTokenVerifier(fn ShareTokenVerifier) *Handler {
	h.shareVerifier = fn
	return h
}

func (h *Handler) Register(r chi.Router) {
	r.Group(func(r chi.Router) {
		if h.auth != nil {
			r.Use(h.auth.Require)
		}
		r.Post("/media", h.upload)
		r.Delete("/media/*", h.delete)
	})
	r.Get("/media/*", h.serve)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "*")
	if key == "" {
		key = r.URL.Query().Get("key")
	}
	key = strings.TrimPrefix(key, "/")
	if key == "" {
		httpx.WriteError(w, errx.New("invalid_key", "media key required", errx.ErrInvalid))
		return
	}

	parts := strings.Split(key, "/")
	if len(parts) != 3 {
		httpx.WriteError(w, errx.New("invalid_key", "invalid media key format", errx.ErrInvalid))
		return
	}
	wsID, err := id.Parse(parts[0])
	if err != nil {
		httpx.WriteError(w, errx.New("invalid_key", "invalid workspace id in key", errx.ErrInvalid))
		return
	}
	kind, err := domain.ValidateKey(wsID, key)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if kind.IsPHI() && h.auth != nil {
		if err := h.authorizePHI(r, wsID); err != nil {
			httpx.WriteError(w, err)
			return
		}
	}

	ctx := ctxkey.WithClinicID(r.Context(), wsID.String())

	asset, err := h.svc.Get(ctx, wsID, key)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	w.Header().Set("Content-Type", asset.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(asset.Bytes)))
	if asset.Kind.IsPHI() {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(asset.Bytes)
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	wsID, err := workspaceID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxBytes+2<<20)
	if err := r.ParseMultipartForm(domain.MaxBytes + 1<<20); err != nil {
		httpx.WriteError(w, errx.New("invalid_media", "multipart image is required", errx.ErrInvalid))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, errx.New("invalid_media", "file field is required", errx.ErrInvalid))
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, domain.MaxBytes+1))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	kind := r.FormValue("kind")
	ct := header.Header.Get("Content-Type")
	asset, err := h.svc.Upload(r.Context(), wsID, kind, ct, raw)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"key":          asset.Key,
		"kind":         asset.Kind,
		"content_type": asset.ContentType,
		"size":         len(asset.Bytes),
	})
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	wsID, err := workspaceID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	key := chi.URLParam(r, "*")
	if key == "" {
		key = r.URL.Query().Get("key")
	}
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	if key == "" {
		httpx.WriteError(w, errx.New("invalid_key", "media key required", errx.ErrInvalid))
		return
	}
	kind, err := domain.ValidateKey(wsID, key)
	if err != nil {
		httpx.WriteError(w, errx.ErrForbidden)
		return
	}
	if ctxkey.Role(r.Context()) == "staff" && !kind.IsPHI() {
		httpx.WriteError(w, errx.New("owner_only", "only the clinic owner can delete clinic branding media", errx.ErrForbidden))
		return
	}
	if err := h.svc.Delete(r.Context(), wsID, key); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) authorizePHI(r *http.Request, wsID id.ID) error {
	// 1. Check Bearer JWT (header or query fallback for <img> elements).
	rawJWT := ""
	if hdr := strings.TrimSpace(r.Header.Get("Authorization")); len(hdr) > 7 && strings.EqualFold(hdr[:7], "Bearer ") {
		rawJWT = strings.TrimSpace(hdr[7:])
	} else if q := strings.TrimSpace(r.URL.Query().Get("access_token")); q != "" {
		rawJWT = q
	}
	if rawJWT != "" {
		p, err := h.auth.ParseAccess(rawJWT)
		if err != nil {
			return errx.ErrUnauthenticated
		}
		if p.Role == identitydomain.RoleAdmin || p.WorkspaceID == wsID {
			return nil
		}
		return errx.ErrForbidden
	}

	// 2. Check active share link token for patient-facing presentations.
	if shareTok := strings.TrimSpace(r.URL.Query().Get("share_token")); shareTok != "" && h.shareVerifier != nil {
		if err := h.shareVerifier(r.Context(), shareTok, wsID); err == nil {
			return nil
		}
		return errx.ErrForbidden
	}

	return errx.ErrUnauthenticated
}

func workspaceID(r *http.Request) (id.ID, error) {
	raw := ctxkey.ClinicID(r.Context())
	if raw == "" {
		return id.ID{}, errx.ErrUnauthenticated
	}
	return id.Parse(raw)
}
