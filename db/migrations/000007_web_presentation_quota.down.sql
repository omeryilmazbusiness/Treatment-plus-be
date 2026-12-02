ALTER TABLE tp_plans
    DROP COLUMN IF EXISTS web_quota_charged_at,
    DROP COLUMN IF EXISTS pdf_quota_charged_at;

ALTER TABLE tp_clinic_subscriptions
    DROP COLUMN IF EXISTS web_presentations_created_count;

ALTER TABLE tp_subscription_plans
    DROP COLUMN IF EXISTS web_presentation_quota;
