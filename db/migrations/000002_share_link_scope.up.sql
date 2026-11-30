-- Add scope column to tp_share_links so PDF links can be restricted to 3D simulation only ('viz_only')
-- without granting access to the full web presentation ('full').

ALTER TABLE tp_share_links
    ADD COLUMN IF NOT EXISTS scope text NOT NULL DEFAULT 'full';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'tp_share_links_scope_check'
    ) THEN
        ALTER TABLE tp_share_links
            ADD CONSTRAINT tp_share_links_scope_check CHECK (scope IN ('full', 'viz_only'));
    END IF;
END $$;

DROP FUNCTION IF EXISTS share_resolve_token(bytea);

CREATE OR REPLACE FUNCTION share_resolve_token(p_token_hash bytea)
RETURNS TABLE (
    link_id uuid,
    workspace_id uuid,
    plan_id uuid,
    scope text,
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
        scope := rec.scope;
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

    IF rec.scope = 'full' THEN
        UPDATE tp_plans
        SET status = 'viewed',
            updated_at = now()
        WHERE id = rec.plan_id AND status IN ('ready', 'sent');
    END IF;

    link_id := rec.id;
    workspace_id := rec.workspace_id;
    plan_id := rec.plan_id;
    scope := rec.scope;
    expires_at := rec.expires_at;
    revoked_at := rec.revoked_at;
    views_count := rec.views_count;
    last_viewed_at := rec.last_viewed_at;
    accepted_at := rec.accepted_at;
    accepted_signature := rec.accepted_signature;
    RETURN NEXT;
END;
$$;

CREATE OR REPLACE FUNCTION share_record_event(
    p_token_hash bytea,
    p_event_id uuid,
    p_kind text,
    p_metadata jsonb
)
RETURNS boolean
LANGUAGE plpgsql
SET search_path = public
AS $$
DECLARE
    v_link_id uuid;
    v_workspace_id uuid;
    v_scope text;
BEGIN
    SELECT id, workspace_id, scope INTO v_link_id, v_workspace_id, v_scope
    FROM tp_share_links
    WHERE token_hash = p_token_hash
      AND revoked_at IS NULL
      AND expires_at >= now();

    IF NOT FOUND THEN
        RETURN false;
    END IF;

    IF v_scope = 'viz_only' AND p_kind <> 'viz_played' THEN
        RETURN false;
    END IF;

    INSERT INTO tp_share_events (id, workspace_id, link_id, kind, metadata, created_at)
    VALUES (p_event_id, v_workspace_id, v_link_id, p_kind, COALESCE(p_metadata, '{}'::jsonb), now());

    RETURN true;
END;
$$;

CREATE OR REPLACE FUNCTION share_accept_plan(
    p_token_hash bytea,
    p_signature text,
    p_ip text
)
RETURNS boolean
LANGUAGE plpgsql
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
      AND expires_at >= now();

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
