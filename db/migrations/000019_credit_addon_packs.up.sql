CREATE TABLE IF NOT EXISTS tp_credit_addon_packs (
    id          text PRIMARY KEY,
    label       text NOT NULL,
    description text NOT NULL DEFAULT '',
    credits     integer NOT NULL CHECK (credits > 0),
    price_cents bigint NOT NULL CHECK (price_cents >= 0),
    currency    text NOT NULL DEFAULT 'USD',
    popular     boolean NOT NULL DEFAULT false,
    sort_order  integer NOT NULL DEFAULT 0,
    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

INSERT INTO tp_credit_addon_packs (
    id, label, description, credits, price_cents, currency, popular, sort_order, is_active
) VALUES
    (
        'addon_10',
        '+10 Ek Kredi',
        'Yoğun haftalar için hızlı tek seferlik kredi takviyesi.',
        10,
        3000,
        'USD',
        false,
        10,
        true
    ),
    (
        'addon_30',
        '+30 Ek Kredi',
        'Aylık artışlar için en çok tercih edilen ek kredi paketi.',
        30,
        6000,
        'USD',
        true,
        20,
        true
    ),
    (
        'addon_60',
        '+60 Ek Kredi',
        'Yüksek hacimli dönemler için en avantajlı birim maliyet.',
        60,
        9000,
        'USD',
        false,
        30,
        true
    )
ON CONFLICT (id) DO NOTHING;
