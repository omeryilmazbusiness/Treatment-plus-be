-- Tear down initial schema.

DROP FUNCTION IF EXISTS share_accept_plan(bytea, text, text);
DROP FUNCTION IF EXISTS share_record_event(bytea, uuid, text, jsonb);
DROP FUNCTION IF EXISTS share_resolve_token(bytea);
DROP FUNCTION IF EXISTS identity_revoke_family(uuid, timestamptz);
DROP FUNCTION IF EXISTS identity_mark_session_reused(uuid, timestamptz);
DROP FUNCTION IF EXISTS identity_get_session_by_refresh_hash(bytea);
DROP FUNCTION IF EXISTS identity_save_session(uuid, uuid, uuid, identity_role, bytea, uuid, timestamptz);
DROP FUNCTION IF EXISTS identity_get_clinic_by_id(uuid);
DROP FUNCTION IF EXISTS identity_find_account_by_workspace(uuid);
DROP FUNCTION IF EXISTS identity_find_account_by_email(citext);
DROP FUNCTION IF EXISTS identity_register_account(uuid, uuid, text, citext, text, identity_role);

DROP TABLE IF EXISTS tp_demo_requests;
DROP TABLE IF EXISTS tp_clinic_subscriptions;
DROP TABLE IF EXISTS tp_subscription_plans;
DROP TABLE IF EXISTS tp_share_events;
DROP TABLE IF EXISTS tp_share_links;
DROP TABLE IF EXISTS tp_plan_discounts;
DROP TABLE IF EXISTS tp_plan_items;
DROP TABLE IF EXISTS tp_plan_visits;
DROP TABLE IF EXISTS tp_plans;
DROP TABLE IF EXISTS tp_patients;
DROP TABLE IF EXISTS tp_price_items;
DROP TABLE IF EXISTS tp_price_lists;
DROP TABLE IF EXISTS tp_treatments;
DROP TABLE IF EXISTS tp_diagnoses;
DROP TABLE IF EXISTS tp_clinic_settings;
DROP TABLE IF EXISTS tp_sessions;
DROP TABLE IF EXISTS tp_memberships;
DROP TABLE IF EXISTS tp_clinics;
DROP TABLE IF EXISTS tp_users;

DROP TYPE IF EXISTS tp_identity_account_row;
DROP TYPE IF EXISTS identity_role;

DROP FUNCTION IF EXISTS set_updated_at();

