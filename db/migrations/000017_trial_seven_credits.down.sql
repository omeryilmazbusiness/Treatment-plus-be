-- Revert default free trial welcome allowance from 7 back to 3 credits.

UPDATE tp_subscription_plans
SET plan_quota = 3,
    name = 'Ücretsiz Deneme (3 Hak)',
    description = 'Yeni üyelere özel 3 ücretsiz tedavi planı hakkı. Herhangi bir paket seçili değildir.',
    features = '["3 Ücretsiz Tedavi Planı Hakkı", "Kurumsal PDF Kitapçığı", "İnteraktif Web Sunumu için Professional Pakete Yükseltin"]'::jsonb
WHERE id = 'free_trial';
