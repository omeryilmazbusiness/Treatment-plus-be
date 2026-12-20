package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	catalogapp "github.com/treatment-plus/treatment-plus-be/internal/catalog/app"
	clinicapp "github.com/treatment-plus/treatment-plus-be/internal/clinic/app"
	identityapp "github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	mcpapp "github.com/treatment-plus/treatment-plus-be/internal/mcp/app"
	mcpdomain "github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	mcphttp "github.com/treatment-plus/treatment-plus-be/internal/mcp/http"
	planapp "github.com/treatment-plus/treatment-plus-be/internal/plan/app"
	plandomain "github.com/treatment-plus/treatment-plus-be/internal/plan/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	shareapp "github.com/treatment-plus/treatment-plus-be/internal/share/app"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	subapp "github.com/treatment-plus/treatment-plus-be/internal/subscription/app"
)

// rootRegistrar mounts the MCP protocol endpoints at the server root.
type rootRegistrar struct{ h *mcphttp.Handler }

func (r rootRegistrar) Register(c chi.Router) { r.h.RegisterRoot(c) }

func mcpPolicy(cfg config.MCP) mcpdomain.RedirectPolicy {
	return mcpdomain.RedirectPolicy{AllowedHosts: cfg.RedirectHosts, AllowLoopback: cfg.AllowLoopback}
}

// defaultPublicURL is used when neither MCP_PUBLIC_URL nor APP_URL is a usable http(s) origin.
const defaultPublicURL = "https://www.treatment-plus.com"

// mcpPublicURL picks the origin Claude connects to and validates it, because OAuth metadata with a
// malformed origin (e.g. a typo in APP_URL) would make the connector unusable.
func mcpPublicURL(cfg config.Config) string {
	for _, cand := range []string{cfg.MCP.PublicURL, cfg.App.URL} {
		cand = trimSlash(strings.TrimSpace(cand))
		u, err := url.Parse(cand)
		if err != nil || u.Host == "" || u.Path != "" {
			continue
		}
		if u.Scheme == "https" || (u.Scheme == "http" && cfg.IsLocal()) {
			return cand
		}
	}
	return defaultPublicURL
}

