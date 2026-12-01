ALTER TABLE tp_clinic_settings
    ADD COLUMN IF NOT EXISTS coordinator_image_key text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS smile_result_image_key text NOT NULL DEFAULT '';
