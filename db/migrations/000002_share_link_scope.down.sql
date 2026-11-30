DROP FUNCTION IF EXISTS share_resolve_token(bytea);

CREATE OR REPLACE FUNCTION share_resolve_token(p_token_hash bytea)
RETURNS TABLE (
    link_id uuid,
    workspace_id uuid,
    plan_id uuid,
    expires_at timestamptz,
    revoked_at timestamptz,
    views_count integer,
    last_viewed_at timestamptz,
    accepted_at timestamptz,
    accepted_signature text
)
LANGUAGE plpgsql
SET search_path = public
AS $$
DECLARE
    rec tp_share_links;
BEGIN
    SELECT * INTO rec
    FROM tp_share_links
    WHERE token_hash = p_token_hash;

    IF NOT FOUND THEN
        RETURN;
    END IF;

    IF rec.revoked_at IS NOT NULL OR rec.expires_at < now() THEN
        link_id := rec.id;
        workspace_id := rec.workspace_id;
        plan_id := rec.plan_id;
        expires_at := rec.expires_at;
        revoked_at := rec.revoked_at;
        views_count := rec.views_count;
        last_viewed_at := rec.last_viewed_at;
        accepted_at := rec.accepted_at;
        accepted_signature := rec.accepted_signature;
        RETURN NEXT;
        RETURN;
    END IF;

    UPDATE tp_share_links AS sl
    SET views_count = sl.views_count + 1,
        last_viewed_at = now(),
        updated_at = now()
    WHERE sl.id = rec.id
    RETURNING * INTO rec;

    UPDATE tp_plans
    SET status = 'viewed',
        updated_at = now()
    WHERE id = rec.plan_id AND status IN ('ready', 'sent');

    link_id := rec.id;
    workspace_id := rec.workspace_id;
    plan_id := rec.plan_id;
    expires_at := rec.expires_at;
    revoked_at := rec.revoked_at;
    views_count := rec.views_count;
    last_viewed_at := rec.last_viewed_at;
    accepted_at := rec.accepted_at;
    accepted_signature := rec.accepted_signature;
    RETURN NEXT;
END;
$$;

ALTER TABLE tp_share_links DROP CONSTRAINT IF EXISTS tp_share_links_scope_check;
ALTER TABLE tp_share_links DROP COLUMN IF EXISTS scope;
