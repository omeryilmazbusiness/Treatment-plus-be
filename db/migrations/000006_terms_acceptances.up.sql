CREATE TABLE IF NOT EXISTS tp_terms_acceptances (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    terms_version text NOT NULL,
    terms_locale text NOT NULL DEFAULT 'tr',
    terms_sha256 text NOT NULL,
    accepted_ip text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    accepted_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT terms_acceptances_user_version_key UNIQUE (user_id, terms_version),
    CONSTRAINT terms_acceptances_version_len CHECK (char_length(terms_version) BETWEEN 1 AND 32),
    CONSTRAINT terms_acceptances_locale_check CHECK (terms_locale IN ('tr', 'en', 'ar', 'ru')),
    CONSTRAINT terms_acceptances_sha256_len CHECK (char_length(terms_sha256) = 64)
);

CREATE INDEX IF NOT EXISTS terms_acceptances_user_accepted_idx
    ON tp_terms_acceptances (user_id, accepted_at DESC);

CREATE INDEX IF NOT EXISTS terms_acceptances_workspace_idx
    ON tp_terms_acceptances (workspace_id);
