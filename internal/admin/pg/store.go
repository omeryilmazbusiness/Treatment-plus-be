// Package pg is the PostgreSQL adapter of the admin context. All queries are cross-tenant:
// the admin role is enforced by the HTTP middleware and re-checked by the application service.
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/treatment-plus/treatment-plus-be/internal/admin/app"
	"github.com/treatment-plus/treatment-plus-be/internal/admin/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	subdomain "github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

var _ app.Store = (*Store)(nil)

// ---------------------------------------------------------------- helpers

type where struct {
	clauses []string
	args    []any
}

// add appends a clause; every "?" in it is replaced by the new positional parameter.
func (w *where) add(clause string, v any) {
	w.args = append(w.args, v)
	w.clauses = append(w.clauses, strings.ReplaceAll(clause, "?", fmt.Sprintf("$%d", len(w.args))))
}

func (w *where) addRaw(clause string) { w.clauses = append(w.clauses, clause) }

func (w *where) sql() string {
	if len(w.clauses) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.clauses, " AND ")
}

func (w *where) next() int { return len(w.args) + 1 }

func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

func toUUID(v id.ID) pgtype.UUID {
	var u pgtype.UUID
	copy(u.Bytes[:], v.Bytes())
	u.Valid = true
	return u
}

func fromUUID(u pgtype.UUID) id.ID {
	if !u.Valid {
		return id.ID{}
	}
	out, err := id.FromBytes(u.Bytes[:])
	if err != nil {
		return id.ID{}
	}
	return out
}

func mapNotFound(err error, code, msg string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errx.New(code, msg, errx.ErrNotFound)
	}
	return err
}

// ---------------------------------------------------------------- overview

func (s *Store) Overview(ctx context.Context, now time.Time) (domain.Overview, error) {
	var o domain.Overview
	since7d := now.AddDate(0, 0, -7)
	since30d := now.AddDate(0, 0, -30)
	err := s.pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE m.role <> 'admin'),
			0,
			count(*) FILTER (WHERE m.role = 'admin'),
			count(*) FILTER (WHERE u.disabled_at IS NOT NULL),
			count(*) FILTER (WHERE m.role <> 'admin' AND u.created_at >= $1),
			count(*) FILTER (WHERE m.role <> 'admin' AND u.created_at >= $2)
		FROM tp_users u
		JOIN tp_memberships m ON m.user_id = u.id
	`, since7d, since30d).Scan(&o.TotalUsers, &o.ClinicUsers, &o.PersonalUsers, &o.AdminUsers, &o.DisabledUsers, &o.NewUsers7d, &o.NewUsers30d)
	if err != nil {
		return o, err
	}

	err = s.pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE status <> 'draft'),
			count(*) FILTER (WHERE created_at >= $1),
			count(*) FILTER (WHERE created_at >= $2)
		FROM tp_plans
	`, since7d, since30d).Scan(&o.DocumentsTotal, &o.DocumentsReady, &o.Documents7d, &o.Documents30d)
	if err != nil {
		return o, err
	}

	err = s.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE cs.plan_id IS NULL OR cs.plan_id IN ('free_trial', 'free_zero')),
			count(*) FILTER (WHERE cs.plan_id IS NOT NULL AND cs.plan_id NOT IN ('free_trial', 'free_zero')
				AND cs.status IN ('active', 'trialing') AND cs.current_period_end > $1),
			count(*) FILTER (WHERE cs.plan_id IS NOT NULL AND cs.plan_id NOT IN ('free_trial', 'free_zero')
				AND NOT (cs.status IN ('active', 'trialing') AND cs.current_period_end > $1))
		FROM tp_memberships m
		JOIN tp_clinics w ON w.id = m.workspace_id AND w.owner_user_id = m.user_id
		LEFT JOIN tp_clinic_subscriptions cs ON cs.workspace_id = m.workspace_id
		WHERE m.role <> 'admin'
	`, now).Scan(&o.FreeUsers, &o.PaidUsers, &o.ExpiredSubscription)
	if err != nil {
		return o, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT sp.id, sp.name, count(cs.id)
		FROM tp_subscription_plans sp
		LEFT JOIN tp_clinic_subscriptions cs ON cs.plan_id = sp.id
		GROUP BY sp.id, sp.name, sp.price_cents, sp.is_active
		HAVING sp.is_active = true OR sp.id = 'free_trial' OR count(cs.id) > 0
		ORDER BY sp.price_cents ASC, sp.id ASC
	`)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	o.PlanBreakdown = []domain.PlanCount{}
	for rows.Next() {
		var pc domain.PlanCount
		if err := rows.Scan(&pc.PlanID, &pc.PlanName, &pc.Users); err != nil {
			return o, err
		}
		o.PlanBreakdown = append(o.PlanBreakdown, pc)
	}
	if err := rows.Err(); err != nil {
		return o, err
	}

	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_complaints WHERE status = 'open'`).Scan(&o.OpenComplaints); err != nil {
		return o, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_patients`).Scan(&o.PatientsTotal); err != nil {
		return o, err
	}

	activityRows, err := s.pool.Query(ctx, `
		WITH days AS (
			SELECT generate_series(
				date_trunc('day', $1::timestamptz AT TIME ZONE 'UTC') - interval '29 days',
				date_trunc('day', $1::timestamptz AT TIME ZONE 'UTC'),
				interval '1 day'
			)::date AS day
		),
		users_by_day AS (
			SELECT (u.created_at AT TIME ZONE 'UTC')::date AS day, count(*) AS cnt
			FROM tp_users u
			JOIN tp_memberships m ON m.user_id = u.id
			WHERE m.role <> 'admin'
			  AND u.created_at >= (date_trunc('day', $1::timestamptz AT TIME ZONE 'UTC') - interval '29 days') AT TIME ZONE 'UTC'
			GROUP BY 1
		),
		docs_by_day AS (
			SELECT (p.created_at AT TIME ZONE 'UTC')::date AS day, count(*) AS cnt
			FROM tp_plans p
			WHERE p.created_at >= (date_trunc('day', $1::timestamptz AT TIME ZONE 'UTC') - interval '29 days') AT TIME ZONE 'UTC'
			GROUP BY 1
		)
		SELECT to_char(d.day, 'YYYY-MM-DD'), COALESCE(u.cnt, 0), COALESCE(p.cnt, 0)
		FROM days d
		LEFT JOIN users_by_day u ON u.day = d.day
		LEFT JOIN docs_by_day p ON p.day = d.day
		ORDER BY d.day ASC
	`, now)
	if err != nil {
		return o, err
	}
	defer activityRows.Close()
	o.DailyActivity = []domain.DailyMetric{}
	for activityRows.Next() {
		var dm domain.DailyMetric
		if err := activityRows.Scan(&dm.Date, &dm.NewUsers, &dm.Documents); err != nil {
			return o, err
		}
		o.DailyActivity = append(o.DailyActivity, dm)
	}
	if err := activityRows.Err(); err != nil {
		return o, err
	}

	return o, nil
}

