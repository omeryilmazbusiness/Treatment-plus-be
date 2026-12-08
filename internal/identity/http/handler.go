package http

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/httpx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Handler struct {
	svc  *app.Service
	auth *authn.JWT
}

func NewHandler(svc *app.Service, auth *authn.JWT) *Handler {
	return &Handler{svc: svc, auth: auth}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/auth", func(r chi.Router) {
		r.Get("/terms", h.getTerms)
		r.Post("/register", h.register)
		r.Post("/login", h.login)
		r.Post("/google", h.googleAuth)
		r.Post("/refresh", h.refresh)
		r.Post("/logout", h.logout)
		r.Group(func(r chi.Router) {
			r.Use(h.auth.Require)
			r.Get("/me", h.me)
			r.Post("/terms/accept", h.acceptTerms)
		})
	})
	r.Group(func(r chi.Router) {
		r.Use(h.auth.Require)
		r.Get("/workspaces/{workspaceID}", h.getWorkspace)
		r.Get("/clinics/{clinicID}", h.getClinic)
		r.Route("/clinic/staff", func(r chi.Router) {
			r.Get("/", h.listStaff)
			r.Post("/", h.createStaff)
			r.Patch("/{userID}", h.updateStaff)
			r.Delete("/{userID}", h.deleteStaff)
		})
	})
}

type clinicStatRequest struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type clinicDoctorRequest struct {
	Name     string              `json:"name"`
	Title    string              `json:"title"`
	Subtitle string              `json:"subtitle"`
	Bio      string              `json:"bio"`
	PhotoKey string              `json:"photo_key"`
	Stats    []clinicStatRequest `json:"stats"`
}

type clinicLabRequest struct {
	Title    string              `json:"title"`
	Text     string              `json:"text"`
	ImageKey string              `json:"image_key"`
	Stats    []clinicStatRequest `json:"stats"`
}

type clinicAwardsRequest struct {
	Text      string   `json:"text"`
	BadgeKeys []string `json:"badge_keys"`
}

type clinicHotelRequest struct {
	Name     string `json:"name"`
	Text     string `json:"text"`
	ImageKey string `json:"image_key"`
}

type clinicProfileRequest struct {
	Slogan      string              `json:"slogan"`
	Phone       string              `json:"phone"`
	Email       string              `json:"email"`
	Website     string              `json:"website"`
	Address     string              `json:"address"`
	Hours       string              `json:"hours"`
	Locale      string              `json:"locale"`
	Currency    string              `json:"currency"`
	Palette     string              `json:"palette"`
	LogoKey     string              `json:"logo_key"`
	CoverKey    string              `json:"cover_key"`
	MapURL      string              `json:"map_url"`
	Intro       string              `json:"intro"`
	Legal       string              `json:"legal"`
	AboutText   string              `json:"about_text"`
	AboutKey    string              `json:"about_key"`
	WelcomeBody string              `json:"welcome_body"`
	SignerName  string              `json:"signer_name"`
	SignerTitle string              `json:"signer_title"`
	Highlights  []clinicStatRequest `json:"highlights"`
	Doctor      clinicDoctorRequest `json:"doctor"`
	Lab         clinicLabRequest    `json:"lab"`
	Awards      clinicAwardsRequest `json:"awards"`
	Hotel       clinicHotelRequest  `json:"hotel"`
}

func toClinicStats(in []clinicStatRequest) []app.ClinicStat {
	var out []app.ClinicStat
	for _, s := range in {
		out = append(out, app.ClinicStat{Value: s.Value, Label: s.Label})
	}
	return out
}

func (c clinicProfileRequest) toProfile() app.ClinicProfile {
	return app.ClinicProfile{
		Slogan:      c.Slogan,
		Phone:       c.Phone,
		Email:       c.Email,
		Website:     c.Website,
		Address:     c.Address,
		Hours:       c.Hours,
		Locale:      c.Locale,
		Currency:    c.Currency,
		Palette:     c.Palette,
		LogoKey:     c.LogoKey,
		CoverKey:    c.CoverKey,
		MapURL:      c.MapURL,
		Intro:       c.Intro,
		Legal:       c.Legal,
		AboutText:   c.AboutText,
		AboutKey:    c.AboutKey,
		WelcomeBody: c.WelcomeBody,
		SignerName:  c.SignerName,
		SignerTitle: c.SignerTitle,
		Highlights:  toClinicStats(c.Highlights),
		Doctor: app.ClinicDoctor{
			Name: c.Doctor.Name, Title: c.Doctor.Title, Subtitle: c.Doctor.Subtitle,
			Bio: c.Doctor.Bio, PhotoKey: c.Doctor.PhotoKey, Stats: toClinicStats(c.Doctor.Stats),
		},
		Lab: app.ClinicLab{
			Title: c.Lab.Title, Text: c.Lab.Text, ImageKey: c.Lab.ImageKey, Stats: toClinicStats(c.Lab.Stats),
		},
		Awards: app.ClinicAwards{Text: c.Awards.Text, BadgeKeys: c.Awards.BadgeKeys},
		Hotel:  app.ClinicHotel{Name: c.Hotel.Name, Text: c.Hotel.Text, ImageKey: c.Hotel.ImageKey},
	}
}

