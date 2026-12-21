// Package domain is the treatment planning context (Classic form).
package domain

import (
	"math"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/money"
)

type PlanKind string

const (
	KindClassic  PlanKind = "classic"
	KindUltimate PlanKind = "ultimate"
	KindBoth     PlanKind = "both"
)

type PlanStatus string

const (
	StatusDraft    PlanStatus = "draft"
	StatusReady    PlanStatus = "ready"
	StatusSent     PlanStatus = "sent"
	StatusViewed   PlanStatus = "viewed"
	StatusAccepted PlanStatus = "accepted"
	StatusExpired  PlanStatus = "expired"
)

var (
	// ErrPlanLocked is returned when attempting to modify a plan that is no longer in draft status.
	ErrPlanLocked = errx.New("plan_locked", "cannot modify ready or finalized plan", errx.ErrInvalid)
)

type Patient struct {
	ID          id.ID     `json:"id"`
	WorkspaceID id.ID     `json:"workspace_id"`
	Name        string    `json:"name"`
	Contact     string    `json:"contact"` // Decrypted representation in domain
	Country     string    `json:"country"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (p Patient) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return errx.New("invalid_patient_name", "patient name cannot be empty", errx.ErrInvalid)
	}
	return nil
}

type Visit struct {
	ID          id.ID     `json:"id"`
	PlanID      id.ID     `json:"plan_id"`
	WorkspaceID id.ID     `json:"workspace_id"`
	OrderNum    int       `json:"order_num"`
	Title       string    `json:"title"`
	PhaseLabel  string    `json:"phase_label"`
	VisitDate   string    `json:"visit_date,omitempty"`
	HealingNote string    `json:"healing_note"`
	ChartTeeth  []string  `json:"chart_teeth,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Item struct {
	ID            id.ID     `json:"id"`
	PlanID        id.ID     `json:"plan_id"`
	VisitID       *id.ID    `json:"visit_id,omitempty"`
	WorkspaceID   id.ID     `json:"workspace_id"`
	TreatmentID   *id.ID    `json:"treatment_id,omitempty"`
	TreatmentName string    `json:"treatment_name"`
	AnimationCode string    `json:"animation_code,omitempty"`
	ToothNumber   *string   `json:"tooth_number,omitempty"`
	Teeth         []string  `json:"teeth,omitempty"`
	Description   string    `json:"description,omitempty"`
	Quantity      int       `json:"quantity"`
	UnitPrice     int64     `json:"unit_price"` // minor units (kuruş)
	IsPackage     bool      `json:"is_package"` // package items do not increase total
	OrderNum      int       `json:"order_num"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (i Item) LineTotal() int64 {
	if i.IsPackage {
		return 0
	}
	if i.Quantity <= 0 || i.UnitPrice <= 0 {
		return 0
	}
	q := int64(i.Quantity)
	if i.UnitPrice > math.MaxInt64/q {
		return math.MaxInt64
	}
	return q * i.UnitPrice
}

type Discount struct {
	ID          id.ID     `json:"id"`
	PlanID      id.ID     `json:"plan_id"`
	WorkspaceID id.ID     `json:"workspace_id"`
	Label       string    `json:"label"`
	Amount      int64     `json:"amount"` // minor units (kuruş)
	OrderNum    int       `json:"order_num"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Totals struct {
	Subtotal int64 `json:"subtotal"` // minor unit
	Discount int64 `json:"discount"` // minor unit
	Grand    int64 `json:"grand"`    // minor unit
}

func CalculateTotals(items []Item, discounts []Discount, curr money.Currency) (Totals, error) {
	var subtotal int64
	for _, it := range items {
		line := it.LineTotal()
		mSub, err := money.New(subtotal, curr)
		if err != nil {
			return Totals{}, err
		}
		mLine, err := money.New(line, curr)
		if err != nil {
			return Totals{}, err
		}
		res, err := mSub.Add(mLine)
		if err != nil {
			return Totals{}, err
		}
		subtotal = res.Amount
	}

	var discountTotal int64
	for _, d := range discounts {
		if d.Amount < 0 {
			continue
		}
		mDisc, err := money.New(discountTotal, curr)
		if err != nil {
			return Totals{}, err
		}
		mAdd, err := money.New(d.Amount, curr)
		if err != nil {
			return Totals{}, err
		}
		res, err := mDisc.Add(mAdd)
		if err != nil {
			return Totals{}, err
		}
		discountTotal = res.Amount
	}

	// A discount can never exceed what it discounts: keep subtotal - discount = grand
	// so the PDF and the patient page never show a discount larger than the bill.
	if discountTotal > subtotal {
		discountTotal = subtotal
	}
	grand := subtotal - discountTotal

	return Totals{
		Subtotal: subtotal,
		Discount: discountTotal,
		Grand:    grand,
	}, nil
}

type Plan struct {
	ID                 id.ID          `json:"id"`
	WorkspaceID        id.ID          `json:"workspace_id"`
	PatientID          id.ID          `json:"patient_id"`
	Title              string         `json:"title"`
	Kind               PlanKind       `json:"kind"`
	Status             PlanStatus     `json:"status"`
	Currency           money.Currency `json:"currency"`
	Palette            Palette        `json:"palette"`
	Locale             Locale         `json:"locale"`
	Diagnoses          []string       `json:"diagnoses"`
	Situation          Situation      `json:"situation"`
	WelcomeLetter      string         `json:"welcome_letter"`
	VideoURL           string         `json:"video_url"`
	BeforeAfterCaseIDs []string       `json:"before_after_case_ids"`
	TotalsSubtotal     int64          `json:"totals_subtotal"`
	TotalsDiscount     int64          `json:"totals_discount"`
	TotalsGrand        int64          `json:"totals_grand"`
	SnapshotJSON       any            `json:"snapshot_json,omitempty"`
	PDFQuotaChargedAt  *time.Time     `json:"pdf_quota_charged_at,omitempty"`
	WebQuotaChargedAt  *time.Time     `json:"web_quota_charged_at,omitempty"`
	FreeEditsUsed      int            `json:"free_edits_used"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`

	Patient   *Patient   `json:"patient,omitempty"`
	Visits    []Visit    `json:"visits,omitempty"`
	Items     []Item     `json:"items,omitempty"`
	Discounts []Discount `json:"discounts,omitempty"`
}

// Free revision policy after locking a plan (1 credit grants 3 free edits within 3 days).
const (
	MaxFreeEditsAfterLock = 3
	FreeEditWindow        = 3 * 24 * time.Hour
)

// NeedsCreditOnLock reports whether locking this plan at `now` will consume 1 credit.
// First lock always costs 1 credit. Subsequent re-locks are free while within 3 days
// of the last credit charge AND fewer than 3 free edits have been used.
func (p Plan) NeedsCreditOnLock(now time.Time) bool {
	if p.PDFQuotaChargedAt == nil {
		return true
	}
	if p.FreeEditsUsed >= MaxFreeEditsAfterLock {
		return true
	}
	return !now.Before(p.PDFQuotaChargedAt.Add(FreeEditWindow))
}

// CanModify returns true if the plan is in draft status and can be edited.
func (p Plan) CanModify() bool {
	return p.Status == StatusDraft
}

// IsReadyOrPresented returns true if the plan has been locked and ready/presented to the patient.
func (p Plan) IsReadyOrPresented() bool {
	switch p.Status {
	case StatusReady, StatusSent, StatusViewed, StatusAccepted:
		return true
	default:
		return false
	}
}

// Validate verifies domain invariants for a plan.
func (p Plan) Validate() error {
	if p.WorkspaceID.IsZero() {
		return errx.New("invalid_workspace_id", "workspace id is required", errx.ErrInvalid)
	}
	if p.PatientID.IsZero() {
		return errx.New("invalid_patient_id", "patient id is required", errx.ErrInvalid)
	}
	if strings.TrimSpace(p.Title) == "" {
		return errx.New("invalid_title", "title cannot be empty", errx.ErrInvalid)
	}
	return nil
}

type ClinicStatSnapshot struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type ClinicDoctorSnapshot struct {
	Name     string               `json:"name"`
	Title    string               `json:"title"`
	Subtitle string               `json:"subtitle"`
	Bio      string               `json:"bio"`
	PhotoKey string               `json:"photo_key"`
	Stats    []ClinicStatSnapshot `json:"stats,omitempty"`
}

type ClinicLabSnapshot struct {
	Title    string               `json:"title"`
	Text     string               `json:"text"`
	ImageKey string               `json:"image_key"`
	Stats    []ClinicStatSnapshot `json:"stats,omitempty"`
}

type ClinicAwardsSnapshot struct {
	Text      string   `json:"text"`
	BadgeKeys []string `json:"badge_keys,omitempty"`
}

type ClinicHotelSnapshot struct {
	Name     string `json:"name"`
	Text     string `json:"text"`
	ImageKey string `json:"image_key"`
}

type ClinicSnapshot struct {
	Name        string               `json:"name"`
	Slogan      string               `json:"slogan"`
	Phone       string               `json:"phone"`
	Email       string               `json:"email"`
	Website     string               `json:"website"`
	Address     string               `json:"address"`
	Hours       string               `json:"hours"`
	Palette     string               `json:"palette"`
	Locale      string               `json:"locale"`
	Currency    string               `json:"currency"`
	LogoKey     string               `json:"logo_key"`
	CoverKey    string               `json:"cover_key"`
	MapURL      string               `json:"map_url"`
	Intro       string               `json:"intro"`
	Legal       string               `json:"legal"`
	AboutText      string               `json:"about_text"`
	AboutKey       string               `json:"about_key"`
	CoordinatorKey string               `json:"coordinator_key,omitempty"`
	SmileKey       string               `json:"smile_key,omitempty"`
	WelcomeBody    string               `json:"welcome_body"`
	SignerName  string               `json:"signer_name"`
	SignerTitle string               `json:"signer_title"`
	Highlights  []ClinicStatSnapshot `json:"highlights,omitempty"`
	Doctor      ClinicDoctorSnapshot `json:"doctor"`
	Lab         ClinicLabSnapshot    `json:"lab"`
	Awards      ClinicAwardsSnapshot `json:"awards"`
	Hotel       ClinicHotelSnapshot  `json:"hotel"`
	TemplateID  string               `json:"template_id"`
	ShowMotifs  bool                 `json:"show_motifs"`
}

type PatientSnapshot struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
}