// ---------------------------------------------------------------- users

const userSelect = `
	SELECT u.id, w.id, u.email::text, w.name, m.role::text, u.is_root_admin, u.disabled_at, u.created_at,
	       (SELECT max(se.created_at) FROM tp_sessions se WHERE se.user_id = u.id),
	       COALESCE(d.total, 0), COALESCE(d.ready, 0), d.last_at, COALESCE(pt.n, 0),
	       t.terms_version, t.accepted_at,
	       cs.id, cs.plan_id, cs.status, cs.current_period_start, cs.current_period_end, cs.cancel_at_period_end,
	       cs.canceled_at, cs.plans_created_count, cs.web_presentations_created_count, cs.bonus_plan_quota,
	       cs.usage_period_start, cs.created_at, cs.updated_at,
	       sp.name, sp.tier, sp.billing_interval, sp.plan_quota, sp.web_presentation_quota
	FROM tp_users u
	JOIN tp_memberships m ON m.user_id = u.id
	JOIN tp_clinics w ON w.id = m.workspace_id
	LEFT JOIN tp_clinic_subscriptions cs ON cs.workspace_id = w.id
	LEFT JOIN tp_subscription_plans sp ON sp.id = cs.plan_id
	LEFT JOIN LATERAL (
		SELECT count(*) AS total, count(*) FILTER (WHERE status <> 'draft') AS ready, max(created_at) AS last_at
		FROM tp_plans WHERE workspace_id = w.id
	) d ON true
	LEFT JOIN LATERAL (
		SELECT count(*) AS n FROM tp_patients WHERE workspace_id = w.id
	) pt ON true
	LEFT JOIN LATERAL (
		SELECT terms_version, accepted_at FROM tp_terms_acceptances
		WHERE user_id = u.id ORDER BY accepted_at DESC LIMIT 1
	) t ON true
`

var userSortSQL = map[string]string{
	"created_at": "u.created_at",
	"email":      "u.email",
	"name":       "w.name",
	"documents":  "COALESCE(d.total, 0)",
	"used":       "COALESCE(cs.plans_created_count, 0)",
}

