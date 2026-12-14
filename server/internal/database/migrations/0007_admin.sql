-- Admin dashboard (spec 05). Events know their venue's time zone, ticket
-- categories are data named by the admin, and bookings can be listed and
-- searched newest first.
ALTER TABLE events
    ADD COLUMN time_zone  text        NOT NULL DEFAULT 'UTC',
    ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();

-- Category codes were limited to the three fixed tiers. They are now derived
-- from the admin's category names.
ALTER TABLE ticket_inventory DROP CONSTRAINT ticket_inventory_tier_check;
ALTER TABLE ticket_inventory
    ADD CONSTRAINT ticket_inventory_tier_format CHECK (tier ~ '^[A-Z0-9_]{1,32}$'),
    ADD COLUMN display_name text;
UPDATE ticket_inventory SET display_name = CASE tier
    WHEN 'VIP' THEN 'VIP'
    WHEN 'FRONT_ROW' THEN 'Front Row'
    WHEN 'GA' THEN 'General Admission'
    ELSE tier
END;
ALTER TABLE ticket_inventory ALTER COLUMN display_name SET NOT NULL;

CREATE INDEX bookings_created_idx       ON bookings (created_at DESC, id DESC);
CREATE INDEX bookings_event_created_idx ON bookings (event_id, created_at DESC, id DESC);
CREATE INDEX bookings_email_trgm_idx    ON bookings USING gin (lower(customer_email) gin_trgm_ops);
-- Revenue per category on the admin event page.
CREATE INDEX booking_items_event_tier_idx ON booking_items (event_id, tier);
