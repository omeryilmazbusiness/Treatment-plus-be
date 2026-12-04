-- Update default free trial welcome allowance from 3 to 7 credits.

UPDATE tp_subscription_plans
SET plan_quota = 7,
    name = 'Ücretsiz Deneme (7 Hak)',
    description = 'Yeni üyelere özel 7 ücretsiz tedavi planı hakkı. Herhangi bir paket seçili değildir.',
    features = '["7 Ücretsiz Tedavi Planı Hakkı", "Kurumsal PDF Kitapçığı", "İnteraktif Web Sunumu için Professional Pakete Yükseltin"]'::jsonb
WHERE id = 'free_trial';
