-- Consistency and performance fixes:
-- 1. Align tp_subscription_plans.features JSONB with quota reductions from migration 000011.
-- 2. Make identity_find_account_by_email deterministic (prefer workspace owner, oldest membership).
-- 3. Prevent share_accept_plan from re-accepting an already-accepted or expired plan via another link.
-- 4. Add missing tenant/foreign-key indexes for hot workspace queries.

UPDATE tp_subscription_plans
SET features = replace(features::text, '40+ PDFs per month', '30 PDFs per month')::jsonb
WHERE id IN ('classic_monthly', 'classic_yearly')
  AND features::text LIKE '%40+ PDFs per month%';

UPDATE tp_subscription_plans
SET features = replace(features::text, '80+ PDFs per month', '60 PDFs per month')::jsonb
WHERE id IN ('ultimate_monthly', 'ultimate_yearly')
  AND features::text LIKE '%80+ PDFs per month%';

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
    ORDER BY (w.owner_user_id = u.id) DESC, m.created_at ASC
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
    v_plan_status text;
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

    SELECT status INTO v_plan_status
    FROM tp_plans
    WHERE id = v_plan_id
    FOR UPDATE;

    IF NOT FOUND OR v_plan_status IN ('accepted', 'expired') THEN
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

CREATE INDEX IF NOT EXISTS tp_patients_workspace_idx ON tp_patients (workspace_id);
CREATE INDEX IF NOT EXISTS tp_price_lists_workspace_idx ON tp_price_lists (workspace_id);
CREATE INDEX IF NOT EXISTS tp_price_items_workspace_idx ON tp_price_items (workspace_id);
CREATE INDEX IF NOT EXISTS tp_plan_items_visit_idx ON tp_plan_items (visit_id);
CREATE INDEX IF NOT EXISTS tp_clinics_owner_user_idx ON tp_clinics (owner_user_id);
