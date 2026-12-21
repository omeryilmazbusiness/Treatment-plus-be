-- A patient may only accept a plan the clinic has locked. While the clinic has
-- reopened a plan to edit it (status 'draft'), its share link still opens but
-- cannot be accepted: the content is unfinished and was never snapshotted.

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

    IF NOT FOUND OR v_plan_status IN ('draft', 'accepted', 'expired') THEN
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
