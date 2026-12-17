package pg

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/postgres/dbgen"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/rls"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Store struct {
	pool *pgxpool.Pool
	q    *dbgen.Queries
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: dbgen.New(pool)}
}

func (s *Store) GetVisible(ctx context.Context, workspaceID id.ID) (domain.Workspace, error) {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return domain.Workspace{}, errx.ErrNotFound
	}
	var out domain.Workspace
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := rls.Apply(ctx, tx); err != nil {
			return err
		}
		row, err := s.q.WithTx(tx).IdentityGetClinicByID(ctx, toUUID(workspaceID))
		if err != nil {
			return mapNotFound(err)
		}
		out = workspaceFromClinic(row)
		return nil
	})
	return out, err
}

func (s *Store) FindByWorkspaceID(ctx context.Context, workspaceID id.ID) (domain.Account, error) {
	row, err := s.q.IdentityFindAccountByWorkspace(ctx, toUUID(workspaceID))
	if err != nil {
		return domain.Account{}, mapNotFound(err)
	}
	acc := accountFrom(row)
	if err := s.hydrateUserProfile(ctx, &acc.User); err != nil {
		return domain.Account{}, err
	}
	return acc, nil
}

func (s *Store) FindByUserAndWorkspace(ctx context.Context, userID, workspaceID id.ID) (domain.Account, error) {
	var (
		uID, wID, ownerID pgtype.UUID
		email, pwHash     string
		fullName, avatar  string
		googleSub         string
		userCreatedAt     pgtype.Timestamptz
		wsName            string
		wsKind, role      string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.email::text, u.password_hash, u.full_name, u.avatar_url, u.google_sub, u.created_at,
		       w.id, w.owner_user_id, w.name, w.kind::text, m.role::text
		FROM tp_users u
		JOIN tp_memberships m ON m.user_id = u.id
		JOIN tp_clinics w ON w.id = m.workspace_id
		WHERE u.id = $1 AND w.id = $2
		LIMIT 1
	`, toUUID(userID), toUUID(workspaceID)).Scan(
		&uID, &email, &pwHash, &fullName, &avatar, &googleSub, &userCreatedAt,
		&wID, &ownerID, &wsName, &wsKind, &role,
	)
	if err != nil {
		return domain.Account{}, mapNotFound(err)
	}
	return domain.Account{
		User: domain.User{
			ID:           mustID(uID),
			Email:        email,
			Name:         fullName,
			AvatarURL:    avatar,
			GoogleSub:    googleSub,
			PasswordHash: pwHash,
			CreatedAt:    userCreatedAt.Time,
		},
		Workspace: domain.Workspace{
			ID:          mustID(wID),
			OwnerUserID: mustID(ownerID),
			Name:        wsName,
			Kind:        domain.Role(wsKind),
		},
		Role: domain.Role(role),
	}, nil
}

func (s *Store) ListStaff(ctx context.Context, workspaceID id.ID) ([]domain.StaffMember, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, m.workspace_id, u.email::text, u.full_name, m.title, m.role::text, u.disabled_at, m.created_at
		FROM tp_memberships m
		JOIN tp_users u ON u.id = m.user_id
		WHERE m.workspace_id = $1
		  AND m.role = 'staff'::identity_role
		ORDER BY m.created_at ASC
	`, toUUID(workspaceID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.StaffMember, 0, domain.MaxStaffPerClinic)
	for rows.Next() {
		var (
			uID, wID   pgtype.UUID
			email      string
			fullName   string
			title      string
			role       string
			disabledAt pgtype.Timestamptz
			createdAt  pgtype.Timestamptz
		)
		if err := rows.Scan(&uID, &wID, &email, &fullName, &title, &role, &disabledAt, &createdAt); err != nil {
			return nil, err
		}
		var dis *time.Time
		if disabledAt.Valid {
			t := disabledAt.Time
			dis = &t
		}
		out = append(out, domain.StaffMember{
			ID:          mustID(uID),
			WorkspaceID: mustID(wID),
			Email:       email,
			Name:        fullName,
			Title:       title,
			Role:        domain.Role(role),
			DisabledAt:  dis,
			CreatedAt:   createdAt.Time,
		})
	}
	return out, rows.Err()
}

func (s *Store) CreateStaff(ctx context.Context, params app.StaffCreateParams) (domain.StaffMember, error) {
	var created domain.StaffMember
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var lockedID pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM tp_clinics WHERE id = $1 FOR UPDATE`, toUUID(params.WorkspaceID)).Scan(&lockedID); err != nil {
			return mapNotFound(err)
		}
		var count int
		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			FROM tp_memberships
			WHERE workspace_id = $1 AND role = 'staff'::identity_role
		`, toUUID(params.WorkspaceID)).Scan(&count); err != nil {
			return err
		}
		if count >= params.MaxStaff {
			return domain.ErrStaffLimitReached
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tp_users (id, email, password_hash, full_name, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $5)
		`, toUUID(params.UserID), params.Email, params.PasswordHash, params.FullName, toTimestamptz(params.CreatedAt)); err != nil {
			return mapWrite(err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tp_memberships (user_id, workspace_id, role, title, created_by, created_at)
			VALUES ($1, $2, 'staff'::identity_role, $3, $4, $5)
		`, toUUID(params.UserID), toUUID(params.WorkspaceID), params.Title, toUUID(params.CreatedBy), toTimestamptz(params.CreatedAt)); err != nil {
			return mapWrite(err)
		}
		created = domain.StaffMember{
			ID:          params.UserID,
			WorkspaceID: params.WorkspaceID,
			Email:       params.Email,
			Name:        params.FullName,
			Title:       params.Title,
			Role:        domain.RoleStaff,
			CreatedAt:   params.CreatedAt,
		}
		return nil
	})
	return created, err
}

