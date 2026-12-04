package authn

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/httpx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// BlockedChecker reports whether a user has been suspended by an admin.
type BlockedChecker func(ctx context.Context, userID id.ID) (bool, error)

const (
	blockedCacheTTL     = 15 * time.Second
	blockedCacheMaxSize = 4096
)

type blockedEntry struct {
	blocked bool
	until   time.Time
}

type blockedGate struct {
	check BlockedChecker
	mu    sync.Mutex
	cache map[id.ID]blockedEntry
}

// WithBlockedChecker makes Require/Optional reject tokens of suspended users.
// Results are cached briefly so the check does not hit the database on every request.
func (j *JWT) WithBlockedChecker(check BlockedChecker) *JWT {
	if check == nil {
		j.gate = nil
		return j
	}
	j.gate = &blockedGate{check: check, cache: make(map[id.ID]blockedEntry)}
	return j
}

// Forget drops the cached verdict so suspensions/reactivations apply immediately.
func (j *JWT) Forget(userID id.ID) {
	if j.gate == nil {
		return
	}
	j.gate.mu.Lock()
	delete(j.gate.cache, userID)
	j.gate.mu.Unlock()
}

func (j *JWT) isBlocked(ctx context.Context, userID id.ID) bool {
	g := j.gate
	if g == nil {
		return false
	}
	now := j.clock.Now()
	g.mu.Lock()
	if e, ok := g.cache[userID]; ok && now.Before(e.until) {
		g.mu.Unlock()
		return e.blocked
	}
	g.mu.Unlock()

	blocked, err := g.check(ctx, userID)
	if err != nil {
		// Fail open on infrastructure errors: a DB blip must not lock everyone out.
		return false
	}
	g.mu.Lock()
	if len(g.cache) >= blockedCacheMaxSize {
		for k, v := range g.cache {
			if !now.Before(v.until) {
				delete(g.cache, k)
			}
		}
		if len(g.cache) >= blockedCacheMaxSize {
			clear(g.cache)
		}
	}
	g.cache[userID] = blockedEntry{blocked: blocked, until: now.Add(blockedCacheTTL)}
	g.mu.Unlock()
	return blocked
}

func (j *JWT) principalFrom(r *http.Request) (Principal, bool) {
	raw := Bearer(r.Header.Get("Authorization"))
	if raw == "" {
		return Principal{}, false
	}
	principal, err := j.ParseAccess(raw)
	if err != nil {
		return Principal{}, false
	}
	if j.isBlocked(r.Context(), principal.UserID) {
		return Principal{}, false
	}
	return principal, true
}

func withPrincipal(r *http.Request, principal Principal) *http.Request {
	ctx := ctxkey.WithClinicID(r.Context(), principal.WorkspaceID.String())
	ctx = ctxkey.WithUserID(ctx, principal.UserID.String())
	ctx = ctxkey.WithRole(ctx, string(principal.Role))
	return r.WithContext(ctx)
}

func (j *JWT) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := j.principalFrom(r)
		if !ok {
			httpx.WriteError(w, errx.ErrUnauthenticated)
			return
		}
		next.ServeHTTP(w, withPrincipal(r, principal))
	})
}

// RequireAdmin authenticates and then demands the admin role.
func (j *JWT) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := j.principalFrom(r)
		if !ok {
			httpx.WriteError(w, errx.ErrUnauthenticated)
			return
		}
		if principal.Role != domain.RoleAdmin {
			httpx.WriteError(w, errx.ErrForbidden)
			return
		}
		next.ServeHTTP(w, withPrincipal(r, principal))
	})
}

func (j *JWT) Optional(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := j.principalFrom(r)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, withPrincipal(r, principal))
	})
}