func scanUser(row pgx.Row, now time.Time) (domain.UserSummary, error) {
	var (
		uID, wID                                pgtype.UUID
		u                                       domain.UserSummary
		disabledAt, lastActive, lastDoc, termAt pgtype.Timestamptz
		termsVersion                            *string

		subID                              pgtype.UUID
		planID, status                     *string
		periodStart, periodEnd             pgtype.Timestamptz
		cancelAtEnd                        *bool
		canceledAt                         pgtype.Timestamptz
		plansCreated, webCreated, bonus    *int32
		usageStart, subCreated, subUpdated pgtype.Timestamptz
		planName, tier, interval           *string
		planQuota, webQuota                *int32
	)
	err := row.Scan(
		&uID, &wID, &u.Email, &u.Name, &u.Role, &u.IsRootAdmin, &disabledAt, &u.CreatedAt,
		&lastActive,
		&u.DocumentsTotal, &u.DocumentsReady, &lastDoc, &u.PatientsCount,
		&termsVersion, &termAt,
		&subID, &planID, &status, &periodStart, &periodEnd, &cancelAtEnd,
		&canceledAt, &plansCreated, &webCreated, &bonus,
		&usageStart, &subCreated, &subUpdated,
		&planName, &tier, &interval, &planQuota, &webQuota,
	)
	if err != nil {
		return u, err
	}
	u.UserID, u.WorkspaceID = fromUUID(uID), fromUUID(wID)
	if disabledAt.Valid {
		t := disabledAt.Time
		u.Disabled, u.DisabledAt = true, &t
	}
	if lastActive.Valid {
		t := lastActive.Time
		u.LastActiveAt = &t
	}
	if lastDoc.Valid {
		t := lastDoc.Time
		u.LastDocumentAt = &t
	}
	if termsVersion != nil {
		u.TermsVersion = *termsVersion
	}
	if termAt.Valid {
		t := termAt.Time
		u.TermsAcceptedAt = &t
	}
	if planID != nil && planName != nil {
		sub := subdomain.ClinicSubscription{
			ID:                 fromUUID(subID),
			WorkspaceID:        u.WorkspaceID,
			PlanID:             *planID,
			Status:             subdomain.SubscriptionStatus(deref(status, "")),
			CurrentPeriodStart: periodStart.Time,
			CurrentPeriodEnd:   periodEnd.Time,
			CancelAtPeriodEnd:  derefB(cancelAtEnd),
			PlansCreatedCount:  int(deref32(plansCreated)),
			BonusPlanQuota:     int(deref32(bonus)),
			UsagePeriodStart:   usageStart.Time,
			CreatedAt:          subCreated.Time,
			UpdatedAt:          subUpdated.Time,
			Plan: subdomain.SubscriptionPlan{
				ID:                   *planID,
				Name:                 *planName,
				Tier:                 subdomain.PlanTier(deref(tier, "")),
				BillingInterval:      subdomain.BillingInterval(deref(interval, "")),
				PlanQuota:            int(deref32(planQuota)),
				WebPresentationQuota: int(deref32(webQuota)),
			},
			WebPresentationsCreatedCount: int(deref32(webCreated)),
		}
		if canceledAt.Valid {
			t := canceledAt.Time
			sub.CanceledAt = &t
		}
		info := domain.NewSubscriptionInfo(sub, now)
		u.Subscription = &info
	}
	return u, nil
}

func deref(p *string, d string) string {
	if p == nil {
		return d
	}
	return *p
}

func derefB(p *bool) bool { return p != nil && *p }

func deref32(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}

