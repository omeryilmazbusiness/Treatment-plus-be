-- Add Google Identity Services (OAuth) profile fields to tp_users.

ALTER TABLE tp_users
    ADD COLUMN IF NOT EXISTS google_sub text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS full_name text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS avatar_url text NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS users_google_sub_idx
    ON tp_users (google_sub) WHERE google_sub <> '';
