package http_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	mediaapp "github.com/treatment-plus/treatment-plus-be/internal/media/app"
	mediahttp "github.com/treatment-plus/treatment-plus-be/internal/media/http"
	mediamem "github.com/treatment-plus/treatment-plus-be/internal/media/mem"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

var jpegSOF = []byte{0xFF, 0xD8, 0xFF, 0xDB, 0x00, 0x43, 0x00}

func TestMediaUploadAndReject(t *testing.T) {
	clk := clock.System{}
	jwtAuth, err := authn.NewJWT(config.Auth{JWTAccessSecret: "test-jwt-secret-min-32-bytes-long!", AccessTTL: 15 * time.Minute}, clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := mediaapp.NewService(mediamem.New())
	r := chi.NewRouter()
	r.Route("/v1", func(v1 chi.Router) {
		mediahttp.NewHandler(svc, jwtAuth).Register(v1)
	})
	ws, user := id.New(), id.New()
	token, _, err := jwtAuth.Issue(user, ws, identitydomain.RoleClinic, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, _ := w.CreateFormFile("file", "logo.jpg")
	_, _ = fw.Write(append(jpegSOF, bytes.Repeat([]byte{0}, 64)...))
	_ = w.WriteField("kind", "logo")
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/v1/media", &body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["key"] == nil || out["kind"] != "logo" {
		t.Fatalf("%v", out)
	}
	uploadedKey, _ := out["key"].(string)

	// Cross-tenant delete must be forbidden
	otherWs, otherUser := id.New(), id.New()
	otherTok, _, err := jwtAuth.Issue(otherUser, otherWs, identitydomain.RoleClinic, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	crossDel := httptest.NewRequest(http.MethodDelete, "/v1/media/"+uploadedKey, nil)
	crossDel.Header.Set("Authorization", "Bearer "+otherTok)
	crossRec := httptest.NewRecorder()
	r.ServeHTTP(crossRec, crossDel)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant delete, got %d", crossRec.Code)
	}

	// Owner delete removes object and subsequent GET returns 404
	delReq := httptest.NewRequest(http.MethodDelete, "/v1/media/"+uploadedKey, nil)
	delReq.Header.Set("Authorization", "Bearer "+token)
	delRec := httptest.NewRecorder()
	r.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d %s", delRec.Code, delRec.Body.String())
	}
	getAfterDel := httptest.NewRequest(http.MethodGet, "/v1/media/"+uploadedKey, nil)
	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, getAfterDel)
	if getRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", getRec.Code)
	}

	bad := httptest.NewRequest(http.MethodPost, "/v1/media", bytes.NewReader([]byte("nope")))
	bad.Header.Set("Authorization", "Bearer "+token)
	bad.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	r.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", badRec.Code)
	}

	// Non-media bucket prefixes (e.g. pdfs) must be rejected on GET and DELETE
	pdfGet := httptest.NewRequest(http.MethodGet, "/v1/media/"+ws.String()+"/pdfs/"+id.New().String()+".pdf", nil)
	pdfGetRec := httptest.NewRecorder()
	r.ServeHTTP(pdfGetRec, pdfGet)
	if pdfGetRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for pdfs prefix GET, got %d", pdfGetRec.Code)
	}
	pdfDel := httptest.NewRequest(http.MethodDelete, "/v1/media/"+ws.String()+"/pdfs/"+id.New().String()+".pdf", nil)
	pdfDel.Header.Set("Authorization", "Bearer "+token)
	pdfDelRec := httptest.NewRecorder()
	r.ServeHTTP(pdfDelRec, pdfDel)
	if pdfDelRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for pdfs prefix DELETE, got %d", pdfDelRec.Code)
	}
}
