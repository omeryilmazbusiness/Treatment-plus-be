-- Global platform-level key/value settings (e.g. sales WhatsApp contact number).

CREATE TABLE IF NOT EXISTS tp_platform_settings (
    key text PRIMARY KEY,
    value text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

DROP TRIGGER IF EXISTS platform_settings_updated_at ON tp_platform_settings;
CREATE TRIGGER platform_settings_updated_at
    BEFORE UPDATE ON tp_platform_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO tp_platform_settings (key, value)
VALUES ('sales_whatsapp_number', '')
ON CONFLICT (key) DO NOTHING;
