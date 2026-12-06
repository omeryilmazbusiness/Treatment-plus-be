DROP INDEX IF EXISTS tp_price_lists_one_default_idx;
DROP TRIGGER IF EXISTS credit_addon_packs_updated_at ON tp_credit_addon_packs;

ALTER FUNCTION share_resolve_token(bytea) SECURITY INVOKER;
ALTER FUNCTION share_record_event(bytea, uuid, text, jsonb) SECURITY INVOKER;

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
