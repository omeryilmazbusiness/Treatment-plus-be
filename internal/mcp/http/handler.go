// Package http exposes the OAuth 2.1 authorization server and the MCP endpoint.
package http

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/app"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/httpx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

const (
	csrfCookie   = "tp_mcp_csrf"
	maxBodyBytes = 256 * 1024
)

var supportedVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// Handler serves /.well-known/*, /oauth/*, /mcp (root) and /v1/mcp/connections (JWT).
type Handler struct {
	oauth   *app.OAuth
	tools   *app.Tools
	jwt     *authn.JWT
	baseURL string // public origin, no trailing slash
	origins map[string]bool
	log     *slog.Logger
	secure  bool
}

func NewHandler(o *app.OAuth, t *app.Tools, jwt *authn.JWT, baseURL string, extraOrigins []string, log *slog.Logger) *Handler {
	baseURL = strings.TrimRight(baseURL, "/")
	origins := map[string]bool{baseURL: true, "https://claude.ai": true, "https://claude.com": true, "https://www.claude.ai": true}
	for _, o := range extraOrigins {
		origins[strings.TrimRight(o, "/")] = true
	}
	if log == nil {
		log = slog.Default()
	}
	return &Handler{oauth: o, tools: t, jwt: jwt, baseURL: baseURL, origins: origins, log: log, secure: strings.HasPrefix(baseURL, "https://")}
}

// Register mounts the authenticated owner-facing controls under /v1.
func (h *Handler) Register(r chi.Router) {
	r.Group(func(r chi.Router) {
		if h.jwt != nil {
			r.Use(h.jwt.Require)
		}
		r.Get("/mcp/connections", h.listConnections)
		r.Delete("/mcp/connections", h.revokeConnections)
	})
}

// RegisterRoot mounts the protocol endpoints at the server root.
func (h *Handler) RegisterRoot(r chi.Router) {
	r.Get("/.well-known/oauth-protected-resource", h.protectedResource)
	r.Get("/.well-known/oauth-protected-resource/mcp", h.protectedResource)
	r.Get("/.well-known/oauth-authorization-server", h.serverMetadata)
	r.Post("/oauth/register", h.register)
	r.Get("/oauth/authorize", h.authorizeGet)
	r.Post("/oauth/authorize", h.authorizePost)
	r.Post("/oauth/token", h.token)
	r.Post("/oauth/revoke", h.revoke)
	r.Post("/mcp", h.mcp)
	r.Get("/mcp", h.notAllowed)
	r.Delete("/mcp", h.notAllowed)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

// ---------- metadata ----------

func (h *Handler) resource() string { return h.baseURL + "/mcp" }

func (h *Handler) protectedResource(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 h.resource(),
		"authorization_servers":    []string{h.baseURL},
		"scopes_supported":         domain.AllScopes,
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Treatment Plus",
	})
}

func (h *Handler) serverMetadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                h.baseURL,
		"authorization_endpoint":                h.baseURL + "/oauth/authorize",
		"token_endpoint":                        h.baseURL + "/oauth/token",
		"registration_endpoint":                 h.baseURL + "/oauth/register",
		"revocation_endpoint":                   h.baseURL + "/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      domain.AllScopes,
		"resource_indicators_supported":         true,
	})
}

// ---------- dynamic client registration ----------

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "invalid JSON")
		return
	}
	c, err := h.oauth.RegisterClient(r.Context(), req.ClientName, req.RedirectURIs, clientIP(r))
	if err != nil {
		var ce *errx.Error
		code := "invalid_client_metadata"
		status := http.StatusBadRequest
		if errors.As(err, &ce) && ce.Code == "invalid_redirect_uri" {
			code = "invalid_redirect_uri"
		}
		if errors.Is(err, errx.ErrUnavailable) {
			status, code = http.StatusTooManyRequests, "temporarily_unavailable"
		} else if !errors.Is(err, errx.ErrInvalid) {
			h.log.Error("mcp register", "err", err)
			status, code = http.StatusInternalServerError, "server_error"
		}
		oauthError(w, status, code, "registration rejected")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"client_id_issued_at":        c.CreatedAt.Unix(),
	})
}

// ---------- authorize (login + consent) ----------

type pageData struct {
	Params     map[string]string
	CSRF       string
	ClientName string
	Error      string
	Email      string
	Scopes     []string
	BaseURL    string
}