func (s *Store) UpdateStaff(ctx context.Context, workspaceID, staffUserID id.ID, params app.StaffUpdateParams) (domain.StaffMember, error) {
	var out domain.StaffMember
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1
				FROM tp_memberships m
				JOIN tp_clinics w ON w.id = m.workspace_id
				WHERE m.workspace_id = $1
				  AND m.user_id = $2
				  AND m.role = 'staff'::identity_role
				  AND w.owner_user_id <> $2
			)
		`, toUUID(workspaceID), toUUID(staffUserID)).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errx.ErrNotFound
		}

		if params.FullName != nil {
			if _, err := tx.Exec(ctx, `UPDATE tp_users SET full_name = $2, updated_at = $3 WHERE id = $1`,
				toUUID(staffUserID), *params.FullName, toTimestamptz(params.UpdatedAt)); err != nil {
				return mapWrite(err)
			}
		}
		if params.PasswordHash != nil {
			if _, err := tx.Exec(ctx, `UPDATE tp_users SET password_hash = $2, updated_at = $3 WHERE id = $1`,
				toUUID(staffUserID), *params.PasswordHash, toTimestamptz(params.UpdatedAt)); err != nil {
				return mapWrite(err)
			}
			if _, err := tx.Exec(ctx, `UPDATE tp_sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE user_id = $1 AND revoked_at IS NULL`,
				toUUID(staffUserID), toTimestamptz(params.UpdatedAt)); err != nil {
				return err
			}
		}
		if params.Disabled != nil {
			if *params.Disabled {
				if _, err := tx.Exec(ctx, `UPDATE tp_users SET disabled_at = COALESCE(disabled_at, $2), updated_at = $2 WHERE id = $1`,
					toUUID(staffUserID), toTimestamptz(params.UpdatedAt)); err != nil {
					return mapWrite(err)
				}
				if _, err := tx.Exec(ctx, `UPDATE tp_sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE user_id = $1 AND revoked_at IS NULL`,
					toUUID(staffUserID), toTimestamptz(params.UpdatedAt)); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec(ctx, `UPDATE tp_users SET disabled_at = NULL, updated_at = $2 WHERE id = $1`,
					toUUID(staffUserID), toTimestamptz(params.UpdatedAt)); err != nil {
					return mapWrite(err)
				}
			}
		}
		if params.Title != nil {
			if _, err := tx.Exec(ctx, `UPDATE tp_memberships SET title = $3 WHERE workspace_id = $1 AND user_id = $2`,
				toUUID(workspaceID), toUUID(staffUserID), *params.Title); err != nil {
				return mapWrite(err)
			}
		}

		var (
			uID, wID   pgtype.UUID
			email      string
			fullName   string
			title      string
			role       string
			disabledAt pgtype.Timestamptz
			createdAt  pgtype.Timestamptz
		)
		if err := tx.QueryRow(ctx, `
			SELECT u.id, m.workspace_id, u.email::text, u.full_name, m.title, m.role::text, u.disabled_at, m.created_at
			FROM tp_memberships m
			JOIN tp_users u ON u.id = m.user_id
			WHERE m.workspace_id = $1 AND m.user_id = $2
		`, toUUID(workspaceID), toUUID(staffUserID)).Scan(&uID, &wID, &email, &fullName, &title, &role, &disabledAt, &createdAt); err != nil {
			return mapNotFound(err)
		}
		var dis *time.Time
		if disabledAt.Valid {
			t := disabledAt.Time
			dis = &t
		}
		out = domain.StaffMember{
			ID:          mustID(uID),
			WorkspaceID: mustID(wID),
			Email:       email,
			Name:        fullName,
			Title:       title,
			Role:        domain.Role(role),
			DisabledAt:  dis,
			CreatedAt:   createdAt.Time,
		}
		return nil
	})
	return out, err
}

func (s *Store) DeleteStaff(ctx context.Context, workspaceID, staffUserID id.ID, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1
				FROM tp_memberships m
				JOIN tp_clinics w ON w.id = m.workspace_id
				WHERE m.workspace_id = $1
				  AND m.user_id = $2
				  AND m.role = 'staff'::identity_role
				  AND w.owner_user_id <> $2
			)
		`, toUUID(workspaceID), toUUID(staffUserID)).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errx.ErrNotFound
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tp_sessions SET revoked_at = COALESCE(revoked_at, $2)
			WHERE user_id = $1 AND revoked_at IS NULL
		`, toUUID(staffUserID), toTimestamptz(now)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tp_users WHERE id = $1`, toUUID(staffUserID)); err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) FindByEmail(ctx context.Context, email string) (domain.Account, error) {
	row, err := s.q.IdentityFindAccountByEmail(ctx, email)
	if err != nil {
		return domain.Account{}, mapNotFound(err)
	}
	acc := accountFrom(row)
	if err := s.hydrateUserProfile(ctx, &acc.User); err != nil {
		return domain.Account{}, err
	}
	return acc, nil
}

