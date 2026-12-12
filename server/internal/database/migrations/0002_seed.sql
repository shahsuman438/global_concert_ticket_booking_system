-- Sample event with all three tiers (prices in integer cents).
INSERT INTO events (id, name, venue, starts_at)
VALUES ('4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10', 'Global Concert 2026', 'Example Arena', '2026-12-31T20:00:00Z')
ON CONFLICT (id) DO NOTHING;

INSERT INTO ticket_inventory (event_id, tier, price_cents, total_quantity, available_quantity)
VALUES
    ('4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10', 'VIP',       10000,  50,  50),
    ('4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10', 'FRONT_ROW',  5000, 100, 100),
    ('4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10', 'GA',         1000, 500, 500)
ON CONFLICT (event_id, tier) DO NOTHING;
