-- Revert Phase 17: rename 'tp_' tables back to their original names.

ALTER TABLE IF EXISTS tp_clinics RENAME TO clinics;
ALTER TABLE IF EXISTS tp_sessions RENAME TO sessions;
ALTER TABLE IF EXISTS tp_users RENAME TO users;
ALTER TABLE IF EXISTS tp_memberships RENAME TO memberships;
ALTER TABLE IF EXISTS tp_identity_account_row RENAME TO identity_account_row;
ALTER TABLE IF EXISTS tp_clinic_settings RENAME TO clinic_settings;
ALTER TABLE IF EXISTS tp_diagnoses RENAME TO diagnoses;
ALTER TABLE IF EXISTS tp_treatments RENAME TO treatments;
ALTER TABLE IF EXISTS tp_price_lists RENAME TO price_lists;
ALTER TABLE IF EXISTS tp_price_items RENAME TO price_items;
ALTER TABLE IF EXISTS tp_patients RENAME TO patients;
ALTER TABLE IF EXISTS tp_plans RENAME TO plans;
ALTER TABLE IF EXISTS tp_plan_visits RENAME TO plan_visits;
ALTER TABLE IF EXISTS tp_plan_items RENAME TO plan_items;
ALTER TABLE IF EXISTS tp_plan_discounts RENAME TO plan_discounts;
ALTER TABLE IF EXISTS tp_media_assets RENAME TO media_assets;
ALTER TABLE IF EXISTS tp_plan_documents RENAME TO plan_documents;
ALTER TABLE IF EXISTS tp_share_links RENAME TO share_links;
ALTER TABLE IF EXISTS tp_share_events RENAME TO share_events;
ALTER TABLE IF EXISTS tp_subscription_plans RENAME TO subscription_plans;
ALTER TABLE IF EXISTS tp_clinic_subscriptions RENAME TO clinic_subscriptions;
ALTER TABLE IF EXISTS tp_demo_requests RENAME TO demo_requests;

-- Restore helper functions to reference original tables

CREATE OR REPLACE FUNCTION identity_register_account(
    p_user_id uuid,
    p_workspace_id uuid,
    p_name text,
    p_email citext,
    p_password_hash text,
    p_role identity_role
)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
BEGIN
    INSERT INTO users (id, email, password_hash)
    VALUES (p_user_id, p_email, p_password_hash);
    INSERT INTO clinics (id, name, owner_user_id, kind)
    VALUES (p_workspace_id, p_name, p_user_id, p_role);
    INSERT INTO memberships (user_id, workspace_id, role)
    VALUES (p_user_id, p_workspace_id, p_role);
END;
$$;

CREATE OR REPLACE FUNCTION identity_find_account_by_email(p_email citext)
RETURNS SETOF identity_account_row
LANGUAGE sql
SECURITY DEFINER
SET search_path = public
SET row_security = off
STABLE
AS $$
    SELECT u.id, u.email, u.password_hash, u.created_at,
           w.id, w.name, w.kind, m.role
    FROM users u
    JOIN memberships m ON m.user_id = u.id
    JOIN clinics w ON w.id = m.workspace_id
    WHERE u.email = p_email
    LIMIT 1;
$$;

CREATE OR REPLACE FUNCTION identity_find_account_by_workspace(p_workspace_id uuid)
RETURNS SETOF identity_account_row
LANGUAGE sql
SECURITY DEFINER
SET search_path = public
SET row_security = off
STABLE
AS $$
    SELECT u.id, u.email, u.password_hash, u.created_at,
           w.id, w.name, w.kind, m.role
    FROM clinics w
    JOIN memberships m ON m.workspace_id = w.id
    JOIN users u ON u.id = m.user_id
    WHERE w.id = p_workspace_id
    LIMIT 1;
$$;

CREATE OR REPLACE FUNCTION identity_get_clinic_by_id(p_id uuid)
RETURNS SETOF clinics
LANGUAGE sql
SECURITY DEFINER
SET search_path = public
SET row_security = off
STABLE
AS $$
    SELECT * FROM clinics WHERE id = p_id;
$$;

CREATE OR REPLACE FUNCTION identity_save_session(
    p_id uuid,
    p_user_id uuid,
    p_clinic_id uuid,
    p_role identity_role,
    p_refresh_hash bytea,
    p_family_id uuid,
    p_expires_at timestamptz
)
RETURNS sessions
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
DECLARE
    rec sessions;
BEGIN
    INSERT INTO sessions (id, user_id, clinic_id, role, refresh_hash, family_id, expires_at)
    VALUES (p_id, p_user_id, p_clinic_id, p_role, p_refresh_hash, p_family_id, p_expires_at)
    RETURNING * INTO rec;
    RETURN rec;
END;
$$;

CREATE OR REPLACE FUNCTION identity_get_session_by_refresh_hash(p_hash bytea)
RETURNS SETOF sessions
LANGUAGE sql
SECURITY DEFINER
SET search_path = public
SET row_security = off
STABLE
AS $$
    SELECT * FROM sessions WHERE refresh_hash = p_hash;
$$;

CREATE OR REPLACE FUNCTION identity_mark_session_reused(p_id uuid, p_at timestamptz)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
BEGIN
    UPDATE sessions
    SET reused_at = p_at
    WHERE id = p_id
      AND reused_at IS NULL;
END;
$$;

CREATE OR REPLACE FUNCTION identity_revoke_family(p_family_id uuid, p_at timestamptz)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
BEGIN
    UPDATE sessions
    SET revoked_at = COALESCE(revoked_at, p_at)
    WHERE family_id = p_family_id
      AND revoked_at IS NULL;
END;
$$;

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
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
DECLARE
    rec share_links;
BEGIN
    SELECT * INTO rec
    FROM share_links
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

    UPDATE share_links AS sl
    SET views_count = sl.views_count + 1,
        last_viewed_at = now(),
        updated_at = now()
    WHERE sl.id = rec.id
    RETURNING * INTO rec;

    UPDATE plans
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

CREATE OR REPLACE FUNCTION share_record_event(
    p_token_hash bytea,
    p_event_id uuid,
    p_kind text,
    p_metadata jsonb
)
RETURNS boolean
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
DECLARE
    v_link_id uuid;
    v_workspace_id uuid;
BEGIN
    SELECT id, workspace_id INTO v_link_id, v_workspace_id
    FROM share_links
    WHERE token_hash = p_token_hash
      AND revoked_at IS NULL
      AND expires_at >= now();

    IF NOT FOUND THEN
        RETURN false;
    END IF;

    INSERT INTO share_events (id, workspace_id, link_id, kind, metadata, created_at)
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
SECURITY DEFINER
SET search_path = public
SET row_security = off
AS $$
DECLARE
    v_link_id uuid;
    v_plan_id uuid;
    v_workspace_id uuid;
BEGIN
    SELECT id, plan_id, workspace_id INTO v_link_id, v_plan_id, v_workspace_id
    FROM share_links
    WHERE token_hash = p_token_hash
      AND revoked_at IS NULL
      AND expires_at >= now();

    IF NOT FOUND THEN
        RETURN false;
    END IF;

    UPDATE share_links
    SET accepted_at = now(),
        accepted_signature = COALESCE(p_signature, ''),
        accepted_ip = COALESCE(p_ip, ''),
        updated_at = now()
    WHERE id = v_link_id;

    UPDATE plans
    SET status = 'accepted',
        updated_at = now()
    WHERE id = v_plan_id;

    INSERT INTO share_events (id, workspace_id, link_id, kind, metadata, created_at)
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

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO treatment_app;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO treatment_app;
