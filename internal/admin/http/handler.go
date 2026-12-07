package http

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/treatment-plus/treatment-plus-be/internal/admin/app"
	"github.com/treatment-plus/treatment-plus-be/internal/admin/domain"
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

// Register mounts the back-office API under /admin (admin role required)
// and user-facing complaint submission under /complaints (authenticated user required).
func (h *Handler) Register(r chi.Router) {
	r.Route("/complaints", func(r chi.Router) {
		if h.auth != nil {
			r.Use(h.auth.Require)
		}
		r.Post("/", h.createComplaint)
		r.Get("/", h.listMyComplaints)
	})

	r.Route("/admin", func(r chi.Router) {
		if h.auth != nil {
			r.Use(h.auth.RequireAdmin)
		}
		r.Get("/overview", h.overview)

		r.Get("/users", h.listUsers)
		r.Get("/users/{userID}", h.getUser)
		r.Patch("/users/{userID}/status", h.setStatus)
		r.Post("/users/{userID}/reset-password", h.resetPassword)
		r.Put("/users/{userID}/subscription", h.updateSubscription)

		r.Get("/complaints", h.listComplaints)
		r.Patch("/complaints/{complaintID}", h.updateComplaint)

		r.Get("/plans", h.listPlans)
		r.Post("/plans", h.createPlan)
		r.Patch("/plans/{planID}", h.updatePlan)

		r.Get("/addons", h.listAddons)
		r.Post("/addons", h.createAddon)
		r.Patch("/addons/{packID}", h.updateAddon)

		r.Get("/settings/free-trial", h.getFreeTrial)
		r.Put("/settings/free-trial", h.setFreeTrial)
		r.Get("/settings/whatsapp", h.getWhatsApp)
		r.Put("/settings/whatsapp", h.setWhatsApp)

		r.Post("/admins", h.createAdmin)
		r.Get("/audit-log", h.listAudit)
	})
}

// ---------------------------------------------------------------- helpers

func pathID(r *http.Request, name string) (id.ID, error) {
	parsed, err := id.Parse(chi.URLParam(r, name))
	if err != nil {
		return id.ID{}, errx.New("invalid_id", name+" is invalid", errx.ErrInvalid)
	}
	return parsed, nil
}

func queryInt(r *http.Request, key string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(key))
	return n
}

func pageParams(r *http.Request) (int, int) {
	return queryInt(r, "limit"), queryInt(r, "offset")
}

func ok(w http.ResponseWriter, v any) { httpx.WriteJSON(w, http.StatusOK, v) }

// ---------------------------------------------------------------- overview & users

