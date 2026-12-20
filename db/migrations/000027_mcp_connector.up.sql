-- MCP connector (OAuth 2.1 + Streamable HTTP). Tokens are opaque and stored only as SHA-256 hashes.
-- Nothing here can grant credits: these tables hold clients, one-time codes, tokens and an audit trail.

CREATE TABLE tp_mcp_clients (
    client_id text PRIMARY KEY,
    name text NOT NULL,
    redirect_uris text[] NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT mcp_clients_name_len CHECK (char_length(name) BETWEEN 1 AND 100),
    CONSTRAINT mcp_clients_redirects CHECK (cardinality(redirect_uris) BETWEEN 1 AND 5)
);

CREATE TABLE tp_mcp_auth_codes (
    code_hash bytea PRIMARY KEY,
    client_id text NOT NULL REFERENCES tp_mcp_clients (client_id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    clinic_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    redirect_uri text NOT NULL,
    code_challenge text NOT NULL,
    resource text NOT NULL,
    scopes text[] NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT mcp_codes_hash_len CHECK (octet_length(code_hash) = 32)
);
CREATE INDEX mcp_auth_codes_expires_idx ON tp_mcp_auth_codes (expires_at);

CREATE TABLE tp_mcp_tokens (
    id uuid PRIMARY KEY,
    family_id uuid NOT NULL,
    client_id text NOT NULL REFERENCES tp_mcp_clients (client_id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    clinic_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    resource text NOT NULL,
    scopes text[] NOT NULL,
    access_hash bytea NOT NULL,
    refresh_hash bytea NOT NULL,
    access_expires_at timestamptz NOT NULL,
    refresh_expires_at timestamptz NOT NULL,
    refresh_used_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT mcp_tokens_access_key UNIQUE (access_hash),
    CONSTRAINT mcp_tokens_refresh_key UNIQUE (refresh_hash),
    CONSTRAINT mcp_tokens_access_len CHECK (octet_length(access_hash) = 32),
    CONSTRAINT mcp_tokens_refresh_len CHECK (octet_length(refresh_hash) = 32)
);
CREATE INDEX mcp_tokens_family_idx ON tp_mcp_tokens (family_id);
CREATE INDEX mcp_tokens_user_idx ON tp_mcp_tokens (user_id);
CREATE INDEX mcp_tokens_clinic_idx ON tp_mcp_tokens (clinic_id);

-- Audit of every tool call (no patient data, only tool name and outcome). Also backs daily caps.
CREATE TABLE tp_mcp_audit (
    id uuid PRIMARY KEY,
    clinic_id uuid NOT NULL REFERENCES tp_clinics (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES tp_users (id) ON DELETE CASCADE,
    client_id text NOT NULL,
    token_id uuid NOT NULL,
    tool text NOT NULL,
    ok boolean NOT NULL,
    error_code text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mcp_audit_clinic_tool_idx ON tp_mcp_audit (clinic_id, tool, created_at DESC);
