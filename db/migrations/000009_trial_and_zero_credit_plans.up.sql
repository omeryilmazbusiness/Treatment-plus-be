-- Add free_zero (0 credits default) and free_trial (7 free credits for new members) plans.
-- Both are classic-tier (PDF only, no web presentation) and is_active = false so they
-- do not appear in the 2 purchasable packages list (Communication & Professional).

INSERT INTO tp_subscription_plans (
    id, tier, name, description, billing_interval, price_cents, currency, plan_quota,
    web_presentation_quota, has_3d_viz, has_patient_portal, has_telemetry,
    has_digital_signature, has_onboarding_session, features, is_active
) VALUES
(
    'free_zero',
    'classic',
    'Ücretsiz',
    'Kredi bulunmuyor. Tedavi planı oluşturmak için Communication veya Professional paket seçin.',
    'year',
    0,
    'USD',
    0,
    0,
    false,
    false,
    false,
    false,
    false,
    '["Paket seçerek kredi ekleyin"]'::jsonb,
    false
),
(
    'free_trial',
    'classic',
    'Yeni Üye (7 Ücretsiz Kredi)',
    'Yeni üyelere özel 7 ücretsiz kredi. Sadece PDF oluşturma dahildir.',
    'year',
    0,
    'USD',
    7,
    0,
    false,
    false,
    false,
    false,
    false,
    '["7 Ücretsiz PDF Tedavi Planı Kredisi", "Kurumsal PDF Kitapçığı", "İnteraktif Web Sunumu için Professional Pakete Yükseltin"]'::jsonb,
    false
)
ON CONFLICT (id) DO NOTHING;

-- Reset previously auto-provisioned ultimate_yearly accounts to 0-credit free_zero
-- so default credit is 0 until a package is selected.
UPDATE tp_clinic_subscriptions
SET plan_id = 'free_zero',
    status = 'active',
    updated_at = now()
WHERE plan_id = 'ultimate_yearly';
