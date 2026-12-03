-- Update Communication Paket price to $60/month ($600/year with 2 months free).

UPDATE tp_subscription_plans
SET price_cents = 6000
WHERE id = 'classic_monthly';

UPDATE tp_subscription_plans
SET price_cents = 60000
WHERE id = 'classic_yearly';
