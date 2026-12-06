-- Security & consistency fixes:
-- 1. Make public share token functions SECURITY DEFINER (as documented in share/app/ports.go)
--    and prevent share_accept_plan from overwriting an already-accepted link.
-- 2. Add missing set_updated_at() trigger on tp_credit_addon_packs.
-- 3. Enforce at most one default price list per workspace via a partial unique index.

ALTER FUNCTION share_resolve_token(bytea) SECURITY DEFINER;
ALTER FUNCTION share_record_event(bytea, uuid, text, jsonb) SECURITY DEFINER;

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

DROP TRIGGER IF EXISTS credit_addon_packs_updated_at ON tp_credit_addon_packs;
CREATE TRIGGER credit_addon_packs_updated_at
    BEFORE UPDATE ON tp_credit_addon_packs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Ensure at most one default price list per workspace before adding the unique index.
WITH ranked AS (
    SELECT id,
           ROW_NUMBER() OVER (PARTITION BY workspace_id ORDER BY updated_at DESC, id DESC) AS rn
    FROM tp_price_lists
    WHERE is_default = true
)
UPDATE tp_price_lists
SET is_default = false
WHERE id IN (SELECT id FROM ranked WHERE rn > 1);

CREATE UNIQUE INDEX IF NOT EXISTS tp_price_lists_one_default_idx
    ON tp_price_lists (workspace_id)
    WHERE is_default = true;
