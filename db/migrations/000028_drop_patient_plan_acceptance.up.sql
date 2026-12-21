-- Patients no longer accept plans from the shared presentation. Drop the
-- public entry point; the tp_share_links accepted_* columns and the
-- 'accepted' plan status stay so past acceptances remain readable.
DROP FUNCTION IF EXISTS share_accept_plan(bytea, text, text);