func mcpConfig(cfg config.Config) mcpapp.Config {
	return mcpapp.Config{
		Resource:         mcpPublicURL(cfg) + "/mcp",
		Redirects:        mcpPolicy(cfg.MCP),
		DailyDraftCap:    cfg.MCP.DailyDraftCap,
		DailyFinalizeCap: cfg.MCP.DailyFinalizeCap,
		DailyShareCap:    cfg.MCP.DailyShareCap,
		ToolCallsPerMin:  cfg.MCP.ToolCallsPerMin,
	}
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// ---- identity adapter: only enabled clinic owners may connect ----

type mcpAccountLookup interface {
	FindByEmail(ctx context.Context, email string) (identitydomain.Account, error)
	FindByUserAndWorkspace(ctx context.Context, userID, workspaceID id.ID) (identitydomain.Account, error)
	IsUserDisabled(ctx context.Context, userID id.ID) (bool, error)
}

type mcpAuthAdapter struct {
	lookup mcpAccountLookup
	hasher identityapp.PasswordHasher
	dummy  string
}

func newMCPAuth(lookup mcpAccountLookup, hasher identityapp.PasswordHasher) *mcpAuthAdapter {
	d, _ := hasher.Hash("timing-equalizer-not-a-real-password")
	return &mcpAuthAdapter{lookup: lookup, hasher: hasher, dummy: d}
}

func isOwner(r identitydomain.Role) bool {
	return r == identitydomain.RoleClinic || r == identitydomain.RolePersonal
}

func (a *mcpAuthAdapter) Authenticate(ctx context.Context, email, password string) (mcpapp.Principal, error) {
	acc, err := a.lookup.FindByEmail(ctx, email)
	if err != nil {
		_ = a.hasher.Verify(a.dummy, password)
		if errors.Is(err, errx.ErrNotFound) {
			return mcpapp.Principal{}, errx.ErrUnauthenticated
		}
		return mcpapp.Principal{}, err
	}
	if acc.User.PasswordHash == "" || a.hasher.Verify(acc.User.PasswordHash, password) != nil {
		return mcpapp.Principal{}, errx.ErrUnauthenticated
	}
	if disabled, err := a.lookup.IsUserDisabled(ctx, acc.User.ID); err != nil || disabled {
		return mcpapp.Principal{}, errx.ErrUnauthenticated
	}
	if !isOwner(acc.Role) {
		return mcpapp.Principal{}, errx.ErrForbidden
	}
	return mcpapp.Principal{UserID: acc.User.ID, ClinicID: acc.Workspace.ID, Email: acc.User.Email, ClinicName: acc.Workspace.Name}, nil
}

func (a *mcpAuthAdapter) Resolve(ctx context.Context, userID, clinicID id.ID) (mcpapp.Principal, error) {
	acc, err := a.lookup.FindByUserAndWorkspace(ctx, userID, clinicID)
	if err != nil {
		return mcpapp.Principal{}, errx.ErrUnauthenticated
	}
	if disabled, err := a.lookup.IsUserDisabled(ctx, userID); err != nil || disabled {
		return mcpapp.Principal{}, errx.ErrUnauthenticated
	}
	if !isOwner(acc.Role) {
		return mcpapp.Principal{}, errx.ErrForbidden
	}
	return mcpapp.Principal{UserID: acc.User.ID, ClinicID: acc.Workspace.ID, Email: acc.User.Email, ClinicName: acc.Workspace.Name}, nil
}

// ---- plan adapter ----

type mcpPlanAdapter struct {
	svc      *planapp.Service
	sub      *subapp.Service
	settings *clinicSettingsAdapter
}

func toPlanView(p plandomain.Plan) mcpapp.PlanView {
	v := mcpapp.PlanView{
		ID: p.ID.String(), Title: p.Title, Status: string(p.Status), Currency: string(p.Currency),
		TotalMinor: p.TotalsGrand, CreatedAt: p.CreatedAt,
	}
	if p.Patient != nil {
		v.PatientName = p.Patient.Name
	}
	for _, it := range p.Items {
		iv := mcpapp.ItemView{Name: it.TreatmentName, Teeth: it.Teeth, Quantity: it.Quantity, UnitPriceMinor: it.UnitPrice, Description: it.Description}
		if it.TreatmentID != nil {
			iv.TreatmentID = it.TreatmentID.String()
		}
		v.Items = append(v.Items, iv)
	}
	for _, vi := range p.Visits {
		v.Visits = append(v.Visits, mcpapp.VisitView{Title: vi.Title, PhaseLabel: vi.PhaseLabel})
	}
	return v
}

func (a *mcpPlanAdapter) CreateDraft(ctx context.Context, clinicID id.ID, in mcpapp.DraftInput) (mcpapp.PlanView, error) {
	// Check the draft allowance first so a refused request leaves no orphan patient behind.
	if err := a.sub.CanCreateDraft(ctx, clinicID, "classic"); err != nil {
		return mcpapp.PlanView{}, err
	}
	var visits []planapp.PutVisitInput
	for i, v := range in.Visits {
		visits = append(visits, planapp.PutVisitInput{OrderNum: i + 1, Title: v.Title, PhaseLabel: v.PhaseLabel, HealingNote: v.Note})
	}
	var items []planapp.PutItemInput
	for i, it := range in.Items {
		pi := planapp.PutItemInput{TreatmentName: it.TreatmentName, Teeth: it.Teeth, Description: it.Description,
			Quantity: it.Quantity, UnitPrice: it.UnitPriceMinor, OrderNum: i + 1}
		if it.TreatmentID != "" {
			t := it.TreatmentID
			pi.TreatmentID = &t
		}
		items = append(items, pi)
	}
	// The web form makes the owner pick palette and language; the connector uses the clinic's saved defaults.
	palette, locale := string(plandomain.PaletteNavy), string(plandomain.LocaleTR)
	if a.settings != nil {
		if st, err := a.settings.GetClinicSettings(ctx, clinicID); err == nil {
			if st.Palette != "" {
				palette = st.Palette
			}
			if st.Locale != "" {
				locale = st.Locale
			}
		}
	}
	p, err := a.svc.CreateClassic(ctx, clinicID, planapp.ClassicPlanInput{
		Palette:   palette,
		Locale:    locale,
		Patient:   planapp.ClassicPatientInput{Name: in.PatientName, Contact: in.PatientContact, Country: in.PatientCountry},
		Title:     in.Title,
		Diagnoses: in.Diagnoses,
		Visits:    visits,
		Items:     items,
	})
	if err != nil {
		return mcpapp.PlanView{}, err
	}
	return toPlanView(p), nil
}

func (a *mcpPlanAdapter) Get(ctx context.Context, clinicID, planID id.ID) (mcpapp.PlanView, error) {
	p, err := a.svc.GetPlan(ctx, clinicID, planID)
	if err != nil {
		return mcpapp.PlanView{}, err
	}
	return toPlanView(p), nil
}

func (a *mcpPlanAdapter) List(ctx context.Context, clinicID id.ID, limit int) ([]mcpapp.PlanView, error) {
	ps, err := a.svc.ListPlans(ctx, clinicID)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(ps) > limit {
		ps = ps[:limit]
	}
	out := make([]mcpapp.PlanView, 0, len(ps))
	for _, p := range ps {
		v := toPlanView(p)
		v.Items, v.Visits = nil, nil
		out = append(out, v)
	}
	return out, nil
}

// Finalize goes through the same SetReady path as the web app, which charges the clinic's own credit
// and refuses when none is left.
func (a *mcpPlanAdapter) Finalize(ctx context.Context, clinicID, planID id.ID) (mcpapp.PlanView, error) {
	p, err := a.svc.SetReady(ctx, clinicID, planID)
	if err != nil {
		return mcpapp.PlanView{}, err
	}
	return toPlanView(p), nil
}

// ---- catalog adapter ----

type mcpCatalogAdapter struct{ svc *catalogapp.Service }

func (a *mcpCatalogAdapter) ListTreatments(ctx context.Context, clinicID id.ID, limit int) ([]mcpapp.TreatmentView, error) {
	ts, err := a.svc.ListTreatments(ctx, clinicID, false)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(ts) > limit {
		ts = ts[:limit]
	}
	out := make([]mcpapp.TreatmentView, 0, len(ts))
	for _, t := range ts {
		price, _, perr := a.svc.GetTreatmentPrice(ctx, clinicID, t.ID)
		if perr != nil {
			price = 0
		}
		out = append(out, mcpapp.TreatmentView{ID: t.ID.String(), Code: t.Code, Name: t.Name, UnitPriceMinor: price})
	}
	return out, nil
}

// ---- status adapter: READ ONLY ----

type mcpStatusAdapter struct{ svc *subapp.Service }

func (a *mcpStatusAdapter) Status(ctx context.Context, clinicID id.ID) (mcpapp.AccountStatus, error) {
	s, err := a.svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		return mcpapp.AccountStatus{}, err
	}
	return mcpapp.AccountStatus{Tier: s.Tier, Status: s.Status, QuotaRemaining: s.QuotaRemaining, PlanQuota: s.PlanQuota, PeriodEnd: s.UsagePeriodEnd}, nil
}

