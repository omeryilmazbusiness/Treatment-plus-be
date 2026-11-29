package pg

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/treatment-plus/treatment-plus-be/internal/output/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/rls"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) GetView(ctx context.Context, clinicID, planID id.ID) (domain.PlanView, error) {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != clinicID.String() {
		return domain.PlanView{}, errx.ErrNotFound
	}
	var view domain.PlanView
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := rls.Apply(ctx, tx); err != nil {
			return err
		}
		var status string
		var payload []byte
		row := tx.QueryRow(ctx, `
			SELECT status, snapshot_json
			FROM tp_plans
			WHERE workspace_id = $1 AND id = $2
		`, toUUID(clinicID), toUUID(planID))
		if err := row.Scan(&status, &payload); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errx.ErrNotFound
			}
			return err
		}
		if status == "draft" || len(payload) == 0 {
			return errx.New("plan_not_ready", "plan must be ready before PDF generate", errx.ErrInvalid)
		}
		view = domain.PlanView{PlanID: planID, ClinicID: clinicID, Payload: payload}
		return nil
	})
	return view, err
}

func toUUID(v id.ID) pgtype.UUID {
	var u pgtype.UUID
	_ = u.Scan(v.UUIDString())
	return u
}
