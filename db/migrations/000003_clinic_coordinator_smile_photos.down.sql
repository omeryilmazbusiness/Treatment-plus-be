ALTER TABLE tp_clinic_settings
    DROP COLUMN IF EXISTS smile_result_image_key,
    DROP COLUMN IF EXISTS coordinator_image_key;
