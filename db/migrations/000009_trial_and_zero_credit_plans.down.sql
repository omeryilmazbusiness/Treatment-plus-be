-- Revert free_zero / free_trial plans.
UPDATE tp_clinic_subscriptions
SET plan_id = 'ultimate_yearly',
    status = 'active',
    updated_at = now()
WHERE plan_id IN ('free_zero', 'free_trial');

DELETE FROM tp_subscription_plans
WHERE id IN ('free_zero', 'free_trial');
