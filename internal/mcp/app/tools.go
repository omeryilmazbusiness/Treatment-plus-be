package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// Hard input limits; the connector is for plan drafting, not bulk import.
const (
	maxItems     = 30
	maxVisits    = 12
	maxDiagnoses = 20
	maxTeethPer  = 32
	maxUnitMinor = int64(1_000_000_000) // 10M major units
	maxQty       = 99
	maxListLimit = 50
	maxTextShort = 200
	maxTextLong  = 1000
)

// Tool describes one MCP tool for tools/list.
type Tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
	scope       string
}

// ToolError is a safe, user-facing tool failure (returned with isError=true).
type ToolError struct{ Code, Message string }

func (e *ToolError) Error() string { return e.Code + ": " + e.Message }

func terr(code, msg string) error { return &ToolError{Code: code, Message: msg} }

// Tools executes the allowlisted tool set.
type Tools struct {
	oauth   *OAuth
	plans   PlanPort
	catalog CatalogPort
	status  StatusPort
	share   SharePort
	clk     clock.Clock

	mu    sync.Mutex
	locks map[id.ID]*sync.Mutex
}

func NewTools(o *OAuth, plans PlanPort, catalog CatalogPort, status StatusPort, share SharePort, clk clock.Clock) *Tools {
	if clk == nil {
		clk = clock.System{}
	}
	return &Tools{oauth: o, plans: plans, catalog: catalog, status: status, share: share, clk: clk, locks: map[id.ID]*sync.Mutex{}}
}

func (t *Tools) clinicLock(c id.ID) *sync.Mutex {
	t.mu.Lock()
	defer t.mu.Unlock()
	l, ok := t.locks[c]
	if !ok {
		l = &sync.Mutex{}
		t.locks[c] = l
	}
	return l
}

func obj(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

// Definitions lists the tools. There is intentionally no tool for subscriptions, credits,
// add-ons, tiers or billing of any kind.
func (t *Tools) Definitions() []Tool {
	ro := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	wr := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}
	fin := map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false}
	itemSchema := obj(map[string]any{
		"treatment_id":     str("Treatment id from list_treatments (preferred; the clinic's catalog price is used)."),
		"treatment_name":   str("Treatment name when no treatment_id is available."),
		"teeth":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "FDI tooth numbers, e.g. [\"11\",\"21\"]."},
		"quantity":         map[string]any{"type": "integer", "minimum": 1, "maximum": maxQty},
		"unit_price_minor": map[string]any{"type": "integer", "minimum": 0, "description": "Optional price override in minor currency units (kurus/cents). Omit to use the catalog price."},
		"description":      str("Short note shown on the plan."),
	})
	return []Tool{
		{Name: "get_account_status", Title: "Account status", scope: domain.ScopeRead, Annotations: ro,
			Description: "Read-only: the clinic's subscription tier and how many plan credits remain this period. Finalizing a plan uses one credit; this connector cannot add credits.",
			InputSchema: obj(map[string]any{})},
		{Name: "list_treatments", Title: "List treatments", scope: domain.ScopeRead, Annotations: ro,
			Description: "Lists the clinic's active treatments with catalog prices (minor currency units). Use the ids when creating a plan.",
			InputSchema: obj(map[string]any{})},
		{Name: "list_plans", Title: "List plans", scope: domain.ScopeRead, Annotations: ro,
			Description: "Lists the clinic's most recent treatment plans (id, title, status, total).",
			InputSchema: obj(map[string]any{"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": maxListLimit}})},
		{Name: "get_plan", Title: "Get plan", scope: domain.ScopeRead, Annotations: ro,
			Description: "Returns one plan with its items and visits.",
			InputSchema: obj(map[string]any{"plan_id": str("Plan id")}, "plan_id")},
		{Name: "create_treatment_plan_draft", Title: "Create plan draft", scope: domain.ScopeWrite, Annotations: wr,
			Description: "Creates a DRAFT treatment plan for a patient. Drafts cost no credit and can be reviewed in Treatment Plus. The patient is created in the clinic's own records. Share only the patient data needed for the plan.",
			InputSchema: obj(map[string]any{
				"patient_name":    str("Patient full name"),
				"patient_contact": str("Optional phone or email"),
				"patient_country": str("Optional country"),
				"title":           str("Plan title"),
				"diagnoses":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"visits": map[string]any{"type": "array", "items": obj(map[string]any{
					"title": str("Visit title"), "phase_label": str("Phase label"), "note": str("Healing or care note")}, "title")},
				"items": map[string]any{"type": "array", "items": itemSchema, "minItems": 1},
			}, "patient_name", "title", "items")},
		{Name: "finalize_treatment_plan", Title: "Finalize plan", scope: domain.ScopeFinalize, Annotations: fin,
			Description: "Locks a draft plan so it can be sent to the patient. THIS USES ONE OF THE CLINIC'S PLAN CREDITS. Only call it after the clinic owner has explicitly agreed in this conversation, and pass confirm=true. It fails if the clinic has no credits left.",
			InputSchema: obj(map[string]any{
				"plan_id": str("Plan id"),
				"confirm": map[string]any{"type": "boolean", "description": "Must be true. Set only after the owner explicitly approved using one credit."},
			}, "plan_id", "confirm")},
		{Name: "create_share_link", Title: "Create share link", scope: domain.ScopeWrite, Annotations: wr,
			Description: "Creates a patient-facing web link for a finalized plan.",
			InputSchema: obj(map[string]any{"plan_id": str("Plan id")}, "plan_id")},
	}
}

