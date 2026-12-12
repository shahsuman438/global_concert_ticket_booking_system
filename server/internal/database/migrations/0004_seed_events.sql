-- 64 sample events for the catalog, dated relative to when this runs. Every
-- 10th is sold out and every 7th has few tickets left.
INSERT INTO events (id, name, venue, starts_at)
SELECT ('5eed0000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid,
       (ARRAY['Neon Harbor', 'The Paper Kites Club', 'Midnight Orchard', 'Solar Tides',
              'Velvet Circuit', 'Northern Echo', 'Glass Lantern Parade', 'Copper Sky'])[1 + (n - 1) % 8]
           || ' Tour ' || (1 + (n - 1) / 8),
       (ARRAY['Example Arena', 'Riverside Hall', 'Summit Stadium', 'Harbour Theatre', 'City Dome'])[1 + (n - 1) % 5],
       date_trunc('hour', now()) + n * interval '2 days'
FROM generate_series(1, 64) AS n
ON CONFLICT (id) DO NOTHING;

INSERT INTO ticket_inventory (event_id, tier, price_cents, total_quantity, available_quantity)
SELECT ('5eed0000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid,
       t.tier,
       t.price_cents,
       t.total,
       CASE
           WHEN n % 10 = 0 THEN 0
           WHEN n % 7 = 0 THEN t.total / 20
           ELSE t.total
       END
FROM generate_series(1, 64) AS n
CROSS JOIN (VALUES ('VIP', 10000, 50), ('FRONT_ROW', 5000, 100), ('GA', 1000, 500))
    AS t (tier, price_cents, total)
ON CONFLICT (event_id, tier) DO NOTHING;
