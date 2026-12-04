// Package domain defines share-link tokens, access rules, and patient telemetry events.
package domain

import (
	"crypto/sha256"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type LinkScope string

const (
	ScopeFull    LinkScope = "full"
	ScopeVizOnly LinkScope = "viz_only"
)

func ParseLinkScope(raw string) LinkScope {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ScopeVizOnly), "viz", "3d", "simulation":
		return ScopeVizOnly
	default:
		return ScopeFull
	}
}

type Link struct {
	ID                id.ID      `json:"id"`
	ClinicID          id.ID      `json:"clinic_id"`
	PlanID            id.ID      `json:"plan_id"`
	TokenHash         []byte     `json:"-"`
	TokenPrefix       string     `json:"token_prefix"`
	Scope             LinkScope  `json:"scope"`
	ExpiresAt         time.Time  `json:"expires_at"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	ViewsCount        int        `json:"views_count"`
	LastViewedAt      *time.Time `json:"last_viewed_at,omitempty"`
	AcceptedAt        *time.Time `json:"accepted_at,omitempty"`
	AcceptedSignature string     `json:"accepted_signature,omitempty"`
	AcceptedIP        string     `json:"accepted_ip,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (l Link) NormalizedScope() LinkScope {
	if l.Scope == ScopeVizOnly {
		return ScopeVizOnly
	}
	return ScopeFull
}

func (l Link) AllowsFullPlan() bool {
	return l.NormalizedScope() == ScopeFull
}

func (l Link) IsVizOnly() bool {
	return l.NormalizedScope() == ScopeVizOnly
}

func (l Link) IsActive(now time.Time) bool {
	if l.RevokedAt != nil {
		return false
	}
	return now.Before(l.ExpiresAt)
}

func (l Link) IsExpired(now time.Time) bool {
	return !now.Before(l.ExpiresAt)
}

func (l Link) IsRevoked() bool {
	return l.RevokedAt != nil
}

func (l Link) IsAccepted() bool {
	return l.AcceptedAt != nil
}

type EventKind string

const (
	EventOpened        EventKind = "opened"
	EventSectionViewed EventKind = "section_viewed"
	EventVizPlayed     EventKind = "viz_played"
	EventCTA           EventKind = "cta"
	EventAccepted      EventKind = "accepted"
	EventPDFDownloaded EventKind = "pdf_downloaded"
)

func ParseEventKind(raw string) EventKind {
	if k, err := ValidateEventKind(raw); err == nil {
		return k
	}
	return EventKind(raw)
}

func ValidateEventKind(raw string) (EventKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(EventOpened):
		return EventOpened, nil
	case string(EventSectionViewed):
		return EventSectionViewed, nil
	case string(EventVizPlayed):
		return EventVizPlayed, nil
	case string(EventCTA):
		return EventCTA, nil
	case string(EventAccepted):
		return EventAccepted, nil
	case string(EventPDFDownloaded):
		return EventPDFDownloaded, nil
	default:
		return "", errx.New("invalid_event_kind", "unsupported event kind", errx.ErrInvalid)
	}
}

type Event struct {
	ID        id.ID          `json:"id"`
	ClinicID  id.ID          `json:"clinic_id"`
	LinkID    id.ID          `json:"link_id"`
	Kind      EventKind      `json:"kind"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

// HashToken calculates SHA-256 hash of a raw token.
func HashToken(raw string) []byte {
	h := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return h[:]
}