type ItemSnapshot struct {
	VisitTitle    string   `json:"visit_title"`
	TreatmentName string   `json:"treatment_name"`
	AnimationCode string   `json:"animation_code,omitempty"`
	ToothNumber   *string  `json:"tooth_number,omitempty"`
	Teeth         []string `json:"teeth,omitempty"`
	Description   string   `json:"description,omitempty"`
	Quantity      int      `json:"quantity"`
	UnitPrice     int64    `json:"unit_price"`
	IsPackage     bool     `json:"is_package"`
	LineTotal     int64    `json:"line_total"`
}

type Snapshot struct {
	PlanID    string          `json:"plan_id"`
	Title     string          `json:"title"`
	Kind      string          `json:"kind"`
	Currency  string          `json:"currency"`
	Palette   string          `json:"palette"`
	Locale    string          `json:"locale"`
	Clinic    ClinicSnapshot  `json:"clinic"`
	Patient   PatientSnapshot `json:"patient"`
	Diagnoses []string        `json:"diagnoses"`
	Situation Situation       `json:"situation"`
	Visits    []Visit         `json:"visits"`
	Items     []ItemSnapshot  `json:"items"`
	Discounts []Discount      `json:"discounts"`
	Totals    Totals          `json:"totals"`
	ReadyAt   time.Time       `json:"ready_at"`
}
