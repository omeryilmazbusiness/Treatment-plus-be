-- Initial schema for treatment-plus-be.
-- Clean single-URL setup (authorization enforced in API layer, binary assets & PDFs stored in S3/Railway Bucket).

-- ---------------------------------------------------------------------------
-- 1. Extensions & Utility Functions
-- ---------------------------------------------------------------------------

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS citext;

CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- 2. Types
-- ---------------------------------------------------------------------------

CREATE TYPE identity_role AS ENUM ('clinic', 'personal');

CREATE TYPE tp_identity_account_row AS (
    user_id uuid,
    email citext,
    password_hash text,
    user_created_at timestamptz,
    workspace_id uuid,
    workspace_name text,
    workspace_kind identity_role,
    role identity_role
);

-- ---------------------------------------------------------------------------
-- 3. Identity (Users, Clinics/Workspaces, Memberships, Sessions)
-- ---------------------------------------------------------------------------

CREATE TABLE tp_users (
    id uuid PRIMARY KEY,
    email citext NOT NULL,
    password_hash text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_key UNIQUE (email),
    CONSTRAINT users_email_len CHECK (char_length(email::text) BETWEEN 3 AND 254),
    CONSTRAINT users_password_hash_len CHECK (char_length(password_hash) >= 20)
);

CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON tp_users
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_clinics (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    owner_user_id uuid NOT NULL REFERENCES tp_users (id),
    kind identity_role NOT NULL DEFAULT 'clinic',
    CONSTRAINT clinics_name_len CHECK (char_length(name) BETWEEN 2 AND 120)
);

CREATE TRIGGER clinics_set_updated_at
    BEFORE UPDATE ON tp_clinics
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_memberships (
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    role identity_role NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, workspace_id)
);

CREATE INDEX memberships_workspace_id_idx ON tp_memberships (workspace_id);

CREATE TABLE tp_sessions (
    id uuid PRIMARY KEY,
    clinic_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    refresh_hash bytea NOT NULL,
    family_id uuid NOT NULL,
    reused_at timestamptz,
    revoked_at timestamptz,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    role identity_role NOT NULL,
    CONSTRAINT sessions_refresh_hash_key UNIQUE (refresh_hash),
    CONSTRAINT sessions_refresh_hash_len CHECK (octet_length(refresh_hash) = 32)
);

CREATE INDEX sessions_clinic_id_idx ON tp_sessions (clinic_id);
CREATE INDEX sessions_family_id_idx ON tp_sessions (family_id);
CREATE INDEX sessions_expires_at_idx ON tp_sessions (expires_at);
CREATE INDEX sessions_user_id_idx ON tp_sessions (user_id);

-- ---------------------------------------------------------------------------
-- 4. Clinic Settings (Brand & Presentation Profile)
-- ---------------------------------------------------------------------------

CREATE TABLE tp_clinic_settings (
    workspace_id uuid PRIMARY KEY REFERENCES tp_clinics (id) ON DELETE CASCADE,
    name text NOT NULL DEFAULT '',
    slogan text NOT NULL DEFAULT '',
    locale text NOT NULL DEFAULT 'tr',
    currency text NOT NULL DEFAULT 'TRY',
    palette text NOT NULL DEFAULT 'navy',
    logo_key text NOT NULL DEFAULT '',
    cover_image_key text NOT NULL DEFAULT '',
    phone text NOT NULL DEFAULT '',
    email text NOT NULL DEFAULT '',
    website text NOT NULL DEFAULT '',
    address text NOT NULL DEFAULT '',
    hours text NOT NULL DEFAULT '',
    map_url text NOT NULL DEFAULT '',
    intro text NOT NULL DEFAULT '',
    legal text NOT NULL DEFAULT '',
    about_image_key text NOT NULL DEFAULT '',
    about_text text NOT NULL DEFAULT '',
    welcome_body text NOT NULL DEFAULT '',
    signer_name text NOT NULL DEFAULT '',
    signer_title text NOT NULL DEFAULT '',
    highlights_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    doctor_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    lab_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    awards_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    hotel_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    team_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    reviews_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    before_after_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    cta_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    template_id text NOT NULL DEFAULT 'klinik-minimal',
    show_motifs boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT clinic_settings_locale_check CHECK (locale IN ('tr', 'en', 'ar', 'ru')),
    CONSTRAINT clinic_settings_currency_check CHECK (currency IN ('TRY', 'EUR', 'USD')),
    CONSTRAINT clinic_settings_palette_check CHECK (palette IN ('navy', 'forest', 'rose', 'slate')),
    CONSTRAINT clinic_settings_template_id_check CHECK (template_id IN (
        'klinik-minimal',
        'modern-geometric',
        'botanical-serenity',
        'liquid-art',
        'noir-gold',
        'royal-gold',
        'classic-ribbon',
        'executive-split',
        'botanical-aesthetic',
        'pediatric-joy',
        'prestige-minimal'
    ))
);