func (t *Tools) tool(name string) (Tool, bool) {
	for _, d := range t.Definitions() {
		if d.Name == name {
			return d, true
		}
	}
	return Tool{}, false
}

// Call runs one tool. Errors of type *ToolError are safe to show; others are masked.
func (t *Tools) Call(ctx context.Context, v Verified, name string, raw json.RawMessage) (out any, err error) {
	def, ok := t.tool(name)
	if !ok {
		return nil, terr("unknown_tool", "unknown tool")
	}
	now := t.clk.Now()
	audited := false
	record := func(err error) {
		code := ""
		var te *ToolError
		if err != nil {
			code = "internal"
			if errors.As(err, &te) {
				code = te.Code
			}
		}
		_ = t.oauth.store.AddAudit(context.WithoutCancel(ctx), AuditEntry{
			ID: id.New(), ClinicID: v.Principal.ClinicID, UserID: v.Principal.UserID, ClientID: v.Token.ClientID,
			TokenID: v.Token.ID, Tool: name, OK: err == nil, ErrorCode: code, At: now,
		})
		audited = true
	}
	defer func() {
		if !audited {
			record(err)
		}
	}()

	if !v.Token.HasScope(def.scope) {
		return nil, terr("insufficient_scope", "this connection was not granted that permission")
	}
	if !t.oauth.lim.Allow("tool:"+v.Token.ID.String(), t.oauth.cfg.ToolCallsPerMin, time.Minute) ||
		!t.oauth.lim.Allow("toolclinic:"+v.Principal.ClinicID.String(), t.oauth.cfg.ToolCallsPerMin*3, time.Minute) {
		return nil, terr("rate_limited", "too many requests, slow down")
	}
	clinic := v.Principal.ClinicID

	switch name {
	case "get_account_status":
		s, err := t.status.Status(ctx, clinic)
		if err != nil {
			return nil, mapErr(err)
		}
		used := func(tool string) int {
			n, _ := t.oauth.store.CountToolCalls(ctx, clinic, tool, now.Add(-24*time.Hour))
			return n
		}
		return map[string]any{
			"subscription": s,
			"connector_limits_today": map[string]any{
				"drafts_left":   maxInt(0, t.oauth.cfg.DailyDraftCap-used("create_treatment_plan_draft")),
				"finalize_left": maxInt(0, t.oauth.cfg.DailyFinalizeCap-used("finalize_treatment_plan")),
				"share_left":    maxInt(0, t.oauth.cfg.DailyShareCap-used("create_share_link")),
			},
		}, nil
	case "list_treatments":
		ts, err := t.catalog.ListTreatments(ctx, clinic, 200)
		if err != nil {
			return nil, mapErr(err)
		}
		return map[string]any{"treatments": ts}, nil
	case "list_plans":
		var a struct {
			Limit int `json:"limit"`
		}
		if err := decodeArgs(raw, &a); err != nil {
			return nil, err
		}
		if a.Limit <= 0 || a.Limit > maxListLimit {
			a.Limit = 20
		}
		ps, err := t.plans.List(ctx, clinic, a.Limit)
		if err != nil {
			return nil, mapErr(err)
		}
		return map[string]any{"plans": ps}, nil
	case "get_plan":
		pid, err := planIDArg(raw, nil)
		if err != nil {
			return nil, err
		}
		p, err := t.plans.Get(ctx, clinic, pid)
		if err != nil {
			return nil, mapErr(err)
		}
		return p, nil
	case "create_treatment_plan_draft":
		in, err := parseDraft(raw)
		if err != nil {
			return nil, err
		}
		return t.capped(ctx, v, name, t.oauth.cfg.DailyDraftCap, now, func() (any, error) {
			p, err := t.plans.CreateDraft(ctx, clinic, in)
			if err != nil {
				return nil, mapErr(err)
			}
			return map[string]any{"plan": p, "note": "Draft created. No credit was used. Finalizing uses one credit."}, nil
		}, record)
	case "finalize_treatment_plan":
		var confirm bool
		pid, err := planIDArg(raw, &confirm)
		if err != nil {
			return nil, err
		}
		if !confirm {
			return nil, terr("confirmation_required", "finalizing uses one plan credit; ask the clinic owner and call again with confirm=true")
		}
		return t.capped(ctx, v, name, t.oauth.cfg.DailyFinalizeCap, now, func() (any, error) {
			p, err := t.plans.Finalize(ctx, clinic, pid)
			if err != nil {
				return nil, mapErr(err)
			}
			return map[string]any{"plan": p}, nil
		}, record)
	case "create_share_link":
		pid, err := planIDArg(raw, nil)
		if err != nil {
			return nil, err
		}
		return t.capped(ctx, v, name, t.oauth.cfg.DailyShareCap, now, func() (any, error) {
			r, err := t.share.CreateShareLink(ctx, clinic, pid)
			if err != nil {
				return nil, mapErr(err)
			}
			return r, nil
		}, record)
	}
	return nil, terr("unknown_tool", "unknown tool")
}

