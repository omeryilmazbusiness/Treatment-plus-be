package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
)

func TestWriteErrorMapsDomainErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{errx.ErrNotFound, http.StatusNotFound, "not_found"},
		{errx.ErrForbidden, http.StatusForbidden, "forbidden"},
		{errx.ErrConflict, http.StatusConflict, "conflict"},
		{errx.ErrInvalid, http.StatusUnprocessableEntity, "invalid"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		WriteError(rec, tc.err)
		if rec.Code != tc.status {
			t.Fatalf("%v: status %d", tc.err, rec.Code)
		}
		var body errorBody
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Error.Code != tc.code {
			t.Fatalf("code %s", body.Error.Code)
		}
	}
}

func TestAccessLogRecordsInternalErrorCause(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))

	handler := withLogger(log)(accessLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, errors.New(`relation "tp_users" does not exist`))
	})))

	req := httptest.NewRequest(http.MethodPost, "/v1/auth/register", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	logged := buf.String()
	if !strings.Contains(logged, `"level":"ERROR"`) {
		t.Fatalf("expected ERROR level log, got %s", logged)
	}
	if !strings.Contains(logged, `"error_code":"internal"`) {
		t.Fatalf("expected error_code=internal in log, got %s", logged)
	}
	if !strings.Contains(logged, `relation \"tp_users\" does not exist`) {
		t.Fatalf("expected underlying error message in log, got %s", logged)
	}
}
