-- Revert new member welcome allowance back to 7 credits.

UPDATE tp_subscription_plans
SET plan_quota = 7,
    name = 'Yeni Üye (7 Ücretsiz Kredi)',
    description = 'Yeni üyelere özel 7 ücretsiz kredi. Sadece PDF oluşturma dahildir.',
    features = '["7 Ücretsiz PDF Tedavi Planı Kredisi", "Kurumsal PDF Kitapçığı", "İnteraktif Web Sunumu için Professional Pakete Yükseltin"]'::jsonb
WHERE id = 'free_trial';