// capped runs fn under the clinic lock after checking the 24h cap, and writes the audit row
// BEFORE releasing the lock so concurrent calls cannot slip past the cap. Failed attempts count too.
func (t *Tools) capped(ctx context.Context, v Verified, name string, limit int, now time.Time, fn func() (any, error), record func(error)) (any, error) {
	l := t.clinicLock(v.Principal.ClinicID)
	l.Lock()
	defer l.Unlock()
	n, cerr := t.oauth.store.CountToolCalls(ctx, v.Principal.ClinicID, name, now.Add(-24*time.Hour))
	if cerr != nil {
		err := terr("unavailable", "temporarily unavailable")
		record(err)
		return nil, err
	}
	if n >= limit {
		err := terr("daily_limit", fmt.Sprintf("daily limit of %d for this action via the connector reached; use Treatment Plus directly or try tomorrow", limit))
		record(err)
		return nil, err
	}
	out, err := fn()
	record(err)
	return out, err
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// mapErr turns domain errors into safe messages; unknown errors are masked.
func mapErr(err error) error {
	var te *ToolError
	if errors.As(err, &te) {
		return err
	}
	var ce *errx.Error
	msg := ""
	if errors.As(err, &ce) {
		msg = ce.Message
	}
	switch {
	case errors.Is(err, errx.ErrNotFound):
		return terr("not_found", "not found")
	case errors.Is(err, errx.ErrForbidden):
		return terr("forbidden", firstNonEmpty(msg, "not allowed"))
	case errors.Is(err, errx.ErrInvalid):
		return terr("invalid", firstNonEmpty(msg, "invalid input"))
	case errors.Is(err, errx.ErrConflict):
		return terr("conflict", firstNonEmpty(msg, "conflict"))
	}
	if ce != nil && ce.Code != "" && (strings.Contains(ce.Code, "quota") || strings.Contains(ce.Code, "subscription") || strings.Contains(ce.Code, "credit") || strings.Contains(ce.Code, "tier")) {
		return terr(ce.Code, firstNonEmpty(msg, "plan credit limit reached"))
	}
	return err // masked by the transport layer
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	if len(raw) > 64*1024 {
		return terr("invalid", "arguments too large")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return terr("invalid", "invalid arguments")
	}
	return nil
}

func planIDArg(raw json.RawMessage, confirm *bool) (id.ID, error) {
	var a struct {
		PlanID  string `json:"plan_id"`
		Confirm *bool  `json:"confirm"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if confirm == nil {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(&a); err != nil {
		return id.ID{}, terr("invalid", "invalid arguments")
	}
	if confirm != nil {
		*confirm = a.Confirm != nil && *a.Confirm
	}
	pid, err := id.Parse(strings.TrimSpace(a.PlanID))
	if err != nil {
		return id.ID{}, terr("invalid", "plan_id is malformed")
	}
	return pid, nil
}

func cleanText(s string, max int, required bool, field string) (string, error) {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", terr("invalid", field+" is required")
	}
	if utf8.RuneCountInString(s) > max {
		return "", terr("invalid", field+" is too long")
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", terr("invalid", field+" contains invalid characters")
		}
	}
	return s, nil
}

func parseDraft(raw json.RawMessage) (DraftInput, error) {
	var a struct {
		PatientName    string   `json:"patient_name"`
		PatientContact string   `json:"patient_contact"`
		PatientCountry string   `json:"patient_country"`
		Title          string   `json:"title"`
		Diagnoses      []string `json:"diagnoses"`
		Visits         []struct {
			Title      string `json:"title"`
			PhaseLabel string `json:"phase_label"`
			Note       string `json:"note"`
		} `json:"visits"`
		Items []struct {
			TreatmentID    string   `json:"treatment_id"`
			TreatmentName  string   `json:"treatment_name"`
			Teeth          []string `json:"teeth"`
			Quantity       int      `json:"quantity"`
			UnitPriceMinor *int64   `json:"unit_price_minor"`
			Description    string   `json:"description"`
		} `json:"items"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return DraftInput{}, err
	}
	var in DraftInput
	var err error
	if in.PatientName, err = cleanText(a.PatientName, 120, true, "patient_name"); err != nil {
		return in, err
	}
	if in.PatientContact, err = cleanText(a.PatientContact, 120, false, "patient_contact"); err != nil {
		return in, err
	}
	if in.PatientCountry, err = cleanText(a.PatientCountry, 60, false, "patient_country"); err != nil {
		return in, err
	}
	if in.Title, err = cleanText(a.Title, maxTextShort, true, "title"); err != nil {
		return in, err
	}
	if len(a.Diagnoses) > maxDiagnoses {
		return in, terr("invalid", "too many diagnoses")
	}
	for _, d := range a.Diagnoses {
		d, err := cleanText(d, maxTextShort, true, "diagnosis")
		if err != nil {
			return in, err
		}
		in.Diagnoses = append(in.Diagnoses, d)
	}
	if len(a.Visits) > maxVisits {
		return in, terr("invalid", "too many visits")
	}
	for _, v := range a.Visits {
		var dv DraftVisit
		if dv.Title, err = cleanText(v.Title, maxTextShort, true, "visit title"); err != nil {
			return in, err
		}
		if dv.PhaseLabel, err = cleanText(v.PhaseLabel, 80, false, "phase_label"); err != nil {
			return in, err
		}
		if dv.Note, err = cleanText(v.Note, maxTextLong, false, "visit note"); err != nil {
			return in, err
		}
		in.Visits = append(in.Visits, dv)
	}
	if len(a.Items) == 0 || len(a.Items) > maxItems {
		return in, terr("invalid", fmt.Sprintf("1 to %d items are required", maxItems))
	}
	for _, it := range a.Items {
		var di DraftItem
		di.TreatmentID = strings.TrimSpace(it.TreatmentID)
		if di.TreatmentID != "" {
			if _, perr := id.Parse(di.TreatmentID); perr != nil {
				return in, terr("invalid", "treatment_id is malformed")
			}
		}
		if di.TreatmentName, err = cleanText(it.TreatmentName, maxTextShort, di.TreatmentID == "", "treatment_name"); err != nil {
			return in, err
		}
		if di.Description, err = cleanText(it.Description, maxTextLong, false, "description"); err != nil {
			return in, err
		}
		if it.Quantity == 0 {
			it.Quantity = 1
		}
		if it.Quantity < 1 || it.Quantity > maxQty {
			return in, terr("invalid", "quantity must be between 1 and 99")
		}
		di.Quantity = it.Quantity
		if it.UnitPriceMinor != nil {
			if *it.UnitPriceMinor < 0 || *it.UnitPriceMinor > maxUnitMinor {
				return in, terr("invalid", "unit_price_minor is out of range")
			}
			di.UnitPriceMinor = it.UnitPriceMinor
		}
		if len(it.Teeth) > maxTeethPer {
			return in, terr("invalid", "too many teeth on one item")
		}
		for _, th := range it.Teeth {
			th = strings.TrimSpace(th)
			if th == "" || len(th) > 3 {
				return in, terr("invalid", "tooth numbers must be FDI codes like 11 or 48")
			}
			for _, r := range th {
				if r < '0' || r > '9' {
					return in, terr("invalid", "tooth numbers must be FDI codes like 11 or 48")
				}
			}
			di.Teeth = append(di.Teeth, th)
		}
		in.Items = append(in.Items, di)
	}
	return in, nil
}
