// Package pg is the PostgreSQL mcp store.
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/app"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Store struct{ pool *pgxpool.Pool }

var _ app.Store = (*Store)(nil)

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func toUUID(v id.ID) pgtype.UUID {
	var u pgtype.UUID
	_ = u.Scan(v.UUIDString())
	return u
}

func fromUUID(u pgtype.UUID) id.ID {
	out, _ := id.FromBytes(u.Bytes[:])
	return out
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errx.ErrNotFound
	}
	return err
}

func (s *Store) CreateClient(ctx context.Context, c domain.Client) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tp_mcp_clients (client_id, name, redirect_uris, created_at) VALUES ($1,$2,$3,$4)`,
		c.ID, c.Name, c.RedirectURIs, c.CreatedAt)
	return err
}

func (s *Store) GetClient(ctx context.Context, cid string) (domain.Client, error) {
	var c domain.Client
	err := s.pool.QueryRow(ctx, `SELECT client_id, name, redirect_uris, created_at FROM tp_mcp_clients WHERE client_id=$1`, cid).
		Scan(&c.ID, &c.Name, &c.RedirectURIs, &c.CreatedAt)
	return c, notFound(err)
}

func (s *Store) CountClientsSince(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_mcp_clients WHERE created_at > $1`, since).Scan(&n)
	return n, err
}

func (s *Store) SaveAuthCode(ctx context.Context, c domain.AuthCode) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tp_mcp_auth_codes
		(code_hash, client_id, user_id, clinic_id, redirect_uri, code_challenge, resource, scopes, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		c.Hash, c.ClientID, toUUID(c.UserID), toUUID(c.ClinicID), c.RedirectURI, c.Challenge, c.Resource, c.Scopes, c.ExpiresAt)
	return err
}

func (s *Store) ConsumeAuthCode(ctx context.Context, hash []byte, now time.Time) (domain.AuthCode, error) {
	var c domain.AuthCode
	var uid, cid pgtype.UUID
	err := s.pool.QueryRow(ctx, `DELETE FROM tp_mcp_auth_codes WHERE code_hash=$1
		RETURNING code_hash, client_id, user_id, clinic_id, redirect_uri, code_challenge, resource, scopes, expires_at`, hash).
		Scan(&c.Hash, &c.ClientID, &uid, &cid, &c.RedirectURI, &c.Challenge, &c.Resource, &c.Scopes, &c.ExpiresAt)
	if err != nil {
		return domain.AuthCode{}, notFound(err)
	}
	c.UserID, c.ClinicID = fromUUID(uid), fromUUID(cid)
	if !now.Before(c.ExpiresAt) {
		return domain.AuthCode{}, errx.ErrNotFound
	}
	return c, nil
}

func (s *Store) SaveToken(ctx context.Context, t domain.Token) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tp_mcp_tokens
		(id, family_id, client_id, user_id, clinic_id, resource, scopes, access_hash, refresh_hash,
		 access_expires_at, refresh_expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		toUUID(t.ID), toUUID(t.FamilyID), t.ClientID, toUUID(t.UserID), toUUID(t.ClinicID), t.Resource, t.Scopes,
		t.AccessHash, t.RefreshHash, t.AccessExpires, t.RefreshExpires, t.CreatedAt)
	return err
}

const tokenCols = `id, family_id, client_id, user_id, clinic_id, resource, scopes, access_hash, refresh_hash,
	access_expires_at, refresh_expires_at, refresh_used_at, revoked_at, created_at`

func scanToken(row pgx.Row) (domain.Token, error) {
	var t domain.Token
	var i, f, u, c pgtype.UUID
	err := row.Scan(&i, &f, &t.ClientID, &u, &c, &t.Resource, &t.Scopes, &t.AccessHash, &t.RefreshHash,
		&t.AccessExpires, &t.RefreshExpires, &t.RefreshUsedAt, &t.RevokedAt, &t.CreatedAt)
	if err != nil {
		return domain.Token{}, notFound(err)
	}
	t.ID, t.FamilyID, t.UserID, t.ClinicID = fromUUID(i), fromUUID(f), fromUUID(u), fromUUID(c)
	return t, nil
}

func (s *Store) TokenByAccessHash(ctx context.Context, h []byte) (domain.Token, error) {
	return scanToken(s.pool.QueryRow(ctx, `SELECT `+tokenCols+` FROM tp_mcp_tokens WHERE access_hash=$1`, h))
}

func (s *Store) TokenByRefreshHash(ctx context.Context, h []byte) (domain.Token, error) {
	return scanToken(s.pool.QueryRow(ctx, `SELECT `+tokenCols+` FROM tp_mcp_tokens WHERE refresh_hash=$1`, h))
}

func (s *Store) MarkRefreshUsed(ctx context.Context, tid id.ID, now time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE tp_mcp_tokens SET refresh_used_at=$2 WHERE id=$1 AND refresh_used_at IS NULL`, toUUID(tid), now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) RevokeFamily(ctx context.Context, fam id.ID, now time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE tp_mcp_tokens SET revoked_at=$2 WHERE family_id=$1 AND revoked_at IS NULL`, toUUID(fam), now)
	return err
}

func (s *Store) RevokeAllForUser(ctx context.Context, uid id.ID, now time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE tp_mcp_tokens SET revoked_at=$2 WHERE user_id=$1 AND revoked_at IS NULL`, toUUID(uid), now)
	return int(tag.RowsAffected()), err
}

func (s *Store) ListActiveForUser(ctx context.Context, uid id.ID, now time.Time) ([]domain.Token, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+tokenCols+` FROM tp_mcp_tokens
		WHERE user_id=$1 AND revoked_at IS NULL AND refresh_used_at IS NULL AND refresh_expires_at > $2
		ORDER BY created_at DESC LIMIT 50`, toUUID(uid), now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Token
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) AddAudit(ctx context.Context, e app.AuditEntry) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tp_mcp_audit (id, clinic_id, user_id, client_id, token_id, tool, ok, error_code, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		toUUID(e.ID), toUUID(e.ClinicID), toUUID(e.UserID), e.ClientID, toUUID(e.TokenID), e.Tool, e.OK, e.ErrorCode, e.At)
	return err
}

func (s *Store) CountToolCalls(ctx context.Context, clinic id.ID, tool string, since time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tp_mcp_audit
		WHERE clinic_id=$1 AND tool=$2 AND created_at > $3
		  AND error_code NOT IN ('daily_limit','confirmation_required','insufficient_scope','rate_limited','invalid','unknown_tool')`, toUUID(clinic), tool, since).Scan(&n)
	return n, err
}

func (s *Store) Cleanup(ctx context.Context, now time.Time) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM tp_mcp_auth_codes WHERE expires_at < $1`, now); err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM tp_mcp_tokens WHERE refresh_expires_at < $1`, now.Add(-7*24*time.Hour)); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM tp_mcp_audit WHERE created_at < $1`, now.Add(-180*24*time.Hour))
	return err
}
