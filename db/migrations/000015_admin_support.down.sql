DROP TABLE IF EXISTS tp_admin_audit_log;
DROP INDEX IF EXISTS users_single_root_admin_idx;
ALTER TABLE tp_users DROP COLUMN IF EXISTS is_root_admin, DROP COLUMN IF EXISTS disabled_at;
