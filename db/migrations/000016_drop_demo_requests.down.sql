CREATE TABLE IF NOT EXISTS tp_demo_requests (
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

CREATE INDEX IF NOT EXISTS demo_requests_created_at_idx ON tp_demo_requests (created_at DESC);
