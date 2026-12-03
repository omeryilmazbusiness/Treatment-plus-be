-- Monthly one-time add-on plan credits (reset when the monthly usage window rolls over or plan changes).

ALTER TABLE tp_clinic_subscriptions
    ADD COLUMN IF NOT EXISTS bonus_plan_quota integer NOT NULL DEFAULT 0;
