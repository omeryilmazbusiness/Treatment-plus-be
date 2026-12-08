package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/httpx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/app"
)

type Handler struct {
	svc  *app.Service
	auth *authn.JWT
}

func NewHandler(svc *app.Service, auth *authn.JWT) *Handler {
	return &Handler{svc: svc, auth: auth}
}

func (h *Handler) Register(r chi.Router) {
	// Public routes
	r.Get("/public/subscriptions/plans", h.listPlans)
	r.Get("/public/subscriptions/addons", h.listAddons)
	r.Get("/public/subscriptions/free-trial", h.getFreeTrial)
	r.Get("/public/subscriptions/whatsapp", h.getSalesWhatsApp)

	// Authenticated clinic subscription management
	r.Group(func(r chi.Router) {
		if h.auth != nil {
			r.Use(h.auth.Require)
		}
		r.Get("/subscriptions/plans", h.listPlans)
		r.Get("/subscriptions/addons", h.listAddons)
		r.Get("/subscriptions/whatsapp", h.getSalesWhatsApp)
		r.Get("/subscriptions/current", h.forbidAdmin(h.getCurrentSubscription))
		r.Post("/subscriptions/subscribe", h.forbidAdmin(h.forbidStaff(h.selfServiceDisabled)))
		r.Post("/subscriptions/change-tier", h.forbidAdmin(h.forbidStaff(h.selfServiceDisabled)))
		r.Post("/subscriptions/addons", h.forbidAdmin(h.forbidStaff(h.selfServiceDisabled)))
		r.Post("/subscriptions/cancel", h.forbidAdmin(h.forbidStaff(h.cancelSubscription)))
	})
}

func (h *Handler) forbidAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctxkey.Role(r.Context()) == "admin" {
			httpx.WriteError(w, errx.New("admin_has_no_subscription", "admin accounts have no subscription", errx.ErrForbidden))
			return
		}
		next(w, r)
	}
}

func (h *Handler) forbidStaff(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctxkey.Role(r.Context()) == "staff" {
			httpx.WriteError(w, errx.New("owner_required", "only the clinic owner can manage subscriptions", errx.ErrForbidden))
			return
		}
		next(w, r)
	}
}

func (h *Handler) listPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.svc.ListPlans(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (h *Handler) listAddons(w http.ResponseWriter, r *http.Request) {
	addons, err := h.svc.ListAddonPacks(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"addons": addons})
}

func (h *Handler) getFreeTrial(w http.ResponseWriter, r *http.Request) {
	credits, err := h.svc.FreeTrialCredits(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"plan_id": "free_trial",
		"credits": credits,
	})
}

func (h *Handler) getSalesWhatsApp(w http.ResponseWriter, r *http.Request) {
	number, err := h.svc.SalesWhatsAppNumber(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"whatsapp_number": number,
	})
}

func (h *Handler) selfServiceDisabled(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteError(w, errx.New(
		"self_service_disabled",
		"Paket seçimi ve değişiklikleri yalnızca WhatsApp üzerinden ekibimiz tarafından gerçekleştirilmektedir.",
		errx.ErrForbidden,
	))
}

func (h *Handler) getCurrentSubscription(w http.ResponseWriter, r *http.Request) {
	clinicID, err := h.getClinicID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	dto, err := h.svc.GetCurrentSubscription(r.Context(), clinicID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
}

type subscribeRequest struct {
	PlanID string `json:"plan_id"`
}

func (h *Handler) subscribe(w http.ResponseWriter, r *http.Request) {
	clinicID, err := h.getClinicID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req subscribeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	dto, err := h.svc.Subscribe(r.Context(), clinicID, req.PlanID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
}

func (h *Handler) changeTier(w http.ResponseWriter, r *http.Request) {
	clinicID, err := h.getClinicID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req subscribeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	dto, err := h.svc.ChangeTier(r.Context(), clinicID, req.PlanID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
}

type purchaseAddonRequest struct {
	PackID string `json:"pack_id"`
}

func (h *Handler) purchaseAddon(w http.ResponseWriter, r *http.Request) {
	clinicID, err := h.getClinicID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req purchaseAddonRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	dto, err := h.svc.PurchaseCreditAddon(r.Context(), clinicID, req.PackID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
}

func (h *Handler) cancelSubscription(w http.ResponseWriter, r *http.Request) {
	clinicID, err := h.getClinicID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	dto, err := h.svc.CancelSubscription(r.Context(), clinicID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
}

func (h *Handler) getClinicID(r *http.Request) (id.ID, error) {
	raw := ctxkey.ClinicID(r.Context())
	if raw == "" {
		return id.ID{}, errx.ErrUnauthenticated
	}
	parsed, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, errx.ErrUnauthenticated
	}
	return parsed, nil
}