func (s *Store) ListUsers(ctx context.Context, f domain.UserFilter, now time.Time) ([]domain.UserSummary, int, error) {
	var w where
	if f.Query != "" {
		w.add("(u.email::text ILIKE ? OR w.name ILIKE ?)", likePattern(f.Query))
	}
	if f.Role == "clinic" {
		w.addRaw("m.role IN ('clinic', 'personal')")
	} else if f.Role != "" {
		w.add("m.role = ?::identity_role", f.Role)
	}
	switch f.PlanID {
	case "":
	case "none":
		w.addRaw("cs.plan_id IS NULL")
	default:
		w.add("cs.plan_id = ?", f.PlanID)
	}
	if f.SubStatus != "" {
		w.add("cs.status = ?", f.SubStatus)
	}
	switch f.Account {
	case "active":
		w.addRaw("u.disabled_at IS NULL")
	case "disabled":
		w.addRaw("u.disabled_at IS NOT NULL")
	}

	var total int
	countSQL := `SELECT count(*) FROM tp_users u
		JOIN tp_memberships m ON m.user_id = u.id
		JOIN tp_clinics w ON w.id = m.workspace_id
		LEFT JOIN tp_clinic_subscriptions cs ON cs.workspace_id = w.id` + w.sql()
	if err := s.pool.QueryRow(ctx, countSQL, w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dir := "ASC"
	if f.Desc {
		dir = "DESC"
	}
	order := userSortSQL[f.Sort]
	if order == "" {
		order = "u.created_at"
	}
	args := append([]any{}, w.args...)
	args = append(args, f.Limit, f.Offset)
	sql := userSelect + w.sql() +
		fmt.Sprintf(" ORDER BY %s %s, u.id ASC LIMIT $%d OFFSET $%d", order, dir, len(w.args)+1, len(w.args)+2)

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.UserSummary
	for rows.Next() {
		u, err := scanUser(rows, now)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

func (s *Store) GetUser(ctx context.Context, userID id.ID, now time.Time) (domain.UserDetail, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, userSelect+" WHERE u.id = $1 LIMIT 1", toUUID(userID)), now)
	if err != nil {
		return domain.UserDetail{}, mapNotFound(err, "user_not_found", "user not found")
	}
	d := domain.UserDetail{UserSummary: u, RecentDocuments: []domain.Document{}}
	err = s.pool.QueryRow(ctx, `
		SELECT phone, email, website, address FROM tp_clinic_settings WHERE workspace_id = $1
	`, toUUID(u.WorkspaceID)).Scan(&d.Contact.Phone, &d.Contact.Email, &d.Contact.Website, &d.Contact.Address)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return d, err
	}
	docs, err := s.listUserRecentDocuments(ctx, u.WorkspaceID, 20)
	if err != nil {
		return d, err
	}
	if docs != nil {
		d.RecentDocuments = docs
	}
	return d, nil
}

