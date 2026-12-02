-- Add monthly web presentation quota & usage tracking, plus per-plan quota charge timestamps.

ALTER TABLE tp_subscription_plans
    ADD COLUMN IF NOT EXISTS web_presentation_quota integer NOT NULL DEFAULT 0;

UPDATE tp_subscription_plans
SET web_presentation_quota = 20
WHERE tier = 'ultimate';

UPDATE tp_subscription_plans
SET web_presentation_quota = -1
WHERE tier = 'enterprise';

ALTER TABLE tp_clinic_subscriptions
    ADD COLUMN IF NOT EXISTS web_presentations_created_count integer NOT NULL DEFAULT 0;

ALTER TABLE tp_plans
    ADD COLUMN IF NOT EXISTS pdf_quota_charged_at timestamptz,
    ADD COLUMN IF NOT EXISTS web_quota_charged_at timestamptz;

-- Backfill already-locked plans so unlocking and re-locking them does not double-charge PDF quota.
UPDATE tp_plans
SET pdf_quota_charged_at = updated_at
WHERE status <> 'draft' AND pdf_quota_charged_at IS NULL;

-- Backfill plans that already have a full web presentation link so re-sharing does not double-charge.
UPDATE tp_plans p
SET web_quota_charged_at = sub.first_shared_at
FROM (
    SELECT plan_id, MIN(created_at) AS first_shared_at
    FROM tp_share_links
    WHERE scope = 'full'
    GROUP BY plan_id
) sub
WHERE p.id = sub.plan_id AND p.web_quota_charged_at IS NULL;