func (s *Store) hydrateUserProfile(ctx context.Context, user *domain.User) error {
	var googleSub, fullName, avatarURL string
	err := s.pool.QueryRow(ctx, `
		SELECT google_sub, full_name, avatar_url
		FROM tp_users
		WHERE id = $1
	`, toUUID(user.ID)).Scan(&googleSub, &fullName, &avatarURL)
	if err != nil {
		return err
	}
	user.GoogleSub = googleSub
	user.Name = fullName
	user.AvatarURL = avatarURL
	return nil
}

func (s *Store) GetLatestTermsAcceptance(ctx context.Context, userID id.ID) (domain.TermsAcceptance, error) {
	var (
		accID, uid, wid             pgtype.UUID
		version, locale, sha        string
		acceptedIP, userAgent       string
		acceptedAt                  pgtype.Timestamptz
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, terms_version, terms_locale, terms_sha256,
		       accepted_ip, user_agent, accepted_at
		FROM tp_terms_acceptances
		WHERE user_id = $1
		ORDER BY accepted_at DESC
		LIMIT 1
	`, toUUID(userID)).Scan(
		&accID, &uid, &wid, &version, &locale, &sha,
		&acceptedIP, &userAgent, &acceptedAt,
	)
	if err != nil {
		return domain.TermsAcceptance{}, mapNotFound(err)
	}
	return domain.TermsAcceptance{
		ID:          mustID(accID),
		UserID:      mustID(uid),
		WorkspaceID: mustID(wid),
		Version:     version,
		Locale:      locale,
		SHA256:      sha,
		AcceptedIP:  acceptedIP,
		UserAgent:   userAgent,
		AcceptedAt:  acceptedAt.Time,
	}, nil
}

// IsUserDisabled reports whether an admin suspended the user (tp_users.disabled_at).
func (s *Store) IsUserDisabled(ctx context.Context, userID id.ID) (bool, error) {
	var disabled bool
	err := s.pool.QueryRow(ctx,
		`SELECT disabled_at IS NOT NULL FROM tp_users WHERE id = $1`, toUUID(userID),
	).Scan(&disabled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return false, err
	}
	return disabled, nil
}

func (s *Store) GetByRefreshHash(ctx context.Context, hash []byte) (domain.Session, error) {
	row, err := s.q.IdentityGetSessionByRefreshHash(ctx, hash)
	if err != nil {
		return domain.Session{}, mapNotFound(err)
	}
	return sessionFrom(row), nil
}

func (s *Store) WithinTx(ctx context.Context, fn func(context.Context, app.WriteTx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(ctx, &writeTx{q: s.q.WithTx(tx), tx: tx})
	})
}

type writeTx struct {
	q  *dbgen.Queries
	tx pgx.Tx
}

func (t *writeTx) CreateAccount(ctx context.Context, account domain.Account) error {
	err := t.q.IdentityRegisterAccount(ctx, dbgen.IdentityRegisterAccountParams{
		UserID:       toUUID(account.User.ID),
		WorkspaceID:  toUUID(account.Workspace.ID),
		Name:         account.Workspace.Name,
		Email:        account.User.Email,
		PasswordHash: account.User.PasswordHash,
		Role:         dbgen.IdentityRole(account.Role),
	})
	return mapWrite(err)
}

func (t *writeTx) SaveGoogleProfile(ctx context.Context, userID id.ID, googleSub, fullName, avatarURL string) error {
	_, err := t.tx.Exec(ctx, `
		UPDATE tp_users
		SET google_sub = CASE WHEN $2 <> '' THEN $2 ELSE google_sub END,
		    full_name  = CASE WHEN $3 <> '' THEN $3 ELSE full_name END,
		    avatar_url = CASE WHEN $4 <> '' THEN $4 ELSE avatar_url END,
		    updated_at = now()
		WHERE id = $1
	`, toUUID(userID), googleSub, fullName, avatarURL)
	return mapWrite(err)
}

func (t *writeTx) RecordTermsAcceptance(ctx context.Context, acc domain.TermsAcceptance) error {
	_, err := t.tx.Exec(ctx, `
		INSERT INTO tp_terms_acceptances (
			id, user_id, workspace_id, terms_version, terms_locale, terms_sha256,
			accepted_ip, user_agent, accepted_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (user_id, terms_version) DO NOTHING
	`,
		toUUID(acc.ID),
		toUUID(acc.UserID),
		toUUID(acc.WorkspaceID),
		acc.Version,
		acc.Locale,
		acc.SHA256,
		acc.AcceptedIP,
		acc.UserAgent,
		toTimestamptz(acc.AcceptedAt),
	)
	return err
}

func (t *writeTx) SaveSession(ctx context.Context, session domain.Session) error {
	_, err := t.q.IdentitySaveSession(ctx, dbgen.IdentitySaveSessionParams{
		ID:          toUUID(session.ID),
		UserID:      toUUID(session.UserID),
		ClinicID:    toUUID(session.ClinicID),
		Role:        dbgen.IdentityRole(session.Role),
		RefreshHash: session.RefreshHash,
		FamilyID:    toUUID(session.FamilyID),
		ExpiresAt:   toTimestamptz(session.ExpiresAt),
	})
	return mapWrite(err)
}

func (t *writeTx) MarkReused(ctx context.Context, sessionID id.ID, at time.Time) error {
	tag, err := t.tx.Exec(ctx, `
		UPDATE tp_sessions
		SET reused_at = $2
		WHERE id = $1 AND reused_at IS NULL AND revoked_at IS NULL
	`, toUUID(sessionID), toTimestamptz(at))
	if err != nil {
		return mapWrite(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrRefreshReused
	}
	return nil
}

func (t *writeTx) RevokeFamily(ctx context.Context, familyID id.ID, at time.Time) error {
	return mapWrite(t.q.IdentityRevokeFamily(ctx, dbgen.IdentityRevokeFamilyParams{
		FamilyID:  toUUID(familyID),
		RevokedAt: toTimestamptz(at),
	}))
}

func workspaceFromClinic(row dbgen.IdentityGetClinicByIDRow) domain.Workspace {
	return domain.Workspace{
		ID:          mustID(row.ID),
		OwnerUserID: mustID(row.OwnerUserID),
		Name:        row.Name,
		Kind:        domain.Role(row.Kind),
		CreatedAt:   row.CreatedAt.Time,
	}
}

func accountFrom(row dbgen.IdentityAccountRow) domain.Account {
	return domain.Account{
		User: domain.User{
			ID:           mustID(row.UserID),
			Email:        row.Email,
			PasswordHash: row.PasswordHash,
			CreatedAt:    row.UserCreatedAt.Time,
		},
		Workspace: domain.Workspace{
			ID:   mustID(row.WorkspaceID),
			Name: row.WorkspaceName,
			Kind: domain.Role(row.WorkspaceKind),
		},
		Role: domain.Role(row.Role),
	}
}

func sessionFrom(row dbgen.Session) domain.Session {
	var reused, revoked *time.Time
	if row.ReusedAt.Valid {
		t := row.ReusedAt.Time
		reused = &t
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time
		revoked = &t
	}
	return domain.Session{
		ID:          mustID(row.ID),
		UserID:      mustID(row.UserID),
		ClinicID:    mustID(row.ClinicID),
		Role:        domain.Role(row.Role),
		RefreshHash: row.RefreshHash,
		FamilyID:    mustID(row.FamilyID),
		ReusedAt:    reused,
		RevokedAt:   revoked,
		ExpiresAt:   row.ExpiresAt.Time,
		CreatedAt:   row.CreatedAt.Time,
	}
}

func toUUID(v id.ID) pgtype.UUID {
	var u pgtype.UUID
	copy(u.Bytes[:], v.Bytes())
	u.Valid = true
	return u
}

func toTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func mustID(u pgtype.UUID) id.ID {
	if !u.Valid {
		return id.ID{}
	}
	out, err := id.FromBytes(u.Bytes[:])
	if err != nil {
		return id.ID{}
	}
	return out
}

func mapNotFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errx.ErrNotFound
	}
	return err
}

func mapWrite(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		if pgErr.ConstraintName == "" || pgErr.ConstraintName == "users_email_key" || pgErr.ConstraintName == "tp_users_email_key" {
			return errx.New("email_taken", "email already registered", errx.ErrConflict)
		}
		return errx.New("conflict", "duplicate resource", errx.ErrConflict)
	}
	return err
}
