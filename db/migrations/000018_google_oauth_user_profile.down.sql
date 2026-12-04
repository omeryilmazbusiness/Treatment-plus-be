DROP INDEX IF EXISTS users_google_sub_idx;

ALTER TABLE tp_users
    DROP COLUMN IF EXISTS avatar_url,
    DROP COLUMN IF EXISTS full_name,
    DROP COLUMN IF EXISTS google_sub;
