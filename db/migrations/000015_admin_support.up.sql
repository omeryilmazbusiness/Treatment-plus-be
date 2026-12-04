-- Admin panel support: suspension flag, single root admin, audit log.

ALTER TABLE tp_users
    ADD COLUMN IF NOT EXISTS disabled_at timestamptz,
    ADD COLUMN IF NOT EXISTS is_root_admin boolean NOT NULL DEFAULT false;

-- At most one root (main) admin account.
CREATE UNIQUE INDEX IF NOT EXISTS users_single_root_admin_idx
    ON tp_users (is_root_admin) WHERE is_root_admin;

CREATE TABLE IF NOT EXISTS tp_admin_audit_log (
    id uuid PRIMARY KEY,
    admin_user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    action text NOT NULL,
    target_user_id uuid,
    details jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS admin_audit_created_idx ON tp_admin_audit_log (created_at DESC);
CREATE INDEX IF NOT EXISTS admin_audit_target_idx ON tp_admin_audit_log (target_user_id);

