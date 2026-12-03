-- Update new member welcome allowance from 7 to 3 free credits (no package selected).

UPDATE tp_subscription_plans
SET plan_quota = 3,
    name = 'Ücretsiz Deneme (3 Hak)',
    description = 'Yeni üyelere özel 3 ücretsiz tedavi planı hakkı. Herhangi bir paket seçili değildir.',
    features = '["3 Ücretsiz Tedavi Planı Hakkı", "Kurumsal PDF Kitapçığı", "İnteraktif Web Sunumu için Professional Pakete Yükseltin"]'::jsonb
WHERE id = 'free_trial';

-- Newly registered accounts with 0 plans created get the 3 free trial credits (no package selected).
UPDATE tp_clinic_subscriptions
SET plan_id = 'free_trial',
    status = 'trialing',
    current_period_end = now() + interval '10 years',
    updated_at = now()
WHERE plan_id = 'free_zero' AND plans_created_count = 0;