func (h *Handler) overview(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Overview(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := pageParams(r)
	desc := true
	sort := q.Get("sort")
	if v := strings.ToLower(strings.TrimSpace(q.Get("order"))); v == "asc" {
		desc = false
		if strings.TrimSpace(sort) == "" {
			sort = "created_at"
		}
	}
	out, err := h.svc.ListUsers(r.Context(), domain.UserFilter{
		Query:     q.Get("q"),
		Role:      q.Get("role"),
		PlanID:    q.Get("plan_id"),
		SubStatus: q.Get("subscription_status"),
		Account:   q.Get("account"),
		Sort:      sort,
		Desc:      desc,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request) {
	uid, err := pathID(r, "userID")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.GetUser(r.Context(), uid)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

type statusRequest struct {
	Disabled bool `json:"disabled"`
}

func (h *Handler) setStatus(w http.ResponseWriter, r *http.Request) {
	uid, err := pathID(r, "userID")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req statusRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.SetUserDisabled(r.Context(), uid, req.Disabled); err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, map[string]any{"user_id": uid.String(), "disabled": req.Disabled})
}

type resetPasswordRequest struct {
	NewPassword string `json:"new_password"`
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	uid, err := pathID(r, "userID")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req resetPasswordRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.ResetPassword(r.Context(), uid, req.NewPassword); err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, map[string]any{"user_id": uid.String(), "password_reset": true})
}

type updateSubscriptionRequest struct {
	PlanID                       *string    `json:"plan_id"`
	Status                       *string    `json:"status"`
	PeriodEnd                    *time.Time `json:"period_end"`
	CancelAtPeriodEnd            *bool      `json:"cancel_at_period_end"`
	BonusPlanQuota               *int       `json:"bonus_plan_quota"`
	AddCredits                   *int       `json:"add_credits"`
	PlansCreatedCount            *int       `json:"plans_created_count"`
	WebPresentationsCreatedCount *int       `json:"web_presentations_created_count"`
	ResetUsage                   bool       `json:"reset_usage"`
}

func (h *Handler) updateSubscription(w http.ResponseWriter, r *http.Request) {
	uid, err := pathID(r, "userID")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req updateSubscriptionRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.UpdateSubscription(r.Context(), uid, app.UpdateSubscriptionInput{
		PlanID: req.PlanID, Status: req.Status, PeriodEnd: req.PeriodEnd, CancelAtPeriodEnd: req.CancelAtPeriodEnd,
		BonusPlanQuota: req.BonusPlanQuota, AddCredits: req.AddCredits, PlansCreatedCount: req.PlansCreatedCount,
		WebPresentationsCreatedCount: req.WebPresentationsCreatedCount, ResetUsage: req.ResetUsage,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

// ---------------------------------------------------------------- plans

func (h *Handler) listPlans(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListPlans(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, map[string]any{"plans": out})
}

type createPlanRequest struct {
	ID                   string   `json:"id"`
	Tier                 string   `json:"tier"`
	Name                 string   `json:"name"`
	Description          string   `json:"description"`
	BillingInterval      string   `json:"billing_interval"`
	PriceCents           int64    `json:"price_cents"`
	Currency             string   `json:"currency"`
	PlanQuota            int      `json:"plan_quota"`
	WebPresentationQuota int      `json:"web_presentation_quota"`
	Has3DViz             bool     `json:"has_3d_viz"`
	HasPatientPortal     bool     `json:"has_patient_portal"`
	HasTelemetry         bool     `json:"has_telemetry"`
	HasDigitalSignature  bool     `json:"has_digital_signature"`
	HasOnboardingSession bool     `json:"has_onboarding_session"`
	Features             []string `json:"features"`
	IsActive             bool     `json:"is_active"`
}

func (h *Handler) createPlan(w http.ResponseWriter, r *http.Request) {
	var req createPlanRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CreatePlan(r.Context(), app.PlanInput(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

type updatePlanRequest struct {
	Tier                 *string   `json:"tier"`
	Name                 *string   `json:"name"`
	Description          *string   `json:"description"`
	BillingInterval      *string   `json:"billing_interval"`
	PriceCents           *int64    `json:"price_cents"`
	Currency             *string   `json:"currency"`
	PlanQuota            *int      `json:"plan_quota"`
	WebPresentationQuota *int      `json:"web_presentation_quota"`
	Has3DViz             *bool     `json:"has_3d_viz"`
	HasPatientPortal     *bool     `json:"has_patient_portal"`
	HasTelemetry         *bool     `json:"has_telemetry"`
	HasDigitalSignature  *bool     `json:"has_digital_signature"`
	HasOnboardingSession *bool     `json:"has_onboarding_session"`
	Features             *[]string `json:"features"`
	IsActive             *bool     `json:"is_active"`
}

func (h *Handler) updatePlan(w http.ResponseWriter, r *http.Request) {
	var req updatePlanRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.UpdatePlan(r.Context(), chi.URLParam(r, "planID"), app.PlanPatch(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

// ---------------------------------------------------------------- credit addon packs

func (h *Handler) listAddons(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListAddonPacks(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, map[string]any{"addons": out})
}

type createAddonRequest struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Credits     int    `json:"credits"`
	PriceCents  int64  `json:"price_cents"`
	Currency    string `json:"currency"`
	Popular     bool   `json:"popular"`
	SortOrder   int    `json:"sort_order"`
	IsActive    bool   `json:"is_active"`
}

func (h *Handler) createAddon(w http.ResponseWriter, r *http.Request) {
	var req createAddonRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CreateAddonPack(r.Context(), app.AddonInput(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

type updateAddonRequest struct {
	Label       *string `json:"label"`
	Description *string `json:"description"`
	Credits     *int    `json:"credits"`
	PriceCents  *int64  `json:"price_cents"`
	Currency    *string `json:"currency"`
	Popular     *bool   `json:"popular"`
	SortOrder   *int    `json:"sort_order"`
	IsActive    *bool   `json:"is_active"`
}

func (h *Handler) updateAddon(w http.ResponseWriter, r *http.Request) {
	var req updateAddonRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.UpdateAddonPack(r.Context(), chi.URLParam(r, "packID"), app.AddonPatch(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

// ---------------------------------------------------------------- free trial

func (h *Handler) getFreeTrial(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.GetFreeTrial(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

type freeTrialRequest struct {
	Credits int `json:"credits"`
}

func (h *Handler) setFreeTrial(w http.ResponseWriter, r *http.Request) {
	var req freeTrialRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.SetFreeTrialCredits(r.Context(), req.Credits)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

// ---------------------------------------------------------------- sales WhatsApp

func (h *Handler) getWhatsApp(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.GetSalesWhatsApp(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

type whatsAppRequest struct {
	WhatsAppNumber string `json:"whatsapp_number"`
}

func (h *Handler) setWhatsApp(w http.ResponseWriter, r *http.Request) {
	var req whatsAppRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.SetSalesWhatsApp(r.Context(), req.WhatsAppNumber)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

// ---------------------------------------------------------------- admins & audit

type createAdminRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handler) createAdmin(w http.ResponseWriter, r *http.Request) {
	var req createAdminRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.CreateAdmin(r.Context(), app.CreateAdminInput(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"user_id": t.UserID.String(), "workspace_id": t.WorkspaceID.String(), "email": t.Email, "role": t.Role,
	})
}

func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageParams(r)
	out, err := h.svc.ListAudit(r.Context(), limit, offset)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

// ---------------------------------------------------------------- complaints

type createComplaintRequest struct {
	Category string `json:"category"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
}

func (h *Handler) createComplaint(w http.ResponseWriter, r *http.Request) {
	var req createComplaintRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CreateComplaint(r.Context(), app.CreateComplaintInput{
		Category: req.Category,
		Subject:  req.Subject,
		Message:  req.Message,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handler) listMyComplaints(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageParams(r)
	out, err := h.svc.ListMyComplaints(r.Context(), limit, offset)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

func (h *Handler) listComplaints(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := pageParams(r)
	out, err := h.svc.ListComplaints(r.Context(), domain.ComplaintFilter{
		Query:    q.Get("q"),
		Status:   q.Get("status"),
		Category: q.Get("category"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}

type updateComplaintRequest struct {
	Status    *string `json:"status"`
	AdminNote *string `json:"admin_note"`
}

func (h *Handler) updateComplaint(w http.ResponseWriter, r *http.Request) {
	cid, err := pathID(r, "complaintID")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req updateComplaintRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.UpdateComplaint(r.Context(), cid, app.UpdateComplaintInput{
		Status:    req.Status,
		AdminNote: req.AdminNote,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ok(w, out)
}