func (s *Store) findTarget(ctx context.Context, cond string, arg any) (app.Target, error) {
	var (
		t        app.Target
		uID, wID pgtype.UUID
	)
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, m.workspace_id, u.email::text, m.role::text, u.is_root_admin, (u.disabled_at IS NOT NULL)
		FROM tp_users u JOIN tp_memberships m ON m.user_id = u.id
		WHERE `+cond+` LIMIT 1`, arg).Scan(&uID, &wID, &t.Email, &t.Role, &t.IsRootAdmin, &t.Disabled)
	if err != nil {
		return t, mapNotFound(err, "user_not_found", "user not found")
	}
	t.UserID, t.WorkspaceID = fromUUID(uID), fromUUID(wID)
	return t, nil
}

func (s *Store) FindTarget(ctx context.Context, userID id.ID) (app.Target, error) {
	return s.findTarget(ctx, "u.id = $1", toUUID(userID))
}

func (s *Store) FindTargetByEmail(ctx context.Context, email string) (app.Target, error) {
	return s.findTarget(ctx, "u.email = $1", email)
}

func (s *Store) SetUserDisabled(ctx context.Context, userID id.ID, disabled bool, at time.Time) error {
	var ts any
	if disabled {
		ts = at
	}
	tag, err := s.pool.Exec(ctx, `UPDATE tp_users SET disabled_at = $2 WHERE id = $1`, toUUID(userID), ts)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errx.New("user_not_found", "user not found", errx.ErrNotFound)
	}
	return nil
}

func (s *Store) ListWorkspaceStaffIDs(ctx context.Context, workspaceID id.ID) ([]id.ID, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.user_id
		FROM tp_memberships m
		WHERE m.workspace_id = $1
		  AND m.role = 'staff'::identity_role
	`, toUUID(workspaceID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []id.ID
	for rows.Next() {
		var uID pgtype.UUID
		if err := rows.Scan(&uID); err != nil {
			return nil, err
		}
		out = append(out, fromUUID(uID))
	}
	return out, rows.Err()
}

func (s *Store) SetPasswordHash(ctx context.Context, userID id.ID, hash string, _ time.Time) error {
	tag, err := s.pool.Exec(ctx, `UPDATE tp_users SET password_hash = $2 WHERE id = $1`, toUUID(userID), hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errx.New("user_not_found", "user not found", errx.ErrNotFound)
	}
	return nil
}

func (s *Store) RevokeSessions(ctx context.Context, userID id.ID, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE tp_sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE user_id = $1
	`, toUUID(userID), at)
	return err
}

// ---------------------------------------------------------------- subscriptions & plans

const planColumns = `sp.id, sp.tier, sp.name, sp.description, sp.billing_interval, sp.price_cents, sp.currency,
	sp.plan_quota, sp.web_presentation_quota, sp.has_3d_viz, sp.has_patient_portal, sp.has_telemetry,
	sp.has_digital_signature, sp.has_onboarding_session, sp.features, sp.is_active, sp.created_at`

func scanPlan(row pgx.Row) (subdomain.SubscriptionPlan, error) {
	var (
		p        subdomain.SubscriptionPlan
		features []byte
	)
	err := row.Scan(&p.ID, &p.Tier, &p.Name, &p.Description, &p.BillingInterval, &p.PriceCents, &p.Currency,
		&p.PlanQuota, &p.WebPresentationQuota, &p.Has3DViz, &p.HasPatientPortal, &p.HasTelemetry,
		&p.HasDigitalSignature, &p.HasOnboardingSession, &features, &p.IsActive, &p.CreatedAt)
	if err != nil {
		return p, err
	}
	p.Features = []string{}
	if len(features) > 0 {
		_ = json.Unmarshal(features, &p.Features)
	}
	return p, nil
}

func (s *Store) ListPlans(ctx context.Context) ([]subdomain.SubscriptionPlan, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+planColumns+` FROM tp_subscription_plans sp
		ORDER BY sp.is_active DESC, sp.price_cents ASC, sp.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []subdomain.SubscriptionPlan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPlan(ctx context.Context, planID string) (subdomain.SubscriptionPlan, error) {
	p, err := scanPlan(s.pool.QueryRow(ctx, `SELECT `+planColumns+` FROM tp_subscription_plans sp WHERE sp.id = $1`, planID))
	if err != nil {
		return p, mapNotFound(err, "plan_not_found", "subscription plan not found")
	}
	return p, nil
}

func (s *Store) CreatePlan(ctx context.Context, p subdomain.SubscriptionPlan) error {
	features, _ := json.Marshal(p.Features)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tp_subscription_plans (
			id, tier, name, description, billing_interval, price_cents, currency, plan_quota,
			web_presentation_quota, has_3d_viz, has_patient_portal, has_telemetry,
			has_digital_signature, has_onboarding_session, features, is_active
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16)
	`, p.ID, string(p.Tier), p.Name, p.Description, string(p.BillingInterval), p.PriceCents, p.Currency, p.PlanQuota,
		p.WebPresentationQuota, p.Has3DViz, p.HasPatientPortal, p.HasTelemetry,
		p.HasDigitalSignature, p.HasOnboardingSession, string(features), p.IsActive)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.New("plan_exists", "a plan with this id already exists", errx.ErrConflict)
	}
	return err
}

func (s *Store) UpdatePlan(ctx context.Context, p subdomain.SubscriptionPlan) error {
	features, _ := json.Marshal(p.Features)
	tag, err := s.pool.Exec(ctx, `
		UPDATE tp_subscription_plans SET
			tier = $2, name = $3, description = $4, billing_interval = $5, price_cents = $6, currency = $7,
			plan_quota = $8, web_presentation_quota = $9, has_3d_viz = $10, has_patient_portal = $11,
			has_telemetry = $12, has_digital_signature = $13, has_onboarding_session = $14,
			features = $15::jsonb, is_active = $16
		WHERE id = $1
	`, p.ID, string(p.Tier), p.Name, p.Description, string(p.BillingInterval), p.PriceCents, p.Currency,
		p.PlanQuota, p.WebPresentationQuota, p.Has3DViz, p.HasPatientPortal,
		p.HasTelemetry, p.HasDigitalSignature, p.HasOnboardingSession, string(features), p.IsActive)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errx.New("plan_not_found", "subscription plan not found", errx.ErrNotFound)
	}
	return nil
}

func (s *Store) CountPlanSubscribers(ctx context.Context, planID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_clinic_subscriptions WHERE plan_id = $1`, planID).Scan(&n)
	return n, err
}

func (s *Store) ListAddonPacks(ctx context.Context) ([]subdomain.CreditAddonPack, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, label, description, credits, price_cents, currency, popular, sort_order, is_active, purchase_count, created_at, updated_at
		FROM tp_credit_addon_packs
		ORDER BY price_cents ASC, credits ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []subdomain.CreditAddonPack{}
	for rows.Next() {
		var p subdomain.CreditAddonPack
		if err := rows.Scan(
			&p.ID, &p.Label, &p.Description, &p.Credits, &p.PriceCents, &p.Currency,
			&p.Popular, &p.SortOrder, &p.IsActive, &p.PurchaseCount, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetAddonPack(ctx context.Context, packID string) (subdomain.CreditAddonPack, error) {
	var p subdomain.CreditAddonPack
	err := s.pool.QueryRow(ctx, `
		SELECT id, label, description, credits, price_cents, currency, popular, sort_order, is_active, purchase_count, created_at, updated_at
		FROM tp_credit_addon_packs
		WHERE id = $1
	`, packID).Scan(
		&p.ID, &p.Label, &p.Description, &p.Credits, &p.PriceCents, &p.Currency,
		&p.Popular, &p.SortOrder, &p.IsActive, &p.PurchaseCount, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return p, mapNotFound(err, "addon_not_found", "credit addon pack not found")
	}
	return p, nil
}

func (s *Store) CreateAddonPack(ctx context.Context, p subdomain.CreditAddonPack) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tp_credit_addon_packs (
			id, label, description, credits, price_cents, currency, popular, sort_order, is_active, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
	`, p.ID, p.Label, p.Description, p.Credits, p.PriceCents, p.Currency, p.Popular, p.SortOrder, p.IsActive, p.CreatedAt, p.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.New("addon_exists", "credit addon pack id already exists", errx.ErrConflict)
	}
	return err
}

func (s *Store) UpdateAddonPack(ctx context.Context, p subdomain.CreditAddonPack) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE tp_credit_addon_packs
		SET label = $2, description = $3, credits = $4, price_cents = $5, currency = $6,
		    popular = $7, sort_order = $8, is_active = $9, updated_at = $10
		WHERE id = $1
	`, p.ID, p.Label, p.Description, p.Credits, p.PriceCents, p.Currency, p.Popular, p.SortOrder, p.IsActive, p.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errx.New("addon_not_found", "credit addon pack not found", errx.ErrNotFound)
	}
	return nil
}

func (s *Store) GetSubscription(ctx context.Context, workspaceID id.ID) (subdomain.ClinicSubscription, error) {
	var (
		out        subdomain.ClinicSubscription
		subID, ws  pgtype.UUID
		canceledAt pgtype.Timestamptz
		features   []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT cs.id, cs.workspace_id, cs.plan_id, cs.status, cs.current_period_start, cs.current_period_end,
		       cs.cancel_at_period_end, cs.canceled_at, cs.plans_created_count, cs.web_presentations_created_count,
		       cs.bonus_plan_quota, cs.usage_period_start, cs.created_at, cs.updated_at,
		       `+planColumns+`
		FROM tp_clinic_subscriptions cs
		JOIN tp_subscription_plans sp ON sp.id = cs.plan_id
		WHERE cs.workspace_id = $1
	`, toUUID(workspaceID)).Scan(
		&subID, &ws, &out.PlanID, &out.Status, &out.CurrentPeriodStart, &out.CurrentPeriodEnd,
		&out.CancelAtPeriodEnd, &canceledAt, &out.PlansCreatedCount, &out.WebPresentationsCreatedCount,
		&out.BonusPlanQuota, &out.UsagePeriodStart, &out.CreatedAt, &out.UpdatedAt,
		&out.Plan.ID, &out.Plan.Tier, &out.Plan.Name, &out.Plan.Description, &out.Plan.BillingInterval,
		&out.Plan.PriceCents, &out.Plan.Currency, &out.Plan.PlanQuota, &out.Plan.WebPresentationQuota,
		&out.Plan.Has3DViz, &out.Plan.HasPatientPortal, &out.Plan.HasTelemetry, &out.Plan.HasDigitalSignature,
		&out.Plan.HasOnboardingSession, &features, &out.Plan.IsActive, &out.Plan.CreatedAt,
	)
	if err != nil {
		return out, mapNotFound(err, "subscription_not_found", "account has no subscription")
	}
	out.ID, out.WorkspaceID = fromUUID(subID), fromUUID(ws)
	if canceledAt.Valid {
		t := canceledAt.Time
		out.CanceledAt = &t
	}
	out.Plan.Features = []string{}
	if len(features) > 0 {
		_ = json.Unmarshal(features, &out.Plan.Features)
	}
	return out, nil
}

func (s *Store) SaveSubscription(ctx context.Context, sub subdomain.ClinicSubscription) error {
	created := sub.CreatedAt
	if created.IsZero() {
		created = sub.UpdatedAt
	}
	usage := sub.UsagePeriodStart
	if usage.IsZero() {
		usage = sub.CurrentPeriodStart
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tp_clinic_subscriptions (
			id, workspace_id, plan_id, status, current_period_start, current_period_end,
			cancel_at_period_end, canceled_at, plans_created_count, web_presentations_created_count,
			bonus_plan_quota, usage_period_start, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (workspace_id) DO UPDATE SET
			plan_id = EXCLUDED.plan_id,
			status = EXCLUDED.status,
			current_period_start = EXCLUDED.current_period_start,
			current_period_end = EXCLUDED.current_period_end,
			cancel_at_period_end = EXCLUDED.cancel_at_period_end,
			canceled_at = EXCLUDED.canceled_at,
			plans_created_count = EXCLUDED.plans_created_count,
			web_presentations_created_count = EXCLUDED.web_presentations_created_count,
			bonus_plan_quota = EXCLUDED.bonus_plan_quota,
			usage_period_start = EXCLUDED.usage_period_start,
			updated_at = now()
	`, toUUID(sub.ID), toUUID(sub.WorkspaceID), sub.PlanID, string(sub.Status), sub.CurrentPeriodStart,
		sub.CurrentPeriodEnd, sub.CancelAtPeriodEnd, sub.CanceledAt, sub.PlansCreatedCount,
		sub.WebPresentationsCreatedCount, sub.BonusPlanQuota, usage, created, sub.UpdatedAt)
	return err
}

// ---------------------------------------------------------------- documents

func (s *Store) listUserRecentDocuments(ctx context.Context, workspaceID id.ID, limit int) ([]domain.Document, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.workspace_id, u.email::text, w.name, p.title, p.kind, p.status, p.currency,
		       p.totals_grand, p.created_at, p.updated_at
		FROM tp_plans p
		JOIN tp_clinics w ON w.id = p.workspace_id
		JOIN tp_users u ON u.id = w.owner_user_id
		WHERE p.workspace_id = $1
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT $2`, toUUID(workspaceID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Document
	for rows.Next() {
		var (
			d       domain.Document
			pID, ws pgtype.UUID
		)
		if err := rows.Scan(&pID, &ws, &d.OwnerEmail, &d.WorkspaceName, &d.Title, &d.Kind, &d.Status, &d.Currency,
			&d.TotalsGrand, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.ID, d.WorkspaceID = fromUUID(pID), fromUUID(ws)
		out = append(out, d)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- admin accounts

func (s *Store) CreateAdmin(ctx context.Context, a app.NewAdmin) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO tp_users (id, email, full_name, password_hash, is_root_admin) VALUES ($1, $2, $3, $4, $5)
		`, toUUID(a.UserID), a.Email, a.Name, a.PasswordHash, a.Root); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tp_clinics (id, name, owner_user_id, kind) VALUES ($1, $2, $3, 'admin'::identity_role)
		`, toUUID(a.WorkspaceID), a.Name, toUUID(a.UserID)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tp_memberships (user_id, workspace_id, role) VALUES ($1, $2, 'admin'::identity_role)
		`, toUUID(a.UserID), toUUID(a.WorkspaceID)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO tp_terms_acceptances (
				id, user_id, workspace_id, terms_version, terms_locale, terms_sha256, accepted_ip, user_agent, accepted_at
			) VALUES ($1, $2, $3, $4, $5, $6, '', 'admin-provision', $7)
			ON CONFLICT (user_id, terms_version) DO NOTHING
		`, toUUID(id.New()), toUUID(a.UserID), toUUID(a.WorkspaceID), a.TermsVersion, a.TermsLocale, a.TermsSHA256, a.At)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.New("email_taken", "email already registered or main admin already exists", errx.ErrConflict)
	}
	return err
}

func (s *Store) RootAdminExists(ctx context.Context) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tp_users WHERE is_root_admin)`).Scan(&ok)
	return ok, err
}

// ---------------------------------------------------------------- audit

func (s *Store) InsertAudit(ctx context.Context, e domain.AuditEntry) error {
	details, err := json.Marshal(e.Details)
	if err != nil {
		details = []byte("{}")
	}
	var target any
	if e.TargetUserID != nil {
		target = toUUID(*e.TargetUserID)
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO tp_admin_audit_log (id, admin_user_id, action, target_user_id, details, created_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6)
	`, toUUID(e.ID), toUUID(e.AdminUserID), e.Action, target, string(details), e.CreatedAt)
	return err
}

func (s *Store) ListAudit(ctx context.Context, limit, offset int) ([]domain.AuditEntry, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_admin_audit_log`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.admin_user_id, au.email::text, a.action, a.target_user_id, COALESCE(tu.email::text, ''),
		       a.details, a.created_at
		FROM tp_admin_audit_log a
		JOIN tp_users au ON au.id = a.admin_user_id
		LEFT JOIN tp_users tu ON tu.id = a.target_user_id
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.AuditEntry
	for rows.Next() {
		var (
			e            domain.AuditEntry
			aID, adminID pgtype.UUID
			target       pgtype.UUID
			details      []byte
		)
		if err := rows.Scan(&aID, &adminID, &e.AdminEmail, &e.Action, &target, &e.TargetEmail, &details, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		e.ID, e.AdminUserID = fromUUID(aID), fromUUID(adminID)
		if target.Valid {
			t := fromUUID(target)
			e.TargetUserID = &t
		}
		e.Details = map[string]any{}
		if len(details) > 0 {
			_ = json.Unmarshal(details, &e.Details)
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// ---------------------------------------------------------------- complaints

const complaintSelect = `
	SELECT c.id, c.user_id, c.workspace_id, u.email::text, COALESCE(NULLIF(u.full_name, ''), w.name), w.name,
	       c.category, c.subject, c.message, c.status, c.admin_note, c.resolved_at, c.created_at, c.updated_at
	FROM tp_complaints c
	JOIN tp_users u ON u.id = c.user_id
	JOIN tp_clinics w ON w.id = c.workspace_id
`

func scanComplaint(scan func(dest ...any) error) (domain.Complaint, error) {
	var (
		c            domain.Complaint
		cID, uID, ws pgtype.UUID
	)
	err := scan(
		&cID, &uID, &ws, &c.UserEmail, &c.UserName, &c.ClinicName,
		&c.Category, &c.Subject, &c.Message, &c.Status, &c.AdminNote,
		&c.ResolvedAt, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return c, err
	}
	c.ID, c.UserID, c.WorkspaceID = fromUUID(cID), fromUUID(uID), fromUUID(ws)
	return c, nil
}

func (s *Store) CreateComplaint(ctx context.Context, c domain.Complaint) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tp_complaints (
			id, user_id, workspace_id, category, subject, message, status, admin_note, resolved_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, toUUID(c.ID), toUUID(c.UserID), toUUID(c.WorkspaceID), c.Category, c.Subject, c.Message, c.Status, c.AdminNote, c.ResolvedAt, c.CreatedAt, c.UpdatedAt)
	return err
}

func (s *Store) ListUserComplaints(ctx context.Context, userID id.ID, limit, offset int) ([]domain.Complaint, int, error) {
	u := toUUID(userID)
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_complaints WHERE user_id = $1`, u).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, complaintSelect+` WHERE c.user_id = $1 ORDER BY c.created_at DESC, c.id DESC LIMIT $2 OFFSET $3`, u, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.Complaint
	for rows.Next() {
		c, err := scanComplaint(rows.Scan)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Store) ListComplaints(ctx context.Context, f domain.ComplaintFilter) ([]domain.Complaint, int, error) {
	var w where
	if f.Query != "" {
		w.add("(c.subject ILIKE ? OR c.message ILIKE ? OR u.email::text ILIKE ? OR w.name ILIKE ?)", likePattern(f.Query))
	}
	if f.Status != "" {
		w.add("c.status = ?", f.Status)
	}
	if f.Category != "" {
		w.add("c.category = ?", f.Category)
	}

	var total int
	countSQL := `
		SELECT count(*)
		FROM tp_complaints c
		JOIN tp_users u ON u.id = c.user_id
		JOIN tp_clinics w ON w.id = c.workspace_id
	` + w.sql()
	if err := s.pool.QueryRow(ctx, countSQL, w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	q := complaintSelect + w.sql() + fmt.Sprintf(
		" ORDER BY c.created_at DESC, c.id DESC LIMIT $%d OFFSET $%d",
		w.next(), w.next()+1,
	)
	args := append(append([]any{}, w.args...), f.Limit, f.Offset)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.Complaint
	for rows.Next() {
		c, err := scanComplaint(rows.Scan)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Store) CountComplaintsByStatus(ctx context.Context) (domain.ComplaintStatusCounts, error) {
	var c domain.ComplaintStatusCounts
	err := s.pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE status = 'open'),
			count(*) FILTER (WHERE status = 'in_progress'),
			count(*) FILTER (WHERE status = 'resolved')
		FROM tp_complaints
	`).Scan(&c.All, &c.Open, &c.InProgress, &c.Resolved)
	return c, err
}

func (s *Store) GetComplaint(ctx context.Context, complaintID id.ID) (domain.Complaint, error) {
	c, err := scanComplaint(s.pool.QueryRow(ctx, complaintSelect+` WHERE c.id = $1`, toUUID(complaintID)).Scan)
	if err != nil {
		return domain.Complaint{}, mapNotFound(err, "complaint_not_found", "complaint not found")
	}
	return c, nil
}

func (s *Store) UpdateComplaint(ctx context.Context, c domain.Complaint) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE tp_complaints
		SET status = $2, admin_note = $3, resolved_at = $4, updated_at = $5
		WHERE id = $1
	`, toUUID(c.ID), c.Status, c.AdminNote, c.ResolvedAt, c.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errx.New("complaint_not_found", "complaint not found", errx.ErrNotFound)
	}
	return nil
}

// ---------------------------------------------------------------- platform settings

func (s *Store) GetPlatformSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := s.pool.QueryRow(ctx, `SELECT value FROM tp_platform_settings WHERE key = $1`, key).Scan(&val)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return val, nil
}

func (s *Store) SetPlatformSetting(ctx context.Context, key, value string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tp_platform_settings (key, value)
		VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
	`, key, value)
	return err
}
