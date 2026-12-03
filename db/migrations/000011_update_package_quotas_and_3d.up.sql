-- Communication Paket: 30 credits/month + 3D simulation included.
-- Professional Paket: 60 credits/month + 3D simulation + Web presentation included.

UPDATE tp_subscription_plans
SET plan_quota = 30,
    has_3d_viz = true,
    description = 'Kurumsal PDF tedavi planları ve 3D simülasyon. Aylık 30 kredi.'
WHERE id IN ('classic_monthly', 'classic_yearly');

UPDATE tp_subscription_plans
SET plan_quota = 60,
    has_3d_viz = true,
    description = 'Kurumsal PDF, 3D simülasyon ve interaktif web sunumu. Aylık 60 kredi.'
WHERE id IN ('ultimate_monthly', 'ultimate_yearly');
