-- Test data for load checks (spec 02 §5). It adds 10,001 events, so run it on a
-- throwaway database that the API has already migrated, never on a real one:
--
--   psql "$LOAD_DATABASE_URL" -v ON_ERROR_STOP=1 -f scripts/seed_load.sql
--
-- cmd/loadtest refuses to run without the "contended" event created here.

BEGIN;

-- 10,000 events with effectively unlimited stock, one per hour.
INSERT INTO events (id, name, venue, starts_at)
SELECT ('10ad0000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid,
       'Load ' || substr(md5(n::text), 1, 8) || ' Show ' || n,
       'Load Venue ' || (n % 50),
       date_trunc('hour', now()) + interval '2 days' + n * interval '1 hour'
FROM generate_series(1, 10000) AS n;

INSERT INTO ticket_inventory (event_id, tier, display_name, price_cents, total_quantity, available_quantity)
SELECT e.id, t.tier, t.display_name, t.price_cents, 1000000, 1000000
FROM events e
CROSS JOIN (VALUES ('VIP', 'VIP', 10000), ('FRONT_ROW', 'Front Row', 5000), ('GA', 'General Admission', 1000))
    AS t (tier, display_name, price_cents)
WHERE e.id::text LIKE '10ad0000-%';

-- One event with little stock, for the oversell check.
INSERT INTO events (id, name, venue, starts_at)
VALUES ('10adc000-0000-4000-8000-000000000001', 'Contended Event', 'Load Venue', now() + interval '1 day');

INSERT INTO ticket_inventory (event_id, tier, display_name, price_cents, total_quantity, available_quantity)
VALUES ('10adc000-0000-4000-8000-000000000001', 'VIP', 'VIP', 10000, 50, 50),
       ('10adc000-0000-4000-8000-000000000001', 'FRONT_ROW', 'Front Row', 5000, 100, 100),
       ('10adc000-0000-4000-8000-000000000001', 'GA', 'General Admission', 1000, 500, 500);

COMMIT;

ANALYZE events, ticket_inventory;
