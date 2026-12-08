-- Support up to 2 clinic staff members per workspace with optional title and creator audit.

ALTER TABLE tp_memberships
    ADD COLUMN IF NOT EXISTS title text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS created_by uuid REFERENCES tp_users (id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS memberships_workspace_role_idx
    ON tp_memberships (workspace_id, role);

-- Prefer owner row when looking up by workspace alone (legacy fallback).
CREATE OR REPLACE FUNCTION identity_find_account_by_workspace(p_workspace_id uuid)
RETURNS SETOF tp_identity_account_row
LANGUAGE sql
SET search_path = public
STABLE
AS $$
    SELECT u.id, u.email, u.password_hash, u.created_at,
           w.id, w.name, w.kind, m.role
    FROM tp_clinics w
    JOIN tp_memberships m ON m.workspace_id = w.id
    JOIN tp_users u ON u.id = m.user_id
    WHERE w.id = p_workspace_id
    ORDER BY (w.owner_user_id = u.id) DESC, m.created_at ASC
    LIMIT 1;
$$;

-- Exact user + workspace account lookup for multi-user workspaces.
CREATE OR REPLACE FUNCTION identity_find_account_by_user_workspace(p_user_id uuid, p_workspace_id uuid)
RETURNS SETOF tp_identity_account_row
LANGUAGE sql
SET search_path = public
STABLE
AS $$
    SELECT u.id, u.email, u.password_hash, u.created_at,
           w.id, w.name, w.kind, m.role
    FROM tp_users u
    JOIN tp_memberships m ON m.user_id = u.id
    JOIN tp_clinics w ON w.id = m.workspace_id
    WHERE u.id = p_user_id
      AND w.id = p_workspace_id
    LIMIT 1;
$$;
