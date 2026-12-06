package httpx

import (
	"net/http"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

const headerRequestID = "X-Request-Id"

func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := sanitizeRequestID(r.Header.Get(headerRequestID))
		if rid == "" {
			rid = id.New().String()
		}
		w.Header().Set(headerRequestID, rid)
		ctx := ctxkey.WithTraceID(r.Context(), rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func sanitizeRequestID(raw string) string {
	if len(raw) == 0 || len(raw) > 64 {
		return ""
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		valid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
		if !valid {
			return ""
		}
	}
	return raw
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func maxBytes(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if n > 0 && r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, n)
			}
			next.ServeHTTP(w, r)
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	code    int
	err     error
	errCode string
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func recordResponseError(w http.ResponseWriter, err error, code string) {
	for w != nil {
		if sw, ok := w.(*statusWriter); ok {
			sw.err = err
			sw.errCode = code
			return
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return
		}
		w = u.Unwrap()
	}
}

func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r)
		l := loggerFrom(r.Context())
		if l == nil {
			return
		}
		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.code,
			"dur_ms", time.Since(start).Milliseconds(),
			"trace_id", ctxkey.TraceID(r.Context()),
		}
		if cid := ctxkey.ClinicID(r.Context()); cid != "" {
			attrs = append(attrs, "clinic_id", cid)
		}
		if uid := ctxkey.UserID(r.Context()); uid != "" {
			attrs = append(attrs, "user_id", uid)
		}
		if sw.errCode != "" {
			attrs = append(attrs, "error_code", sw.errCode)
		}
		if sw.err != nil {
			attrs = append(attrs, "error", sw.err.Error())
		}
		switch {
		case sw.code >= http.StatusInternalServerError:
			l.Error("http", attrs...)
		case sw.code >= http.StatusBadRequest:
			l.Warn("http", attrs...)
		default:
			l.Info("http", attrs...)
		}
	})
}
