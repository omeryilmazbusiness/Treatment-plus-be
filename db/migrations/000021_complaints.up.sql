-- User complaints & feedback reports visible in the admin panel.

CREATE TABLE IF NOT EXISTS tp_complaints (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    category text NOT NULL DEFAULT 'general',
    subject text NOT NULL,
    message text NOT NULL,
    status text NOT NULL DEFAULT 'open',
    admin_note text NOT NULL DEFAULT '',
    resolved_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT complaints_category_check CHECK (category IN ('complaint', 'bug', 'suggestion', 'billing', 'general')),
    CONSTRAINT complaints_status_check CHECK (status IN ('open', 'in_progress', 'resolved', 'closed')),
    CONSTRAINT complaints_subject_len CHECK (char_length(subject) BETWEEN 2 AND 200),
    CONSTRAINT complaints_message_len CHECK (char_length(message) BETWEEN 5 AND 5000)
);

CREATE TRIGGER complaints_set_updated_at
    BEFORE UPDATE ON tp_complaints
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE INDEX IF NOT EXISTS complaints_created_idx ON tp_complaints (created_at DESC);
CREATE INDEX IF NOT EXISTS complaints_user_idx ON tp_complaints (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS complaints_status_idx ON tp_complaints (status, created_at DESC);
