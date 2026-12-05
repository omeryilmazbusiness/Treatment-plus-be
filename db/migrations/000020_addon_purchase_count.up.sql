ALTER TABLE tp_credit_addon_packs
    ADD COLUMN IF NOT EXISTS purchase_count integer NOT NULL DEFAULT 0;
