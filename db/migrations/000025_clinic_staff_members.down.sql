DROP FUNCTION IF EXISTS identity_find_account_by_user_workspace(uuid, uuid);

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
    LIMIT 1;
$$;

DROP INDEX IF EXISTS memberships_workspace_role_idx;

ALTER TABLE tp_memberships
    DROP COLUMN IF EXISTS created_by,
    DROP COLUMN IF EXISTS title;