type registerRequest struct {
	Name          string               `json:"name"`
	Email         string               `json:"email"`
	Password      string               `json:"password"`
	Role          string               `json:"role"`
	Clinic        clinicProfileRequest `json:"clinic"`
	TermsAccepted bool                 `json:"terms_accepted"`
	TermsVersion  string               `json:"terms_version"`
	TermsLocale   string               `json:"terms_locale"`
}

type acceptTermsRequest struct {
	Accepted bool   `json:"accepted"`
	Version  string `json:"version"`
	Locale   string `json:"locale"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type googleAuthRequest struct {
	Credential    string `json:"credential"`
	IDToken       string `json:"id_token"`
	Token         string `json:"token"`
	ClinicName    string `json:"clinic_name"`
	Locale        string `json:"locale"`
	TermsAccepted bool   `json:"terms_accepted"`
	TermsVersion  string `json:"terms_version"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type userBody struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Role      string `json:"role"`
}

type workspaceBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type termsStatusBody struct {
	AcceptedVersion   string     `json:"accepted_version,omitempty"`
	AcceptedAt        *time.Time `json:"accepted_at,omitempty"`
	CurrentVersion    string     `json:"current_version"`
	NeedsReacceptance bool       `json:"needs_reacceptance"`
}

type termsSectionBody struct {
	ID      string `json:"id"`
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

type termsDocumentBody struct {
	Version       string             `json:"version"`
	EffectiveDate string             `json:"effective_date"`
	Locale        string             `json:"locale"`
	SHA256        string             `json:"sha256"`
	Title         string             `json:"title"`
	Summary       string             `json:"summary"`
	Sections      []termsSectionBody `json:"sections"`
}

type tokensBody struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

type authResponse struct {
	User      userBody        `json:"user"`
	Workspace workspaceBody   `json:"workspace"`
	Terms     termsStatusBody `json:"terms"`
	Tokens    tokensBody      `json:"tokens"`
}

type meResponse struct {
	User      userBody        `json:"user"`
	Workspace workspaceBody   `json:"workspace"`
	Terms     termsStatusBody `json:"terms"`
}

func (h *Handler) getTerms(w http.ResponseWriter, r *http.Request) {
	doc := h.svc.CurrentTerms(r.URL.Query().Get("locale"))
	sections := make([]termsSectionBody, 0, len(doc.Sections))
	for _, s := range doc.Sections {
		sections = append(sections, termsSectionBody{
			ID:      s.ID,
			Heading: s.Heading,
			Body:    s.Body,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, termsDocumentBody{
		Version:       doc.Version,
		EffectiveDate: doc.EffectiveDate,
		Locale:        doc.Locale,
		SHA256:        doc.SHA256,
		Title:         doc.Title,
		Summary:       doc.Summary,
		Sections:      sections,
	})
}

func (h *Handler) acceptTerms(w http.ResponseWriter, r *http.Request) {
	var req acceptTermsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	status, err := h.svc.AcceptTerms(r.Context(), app.AcceptTermsInput{
		Accepted:   req.Accepted,
		Version:    req.Version,
		Locale:     req.Locale,
		AcceptedIP: clientIP(r),
		UserAgent:  r.UserAgent(),
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, termsStatusJSON(status))
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	locale := req.TermsLocale
	if locale == "" {
		locale = req.Clinic.Locale
	}
	out, err := h.svc.Register(r.Context(), app.RegisterInput{
		Name:          req.Name,
		Email:         req.Email,
		Password:      req.Password,
		Role:          req.Role,
		Clinic:        req.Clinic.toProfile(),
		TermsAccepted: req.TermsAccepted,
		TermsVersion:  req.TermsVersion,
		TermsLocale:   locale,
		AcceptedIP:    clientIP(r),
		UserAgent:     r.UserAgent(),
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toAuth(out))
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Login(r.Context(), app.LoginInput{Email: req.Email, Password: req.Password})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAuth(out))
}

func (h *Handler) googleAuth(w http.ResponseWriter, r *http.Request) {
	var req googleAuthRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	credential := strings.TrimSpace(req.Credential)
	if credential == "" {
		credential = strings.TrimSpace(req.IDToken)
	}
	if credential == "" {
		credential = strings.TrimSpace(req.Token)
	}
	out, err := h.svc.GoogleAuth(r.Context(), app.GoogleAuthInput{
		Credential:    credential,
		ClinicName:    req.ClinicName,
		Locale:        req.Locale,
		TermsAccepted: req.TermsAccepted,
		TermsVersion:  req.TermsVersion,
		AcceptedIP:    clientIP(r),
		UserAgent:     r.UserAgent(),
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAuth(out))
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAuth(out))
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Me(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMe(out))
}

func (h *Handler) getClinic(w http.ResponseWriter, r *http.Request) {
	h.writeWorkspace(w, r, chi.URLParam(r, "clinicID"))
}

func (h *Handler) getWorkspace(w http.ResponseWriter, r *http.Request) {
	h.writeWorkspace(w, r, chi.URLParam(r, "workspaceID"))
}

func (h *Handler) writeWorkspace(w http.ResponseWriter, r *http.Request, rawID string) {
	requested, err := id.Parse(rawID)
	if err != nil {
		httpx.WriteError(w, errx.New("invalid_id", "workspace id is invalid", errx.ErrInvalid))
		return
	}
	out, err := h.svc.GetWorkspace(r.Context(), requested)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMe(out))
}

func toAuth(out app.AuthResult) authResponse {
	return authResponse{
		User:      userJSON(out.Account),
		Workspace: workspaceJSON(out.Account),
		Terms:     termsStatusJSON(out.Account.Terms),
		Tokens: tokensBody{
			AccessToken:  out.Tokens.Access,
			RefreshToken: out.Tokens.Refresh,
			TokenType:    "Bearer",
			ExpiresIn:    out.Tokens.ExpiresIn,
		},
	}
}

func toMe(out app.AccountView) meResponse {
	return meResponse{
		User:      userJSON(out),
		Workspace: workspaceJSON(out),
		Terms:     termsStatusJSON(out.Terms),
	}
}

func termsStatusJSON(s domain.TermsStatus) termsStatusBody {
	return termsStatusBody{
		AcceptedVersion:   s.AcceptedVersion,
		AcceptedAt:        s.AcceptedAt,
		CurrentVersion:    s.CurrentVersion,
		NeedsReacceptance: s.NeedsReacceptance,
	}
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if rip := r.Header.Get("X-Real-IP"); rip != "" {
		return strings.TrimSpace(rip)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func userJSON(a app.AccountView) userBody {
	return userBody{
		ID:        a.User.ID.String(),
		Email:     a.User.Email,
		Name:      a.User.Name,
		AvatarURL: a.User.AvatarURL,
		Role:      string(a.User.Role),
	}
}

func workspaceJSON(a app.AccountView) workspaceBody {
	return workspaceBody{ID: a.Workspace.ID.String(), Name: a.Workspace.Name, Kind: string(a.Workspace.Kind)}
}

type staffMemberBody struct {
	ID         string     `json:"id"`
	Email      string     `json:"email"`
	Name       string     `json:"name"`
	Title      string     `json:"title"`
	Role       string     `json:"role"`
	Disabled   bool       `json:"disabled"`
	DisabledAt *time.Time `json:"disabled_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type staffListResponse struct {
	Members []staffMemberBody `json:"members"`
	Count   int               `json:"count"`
	Max     int               `json:"max"`
}

type createStaffRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Title    string `json:"title"`
}

type updateStaffRequest struct {
	Name     *string `json:"name,omitempty"`
	Title    *string `json:"title,omitempty"`
	Password *string `json:"password,omitempty"`
	Disabled *bool   `json:"disabled,omitempty"`
}

func staffMemberJSON(m domain.StaffMember) staffMemberBody {
	return staffMemberBody{
		ID:         m.ID.String(),
		Email:      m.Email,
		Name:       m.Name,
		Title:      m.Title,
		Role:       string(m.Role),
		Disabled:   m.Disabled(),
		DisabledAt: m.DisabledAt,
		CreatedAt:  m.CreatedAt,
	}
}

func (h *Handler) listStaff(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListStaff(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	members := make([]staffMemberBody, 0, len(out.Members))
	for _, m := range out.Members {
		members = append(members, staffMemberJSON(m))
	}
	httpx.WriteJSON(w, http.StatusOK, staffListResponse{
		Members: members,
		Count:   out.Count,
		Max:     out.Max,
	})
}

func (h *Handler) createStaff(w http.ResponseWriter, r *http.Request) {
	var req createStaffRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	member, err := h.svc.CreateStaff(r.Context(), app.CreateStaffInput{
		Name:     req.Name,
		Email:    req.Email,
		Password: req.Password,
		Title:    req.Title,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, staffMemberJSON(member))
}

func (h *Handler) updateStaff(w http.ResponseWriter, r *http.Request) {
	staffID, err := id.Parse(chi.URLParam(r, "userID"))
	if err != nil {
		httpx.WriteError(w, errx.New("invalid_id", "staff user id is invalid", errx.ErrInvalid))
		return
	}
	var req updateStaffRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	member, err := h.svc.UpdateStaff(r.Context(), staffID, app.UpdateStaffInput{
		Name:     req.Name,
		Title:    req.Title,
		Password: req.Password,
		Disabled: req.Disabled,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, staffMemberJSON(member))
}

func (h *Handler) deleteStaff(w http.ResponseWriter, r *http.Request) {
	staffID, err := id.Parse(chi.URLParam(r, "userID"))
	if err != nil {
		httpx.WriteError(w, errx.New("invalid_id", "staff user id is invalid", errx.ErrInvalid))
		return
	}
	if err := h.svc.DeleteStaff(r.Context(), staffID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
