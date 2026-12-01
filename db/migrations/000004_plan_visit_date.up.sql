ALTER TABLE tp_plan_visits
    ADD COLUMN IF NOT EXISTS visit_date text NOT NULL DEFAULT '';
