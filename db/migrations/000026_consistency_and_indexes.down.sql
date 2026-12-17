DROP INDEX IF EXISTS tp_clinics_owner_user_idx;
DROP INDEX IF EXISTS tp_plan_items_visit_idx;
DROP INDEX IF EXISTS tp_price_items_workspace_idx;
DROP INDEX IF EXISTS tp_price_lists_workspace_idx;
DROP INDEX IF EXISTS tp_patients_workspace_idx;

DROP FUNCTION IF EXISTS identity_find_account_by_email(text);

CREATE OR REPLACE FUNCTION identity_find_account_by_email(p_email citext)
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
    WHERE u.email = p_email
    LIMIT 1;
$$;

CREATE OR REPLACE FUNCTION share_accept_plan(
    p_token_hash bytea,
    p_signature text,
    p_ip text
)
RETURNS boolean
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_link_id uuid;
    v_plan_id uuid;
    v_workspace_id uuid;
BEGIN
    SELECT id, plan_id, workspace_id INTO v_link_id, v_plan_id, v_workspace_id
    FROM tp_share_links
    WHERE token_hash = p_token_hash
      AND scope = 'full'
      AND revoked_at IS NULL
      AND accepted_at IS NULL
      AND expires_at >= now()
    FOR UPDATE;

    IF NOT FOUND THEN
        RETURN false;
    END IF;

    UPDATE tp_share_links
    SET accepted_at = now(),
        accepted_signature = COALESCE(p_signature, ''),
        accepted_ip = COALESCE(p_ip, ''),
        updated_at = now()
    WHERE id = v_link_id;

    UPDATE tp_plans
    SET status = 'accepted',
        updated_at = now()
    WHERE id = v_plan_id;

    INSERT INTO tp_share_events (id, workspace_id, link_id, kind, metadata, created_at)
    VALUES (
        gen_random_uuid(),
        v_workspace_id,
        v_link_id,
        'accepted',
        jsonb_build_object('signature', p_signature, 'ip', p_ip),
        now()
    );

    RETURN true;
END;
$$;