var page = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="tr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Treatment Plus — Claude bağlantısı</title>
<style>
body{font-family:system-ui,-apple-system,Segoe UI,sans-serif;background:#f4f6fb;margin:0;color:#0b1b3a}
main{max-width:460px;margin:24px auto;background:#fff;border-radius:16px;padding:28px;box-shadow:0 6px 30px rgba(11,27,58,.1)}
h1{font-size:20px;margin:0 0 6px}p,li{font-size:14px;line-height:1.5}ul{padding-left:18px;margin:6px 0 14px}
.ok li::marker{color:#0a8f4d}.no li::marker{color:#c0392b}
label{display:block;font-size:13px;font-weight:600;margin:12px 0 4px}
input[type=email],input[type=password]{width:100%;box-sizing:border-box;padding:12px;border:1px solid #c9d2e3;border-radius:10px;font-size:16px}
.row{display:flex;gap:10px;margin-top:18px}button{flex:1;padding:13px;border-radius:10px;border:0;font-size:15px;font-weight:700;cursor:pointer}
.go{background:#0b1b3a;color:#fff}.cancel{background:#e8ecf5;color:#0b1b3a}
.err{background:#fdecea;color:#8a1c12;padding:10px;border-radius:8px;font-size:13px;margin-bottom:10px}
.small{font-size:12px;color:#51607f}
</style></head><body><main>
<h1>Claude, Treatment Plus hesabınıza bağlanmak istiyor</h1>
<p><b>{{.ClientName}}</b> uygulaması klinik hesabınız adına işlem yapabilsin mi?</p>
{{if .Error}}<div class="err">{{.Error}}</div>{{end}}
<p><b>Yapabilir:</b></p>
<ul class="ok"><li>Tedavi listenizi ve planlarınızı okuyabilir</li><li>Hasta bilgisiyle <b>taslak</b> tedavi planı oluşturabilir (kredi harcamaz)</li><li>Siz onaylarsanız planı kesinleştirebilir (<b>1 plan kredisi</b> kullanır)</li></ul>
<p><b>Yapamaz:</b></p>
<ul class="no"><li>Kredi ekleyemez, satın alamaz veya paketinizi değiştiremez</li><li>Ödeme, fatura veya abonelik işlemi yapamaz</li><li>Şifrenizi veya diğer kliniklerin verisini göremez</li></ul>
<p class="small">Günlük işlem sınırları vardır. Bağlantıyı Treatment Plus ayarlarından istediğiniz an kesebilirsiniz.
Claude'a ilettiğiniz hasta bilgileri Claude hesabınızda da işlenir; hastanızın KVKK aydınlatma ve açık rıza yükümlülüğü size aittir.
Yalnızca klinik sahibi hesabıyla bağlanılabilir.</p>
<form method="post" action="/oauth/authorize" autocomplete="on">
{{range $k,$v := .Params}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="email">E-posta</label><input id="email" name="email" type="email" value="{{.Email}}" autocomplete="username" required maxlength="320">
<label for="password">Şifre</label><input id="password" name="password" type="password" autocomplete="current-password" required maxlength="256">
<div class="row"><button class="cancel" name="decision" value="deny" type="submit" formnovalidate>İptal</button><button class="go" name="decision" value="approve" type="submit">Yetkilendir</button></div>
</form></main></body></html>`))

var errPage = template.Must(template.New("err").Parse(`<!doctype html><html lang="tr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Hata</title></head>
<body style="font-family:system-ui;max-width:460px;margin:40px auto;padding:0 16px"><h1>Bağlantı kurulamadı</h1><p>{{.}}</p></body></html>`))

func pageHeaders(w http.ResponseWriter) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (h *Handler) showError(w http.ResponseWriter, status int, msg string) {
	pageHeaders(w)
	w.WriteHeader(status)
	_ = errPage.Execute(w, msg)
}

var paramNames = []string{"client_id", "redirect_uri", "response_type", "code_challenge", "code_challenge_method", "state", "resource", "scope"}

func (h *Handler) validate(r *http.Request, get func(string) string) (app.AuthRequest, error) {
	return h.oauth.ValidateAuthRequest(r.Context(), get("client_id"), get("redirect_uri"), get("response_type"),
		get("code_challenge"), get("code_challenge_method"), get("resource"), get("scope"))
}

func newCSRF() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (h *Handler) render(w http.ResponseWriter, status int, req app.AuthRequest, params map[string]string, email, msg string) {
	tok := newCSRF()
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: tok, Path: "/oauth/authorize", HttpOnly: true,
		Secure: h.secure, SameSite: http.SameSiteStrictMode, MaxAge: 900})
	pageHeaders(w)
	w.WriteHeader(status)
	_ = page.Execute(w, pageData{Params: params, CSRF: tok, ClientName: req.Client.Name, Error: msg, Email: email, Scopes: req.Scopes, BaseURL: h.baseURL})
}

func (h *Handler) authorizeGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req, err := h.validate(r, q.Get)
	if err != nil {
		h.showError(w, http.StatusBadRequest, "Geçersiz bağlantı isteği. Lütfen Claude'dan tekrar bağlanmayı deneyin.")
		return
	}
	params := map[string]string{}
	for _, k := range paramNames {
		params[k] = q.Get(k)
	}
	h.render(w, http.StatusOK, req, params, "", "")
}

func redirectBack(w http.ResponseWriter, r *http.Request, redirectURI string, kv map[string]string) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, "bad redirect", http.StatusBadRequest)
		return
	}
	q := u.Query()
	for k, v := range kv {
		if v != "" {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	noStore(w)
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (h *Handler) authorizePost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := r.ParseForm(); err != nil {
		h.showError(w, http.StatusBadRequest, "Geçersiz istek.")
		return
	}
	get := r.PostForm.Get
	req, err := h.validate(r, get)
	if err != nil {
		h.showError(w, http.StatusBadRequest, "Geçersiz bağlantı isteği. Lütfen Claude'dan tekrar bağlanmayı deneyin.")
		return
	}
	ck, cerr := r.Cookie(csrfCookie)
	if cerr != nil || ck.Value == "" || subtle.ConstantTimeCompare([]byte(ck.Value), []byte(get("csrf"))) != 1 {
		h.showError(w, http.StatusForbidden, "Oturum süresi doldu. Lütfen sayfayı yenileyip tekrar deneyin.")
		return
	}
	state := get("state")
	if get("decision") != "approve" {
		redirectBack(w, r, req.RedirectURI, map[string]string{"error": "access_denied", "state": state})
		return
	}
	params := map[string]string{}
	for _, k := range paramNames {
		params[k] = get(k)
	}
	code, _, err := h.oauth.Authorize(r.Context(), req, get("email"), get("password"), clientIP(r))
	if err != nil {
		switch {
		case errors.Is(err, errx.ErrUnavailable):
			h.render(w, http.StatusTooManyRequests, req, params, get("email"), "Çok fazla deneme. Lütfen biraz sonra tekrar deneyin.")
		case errors.Is(err, errx.ErrUnauthenticated):
			h.render(w, http.StatusUnauthorized, req, params, get("email"), "E-posta veya şifre hatalı.")
		case errors.Is(err, errx.ErrForbidden):
			h.render(w, http.StatusForbidden, req, params, get("email"), "Yalnızca klinik sahibi hesabı bağlanabilir.")
		default:
			h.log.Error("mcp authorize", "err", err)
			h.render(w, http.StatusInternalServerError, req, params, get("email"), "Beklenmeyen bir hata oluştu.")
		}
		return
	}
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: "", Path: "/oauth/authorize", MaxAge: -1, HttpOnly: true, Secure: h.secure})
	redirectBack(w, r, req.RedirectURI, map[string]string{"code": code, "state": state})
}

// ---------- token / revoke ----------

func tokenJSON(w http.ResponseWriter, t app.TokenResponse) {
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": t.AccessToken, "token_type": "Bearer", "expires_in": t.ExpiresIn,
		"refresh_token": t.RefreshToken, "scope": t.Scope,
	})
}

func (h *Handler) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	get := r.PostForm.Get
	var (
		res app.TokenResponse
		err error
	)
	switch get("grant_type") {
	case "authorization_code":
		res, err = h.oauth.ExchangeCode(r.Context(), get("client_id"), get("code"), get("redirect_uri"), get("code_verifier"), get("resource"), clientIP(r))
	case "refresh_token":
		res, err = h.oauth.Refresh(r.Context(), get("client_id"), get("refresh_token"), clientIP(r))
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "unsupported grant_type")
		return
	}
	if err != nil {
		switch {
		case errors.Is(err, errx.ErrUnavailable):
			oauthError(w, http.StatusTooManyRequests, "temporarily_unavailable", "too many requests")
		case errors.Is(err, errx.ErrInvalid):
			code := "invalid_grant"
			var ce *errx.Error
			if errors.As(err, &ce) && ce.Code != "" {
				code = ce.Code
			}
			oauthError(w, http.StatusBadRequest, code, "invalid request")
		default:
			h.log.Error("mcp token", "err", err)
			oauthError(w, http.StatusInternalServerError, "server_error", "server error")
		}
		return
	}
	tokenJSON(w, res)
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := r.ParseForm(); err == nil {
		if tok := r.PostForm.Get("token"); tok != "" {
			_ = h.oauth.Revoke(r.Context(), tok)
		}
	}
	noStore(w)
	w.WriteHeader(http.StatusOK)
}

// ---------- owner controls (normal JWT) ----------

func (h *Handler) listConnections(w http.ResponseWriter, r *http.Request) {
	uid, err := id.Parse(ctxkey.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, errx.ErrUnauthenticated)
		return
	}
	toks, err := h.oauth.ListConnections(r.Context(), uid)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	type conn struct {
		ID        string    `json:"id"`
		ClientID  string    `json:"client_id"`
		Scopes    []string  `json:"scopes"`
		CreatedAt time.Time `json:"created_at"`
	}
	out := make([]conn, 0, len(toks))
	for _, t := range toks {
		out = append(out, conn{ID: t.FamilyID.String(), ClientID: t.ClientID, Scopes: t.Scopes, CreatedAt: t.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"connections": out})
}

func (h *Handler) revokeConnections(w http.ResponseWriter, r *http.Request) {
	uid, err := id.Parse(ctxkey.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, errx.ErrUnauthenticated)
		return
	}
	n, err := h.oauth.RevokeAll(r.Context(), uid)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"revoked": n})
}

// ---------- MCP (Streamable HTTP, JSON-RPC 2.0) ----------

func (h *Handler) notAllowed(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", "POST")
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func (h *Handler) unauthorized(w http.ResponseWriter, scopeErr bool) {
	v := `Bearer resource_metadata="` + h.baseURL + `/.well-known/oauth-protected-resource"`
	if scopeErr {
		v += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", v)
	noStore(w)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func rpcResult(w http.ResponseWriter, id json.RawMessage, result any) {
	writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": result})
}

func rpcError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "error": map[string]any{"code": code, "message": msg}})
}

func (h *Handler) mcp(w http.ResponseWriter, r *http.Request) {
	// DNS-rebinding defence: browsers send Origin; only our own and Claude's origins are accepted.
	if o := r.Header.Get("Origin"); o != "" && !h.origins[strings.TrimRight(o, "/")] {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	raw := authn.Bearer(r.Header.Get("Authorization"))
	v, err := h.oauth.VerifyAccess(r.Context(), raw)
	if err != nil {
		h.unauthorized(w, raw != "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}
	if len(body) > 0 && body[0] == '[' {
		rpcError(w, nil, -32600, "batch requests are not supported")
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
		rpcError(w, nil, -32700, "invalid request")
		return
	}
	isNotification := len(req.ID) == 0
	if isNotification {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ver := supportedVersions[0]
		for _, s := range supportedVersions {
			if s == p.ProtocolVersion {
				ver = s
			}
		}
		rpcResult(w, req.ID, map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "treatment-plus", "title": "Treatment Plus", "version": "1.0.0"},
			"instructions": "Treatment Plus builds treatment plans for dental clinics. Use list_treatments first, create a draft with create_treatment_plan_draft, " +
				"show it to the clinic owner, and only call finalize_treatment_plan after the owner explicitly agrees (it uses one plan credit). " +
				"You cannot change credits, packages or billing.",
		})
	case "ping":
		rpcResult(w, req.ID, map[string]any{})
	case "tools/list":
		defs := h.tools.Definitions()
		rpcResult(w, req.ID, map[string]any{"tools": defs})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			rpcError(w, req.ID, -32602, "invalid params")
			return
		}
		ctx := ctxkey.WithClinicID(r.Context(), v.Principal.ClinicID.String())
		ctx = ctxkey.WithUserID(ctx, v.Principal.UserID.String())
		ctx = ctxkey.WithRole(ctx, "clinic")
		out, err := h.tools.Call(ctx, v, p.Name, p.Arguments)
		if err != nil {
			var te *app.ToolError
			msg := "internal error"
			if errors.As(err, &te) {
				msg = te.Code + ": " + te.Message
			} else {
				h.log.ErrorContext(r.Context(), "mcp tool failed", "tool", p.Name, "err", err)
			}
			rpcResult(w, req.ID, map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": msg}}})
			return
		}
		b, _ := json.Marshal(out)
		rpcResult(w, req.ID, map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}})
	default:
		rpcError(w, req.ID, -32601, "method not found")
	}
}

var _ = context.Background
