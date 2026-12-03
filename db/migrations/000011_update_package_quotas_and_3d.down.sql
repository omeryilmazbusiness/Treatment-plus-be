-- Revert package quotas back to 40 and 80.

UPDATE tp_subscription_plans
SET plan_quota = 40,
    has_3d_viz = false
WHERE id IN ('classic_monthly', 'classic_yearly');

UPDATE tp_subscription_plans
SET plan_quota = 80,
    has_3d_viz = true
WHERE id IN ('ultimate_monthly', 'ultimate_yearly');
