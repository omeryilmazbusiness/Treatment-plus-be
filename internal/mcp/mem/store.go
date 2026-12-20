// Package mem is an in-memory mcp store for tests.
package mem

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/app"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Store struct {
	mu      sync.Mutex
	clients map[string]domain.Client
	codes   map[string]domain.AuthCode
	tokens  map[id.ID]*domain.Token
	audit   []app.AuditEntry
}

var _ app.Store = (*Store)(nil)

func New() *Store {
	return &Store{clients: map[string]domain.Client{}, codes: map[string]domain.AuthCode{}, tokens: map[id.ID]*domain.Token{}}
}

func (s *Store) CreateClient(_ context.Context, c domain.Client) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[c.ID] = c
	return nil
}

func (s *Store) GetClient(_ context.Context, cid string) (domain.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.clients[cid]
	if !ok {
		return domain.Client{}, errx.ErrNotFound
	}
	return c, nil
}

func (s *Store) CountClientsSince(_ context.Context, since time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.clients {
		if c.CreatedAt.After(since) {
			n++
		}
	}
	return n, nil
}

func (s *Store) SaveAuthCode(_ context.Context, c domain.AuthCode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes[string(c.Hash)] = c
	return nil
}

func (s *Store) ConsumeAuthCode(_ context.Context, hash []byte, now time.Time) (domain.AuthCode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[string(hash)]
	if !ok {
		return domain.AuthCode{}, errx.ErrNotFound
	}
	delete(s.codes, string(hash))
	if !now.Before(c.ExpiresAt) {
		return domain.AuthCode{}, errx.ErrNotFound
	}
	return c, nil
}

func (s *Store) SaveToken(_ context.Context, t domain.Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := t
	s.tokens[t.ID] = &cp
	return nil
}

func (s *Store) find(match func(*domain.Token) bool) (domain.Token, error) {
	for _, t := range s.tokens {
		if match(t) {
			return *t, nil
		}
	}
	return domain.Token{}, errx.ErrNotFound
}

func (s *Store) TokenByAccessHash(_ context.Context, h []byte) (domain.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.find(func(t *domain.Token) bool { return bytes.Equal(t.AccessHash, h) })
}

func (s *Store) TokenByRefreshHash(_ context.Context, h []byte) (domain.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.find(func(t *domain.Token) bool { return bytes.Equal(t.RefreshHash, h) })
}

func (s *Store) MarkRefreshUsed(_ context.Context, tid id.ID, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[tid]
	if !ok {
		return false, errx.ErrNotFound
	}
	if t.RefreshUsedAt != nil {
		return false, nil
	}
	t.RefreshUsedAt = &now
	return true, nil
}

func (s *Store) RevokeFamily(_ context.Context, fam id.ID, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tokens {
		if t.FamilyID == fam && t.RevokedAt == nil {
			n := now
			t.RevokedAt = &n
		}
	}
	return nil
}

func (s *Store) RevokeAllForUser(_ context.Context, uid id.ID, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, t := range s.tokens {
		if t.UserID == uid && t.RevokedAt == nil {
			c := now
			t.RevokedAt = &c
			n++
		}
	}
	return n, nil
}

func (s *Store) ListActiveForUser(_ context.Context, uid id.ID, now time.Time) ([]domain.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Token
	for _, t := range s.tokens {
		if t.UserID == uid && t.RevokedAt == nil && now.Before(t.RefreshExpires) && t.RefreshUsedAt == nil {
			out = append(out, *t)
		}
	}
	return out, nil
}

func (s *Store) AddAudit(_ context.Context, e app.AuditEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, e)
	return nil
}

func (s *Store) CountToolCalls(_ context.Context, clinic id.ID, tool string, since time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, e := range s.audit {
		if e.ClinicID == clinic && e.Tool == tool && e.At.After(since) && !app.PreActionRejection(e.ErrorCode) {
			n++
		}
	}
	return n, nil
}

// Audit returns a copy of the audit trail (tests).
func (s *Store) Audit() []app.AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]app.AuditEntry(nil), s.audit...)
}

func (s *Store) Cleanup(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, c := range s.codes {
		if !now.Before(c.ExpiresAt) {
			delete(s.codes, k)
		}
	}
	return nil
}