CREATE TRIGGER clinic_settings_set_updated_at
    BEFORE UPDATE ON tp_clinic_settings
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- 5. Catalog (Diagnoses, Treatments, Price Lists & Price Items)
-- ---------------------------------------------------------------------------

CREATE TABLE tp_diagnoses (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    code text NOT NULL,
    name text NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT diagnoses_workspace_code_key UNIQUE (workspace_id, code)
);

CREATE TRIGGER diagnoses_set_updated_at
    BEFORE UPDATE ON tp_diagnoses
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_treatments (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    code text NOT NULL,
    name text NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT treatments_workspace_code_key UNIQUE (workspace_id, code)
);

CREATE TRIGGER treatments_set_updated_at
    BEFORE UPDATE ON tp_treatments
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_price_lists (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    name text NOT NULL,
    currency text NOT NULL DEFAULT 'TRY',
    is_default boolean NOT NULL DEFAULT false,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER price_lists_set_updated_at
    BEFORE UPDATE ON tp_price_lists
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_price_items (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    price_list_id uuid NOT NULL REFERENCES tp_price_lists (id) ON DELETE CASCADE,
    treatment_id uuid NOT NULL REFERENCES tp_treatments (id) ON DELETE CASCADE,
    amount bigint NOT NULL CHECK (amount >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT price_items_list_treatment_key UNIQUE (price_list_id, treatment_id)
);

CREATE TRIGGER price_items_set_updated_at
    BEFORE UPDATE ON tp_price_items
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- 6. Patients & Treatment Plans
-- ---------------------------------------------------------------------------

CREATE TABLE tp_patients (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    name text NOT NULL,
    contact_encrypted text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER patients_set_updated_at
    BEFORE UPDATE ON tp_patients
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_plans (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    patient_id uuid NOT NULL REFERENCES tp_patients (id) ON DELETE RESTRICT,
    title text NOT NULL DEFAULT '',
    kind text NOT NULL DEFAULT 'classic',
    status text NOT NULL DEFAULT 'draft',
    currency text NOT NULL DEFAULT 'TRY',
    palette text NOT NULL DEFAULT 'navy',
    locale text NOT NULL DEFAULT 'tr',
    diagnoses jsonb NOT NULL DEFAULT '[]'::jsonb,
    situation_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    welcome_letter text NOT NULL DEFAULT '',
    video_url text NOT NULL DEFAULT '',
    before_after_case_ids text[] NOT NULL DEFAULT '{}',
    totals_subtotal bigint NOT NULL DEFAULT 0,
    totals_discount bigint NOT NULL DEFAULT 0,
    totals_grand bigint NOT NULL DEFAULT 0,
    snapshot_json jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT plans_kind_check CHECK (kind IN ('classic', 'ultimate', 'both')),
    CONSTRAINT plans_status_check CHECK (status IN ('draft', 'ready', 'sent', 'viewed', 'accepted', 'expired')),
    CONSTRAINT plans_palette_check CHECK (palette IN ('navy', 'forest', 'rose', 'slate')),
    CONSTRAINT plans_locale_check CHECK (locale IN ('tr', 'en', 'ar', 'ru'))
);

CREATE INDEX plans_workspace_created_idx ON tp_plans (workspace_id, created_at DESC);
CREATE INDEX plans_patient_idx ON tp_plans (patient_id);

CREATE TRIGGER plans_set_updated_at
    BEFORE UPDATE ON tp_plans
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_plan_visits (
    id uuid PRIMARY KEY,
    plan_id uuid NOT NULL REFERENCES tp_plans (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    order_num int NOT NULL DEFAULT 0,
    title text NOT NULL DEFAULT '',
    phase_label text NOT NULL DEFAULT '',
    healing_note text NOT NULL DEFAULT '',
    chart_teeth text[] NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_visits_plan_order_idx ON tp_plan_visits (plan_id, order_num);

CREATE TRIGGER plan_visits_set_updated_at
    BEFORE UPDATE ON tp_plan_visits
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_plan_items (
    id uuid PRIMARY KEY,
    plan_id uuid NOT NULL REFERENCES tp_plans (id) ON DELETE CASCADE,
    visit_id uuid REFERENCES tp_plan_visits (id) ON DELETE SET NULL,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    treatment_id uuid REFERENCES tp_treatments (id) ON DELETE SET NULL,
    treatment_name text NOT NULL DEFAULT '',
    tooth_number text,
    teeth text[] NOT NULL DEFAULT '{}',
    description text NOT NULL DEFAULT '',
    animation_code text NOT NULL DEFAULT '',
    quantity int NOT NULL DEFAULT 1 CHECK (quantity > 0),
    unit_price bigint NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    is_package boolean NOT NULL DEFAULT false,
    order_num int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_items_plan_order_idx ON tp_plan_items (plan_id, order_num);

CREATE TRIGGER plan_items_set_updated_at
    BEFORE UPDATE ON tp_plan_items
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_plan_discounts (
    id uuid PRIMARY KEY,
    plan_id uuid NOT NULL REFERENCES tp_plans (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    label text NOT NULL,
    amount bigint NOT NULL DEFAULT 0 CHECK (amount >= 0),
    order_num int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_discounts_plan_order_idx ON tp_plan_discounts (plan_id, order_num);

CREATE TRIGGER plan_discounts_set_updated_at
    BEFORE UPDATE ON tp_plan_discounts
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- 7. Share Links & Patient Telemetry Events
-- ---------------------------------------------------------------------------

CREATE TABLE tp_share_links (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    plan_id uuid NOT NULL REFERENCES tp_plans (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    token_prefix text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    views_count integer NOT NULL DEFAULT 0,
    last_viewed_at timestamptz,
    accepted_at timestamptz,
    accepted_signature text NOT NULL DEFAULT '',
    accepted_ip text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX share_links_workspace_idx ON tp_share_links (workspace_id);
CREATE INDEX share_links_plan_idx ON tp_share_links (plan_id);
CREATE INDEX share_links_token_hash_idx ON tp_share_links (token_hash);

CREATE TRIGGER share_links_set_updated_at
    BEFORE UPDATE ON tp_share_links
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_share_events (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    link_id uuid NOT NULL REFERENCES tp_share_links (id) ON DELETE CASCADE,
    kind text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX share_events_workspace_idx ON tp_share_events (workspace_id, created_at DESC);
CREATE INDEX share_events_link_idx ON tp_share_events (link_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- 8. Subscriptions & Demo Requests
-- ---------------------------------------------------------------------------

CREATE TABLE tp_subscription_plans (
    id text PRIMARY KEY,
    tier text NOT NULL CHECK (tier IN ('classic', 'ultimate', 'enterprise')),
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    billing_interval text NOT NULL CHECK (billing_interval IN ('month', 'year')),
    price_cents bigint NOT NULL,
    currency text NOT NULL DEFAULT 'USD',
    plan_quota integer NOT NULL DEFAULT -1,
    has_3d_viz boolean NOT NULL DEFAULT false,
    has_patient_portal boolean NOT NULL DEFAULT false,
    has_telemetry boolean NOT NULL DEFAULT false,
    has_digital_signature boolean NOT NULL DEFAULT false,
    has_onboarding_session boolean NOT NULL DEFAULT false,
    features jsonb NOT NULL DEFAULT '[]'::jsonb,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO tp_subscription_plans (
    id, tier, name, description, billing_interval, price_cents, currency, plan_quota,
    has_3d_viz, has_patient_portal, has_telemetry, has_digital_signature, has_onboarding_session,
    features
) VALUES
(
    'classic_monthly',
    'classic',
    'Communication (Monthly)',
    'Premium PDF treatment plans for patient communication. 40+ PDFs per month.',
    'month',
    7500,
    'USD',
    40,
    false,
    false,
    false,
    false,
    false,
    '["40+ PDFs per month", "24-Page Premium PDF Presentation", "Clinic Brand & Doctor Bio", "Clinical Findings & Odontogram", "Cost & Procedure Tables", "Extra PDF packs available monthly"]'::jsonb
),
(
    'classic_yearly',
    'classic',
    'Communication (Yearly)',
    'Premium PDF treatment plans for patient communication. 40+ PDFs per month.',
    'year',
    75000,
    'USD',
    40,
    false,
    false,
    false,
    false,
    true,
    '["40+ PDFs per month", "24-Page Premium PDF Presentation", "Clinic Brand & Doctor Bio", "Clinical Findings & Odontogram", "Cost & Procedure Tables", "Extra PDF packs available monthly"]'::jsonb
),
(
    'ultimate_monthly',
    'ultimate',
    'Professional (Monthly)',
    'Everything in Communication plus interactive mobile experience, 3D simulations and analytics. 80+ PDFs per month.',
    'month',
    10000,
    'USD',
    80,
    true,
    true,
    true,
    true,
    false,
    '["80+ PDFs per month", "Everything in Communication", "Interactive Mobile Web Experience (/p/{token})", "3D Dental Simulation Clips", "Personalized Video & Welcome Letter", "Before & After Interactive Slider", "Real-Time Patient Engagement Telemetry", "One-Click Digital Acceptance & Signature", "Direct WhatsApp & Call Hub", "Extra PDF packs available monthly"]'::jsonb
),
(
    'ultimate_yearly',
    'ultimate',
    'Professional (Yearly)',
    'Complete Professional experience billed as 10 months, with a dedicated onboarding session. 80+ PDFs per month.',
    'year',
    100000,
    'USD',
    80,
    true,
    true,
    true,
    true,
    true,
    '["Everything in Professional Monthly", "2 Months Free", "80+ PDFs per month", "2-Hour Dedicated 1-on-1 Onboarding Session", "Custom Template & Pricing List Setup", "VIP Support", "Extra PDF packs available monthly"]'::jsonb
);

CREATE TABLE tp_clinic_subscriptions (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    plan_id text NOT NULL REFERENCES tp_subscription_plans (id),
    status text NOT NULL CHECK (status IN ('trialing', 'active', 'past_due', 'canceled', 'paused')),
    current_period_start timestamptz NOT NULL DEFAULT now(),
    current_period_end timestamptz NOT NULL,
    cancel_at_period_end boolean NOT NULL DEFAULT false,
    canceled_at timestamptz,
    plans_created_count integer NOT NULL DEFAULT 0,
    usage_period_start timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT clinic_subscriptions_workspace_unique UNIQUE (workspace_id)
);

CREATE INDEX clinic_subscriptions_workspace_idx ON tp_clinic_subscriptions (workspace_id);
CREATE INDEX clinic_subscriptions_plan_idx ON tp_clinic_subscriptions (plan_id);

CREATE TRIGGER clinic_subscriptions_set_updated_at
    BEFORE UPDATE ON tp_clinic_subscriptions
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE tp_demo_requests (
    id uuid PRIMARY KEY,
    website_url text NOT NULL,
    clinic_name text NOT NULL DEFAULT '',
    contact_name text NOT NULL DEFAULT '',
    email text NOT NULL DEFAULT '',
    phone text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'contacted', 'completed', 'rejected')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX demo_requests_created_at_idx ON tp_demo_requests (created_at DESC);

-- ---------------------------------------------------------------------------
-- 9. Helper Functions (Identity & Public Share Links)
-- ---------------------------------------------------------------------------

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
SET search_path = public
AS $$
BEGIN
    INSERT INTO tp_users (id, email, password_hash)
    VALUES (p_user_id, p_email, p_password_hash);
    INSERT INTO tp_clinics (id, name, owner_user_id, kind)
    VALUES (p_workspace_id, p_name, p_user_id, p_role);
    INSERT INTO tp_memberships (user_id, workspace_id, role)
    VALUES (p_user_id, p_workspace_id, p_role);
END;
$$;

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

CREATE OR REPLACE FUNCTION identity_get_clinic_by_id(p_id uuid)
RETURNS SETOF tp_clinics
LANGUAGE sql
SET search_path = public
STABLE
AS $$
    SELECT * FROM tp_clinics WHERE id = p_id;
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
RETURNS tp_sessions
LANGUAGE plpgsql
SET search_path = public
AS $$
DECLARE
    rec tp_sessions;
BEGIN
    INSERT INTO tp_sessions (id, user_id, clinic_id, role, refresh_hash, family_id, expires_at)
    VALUES (p_id, p_user_id, p_clinic_id, p_role, p_refresh_hash, p_family_id, p_expires_at)
    RETURNING * INTO rec;
    RETURN rec;
END;
$$;

CREATE OR REPLACE FUNCTION identity_get_session_by_refresh_hash(p_hash bytea)
RETURNS SETOF tp_sessions
LANGUAGE sql
SET search_path = public
STABLE
AS $$
    SELECT * FROM tp_sessions WHERE refresh_hash = p_hash;
$$;

CREATE OR REPLACE FUNCTION identity_mark_session_reused(p_id uuid, p_at timestamptz)
RETURNS void
LANGUAGE plpgsql
SET search_path = public
AS $$
BEGIN
    UPDATE tp_sessions
    SET reused_at = p_at
    WHERE id = p_id
      AND reused_at IS NULL;
END;
$$;

CREATE OR REPLACE FUNCTION identity_revoke_family(p_family_id uuid, p_at timestamptz)
RETURNS void
LANGUAGE plpgsql
SET search_path = public
AS $$
BEGIN
    UPDATE tp_sessions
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
BEGIN
    SELECT id, workspace_id INTO v_link_id, v_workspace_id
    FROM tp_share_links
    WHERE token_hash = p_token_hash
      AND revoked_at IS NULL
      AND expires_at >= now();

    IF NOT FOUND THEN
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

