UPDATE tp_subscription_plans
SET price_cents = 7500
WHERE id = 'classic_monthly';

UPDATE tp_subscription_plans
SET price_cents = 75000
WHERE id = 'classic_yearly';