// ---- share adapter ----

type mcpShareAdapter struct{ svc *shareapp.Service }

func (a *mcpShareAdapter) CreateShareLink(ctx context.Context, clinicID, planID id.ID) (mcpapp.ShareResult, error) {
	r, err := a.svc.CreateShareLink(ctx, clinicID, planID, 0)
	if err != nil {
		return mcpapp.ShareResult{}, err
	}
	return mcpapp.ShareResult{PublicURL: r.PublicURL, ExpiresAt: r.Link.ExpiresAt}, nil
}

type mcpDeps struct {
	clk clock.Clock
	jwt *authn.JWT
}

// buildMCP wires the connector. It returns nil when disabled.
func buildMCP(cfg config.Config, log *slog.Logger, store mcpapp.Store, auth mcpapp.Authenticator,
	planSvc *planapp.Service, subSvc *subapp.Service, catalogSvc *catalogapp.Service, shareSvc *shareapp.Service, clinicSvc *clinicapp.Service,
	deps mcpDeps) *mcphttp.Handler {
	if !cfg.MCP.Enabled {
		log.Info("mcp connector disabled (MCP_ENABLED=false)")
		return nil
	}
	oauth := mcpapp.NewOAuth(store, auth, mcpConfig(cfg), deps.clk)
	tools := mcpapp.NewTools(oauth, &mcpPlanAdapter{svc: planSvc, sub: subSvc, settings: &clinicSettingsAdapter{svc: clinicSvc}}, &mcpCatalogAdapter{svc: catalogSvc},
		&mcpStatusAdapter{svc: subSvc}, &mcpShareAdapter{svc: shareSvc}, deps.clk)
	log.Info("mcp connector enabled", "resource", mcpConfig(cfg).Resource)
	return mcphttp.NewHandler(oauth, tools, deps.jwt, mcpPublicURL(cfg), cfg.MCP.ExtraOrigins, log)
}
