-- One booking can now cover several tiers: bookings is the header and
-- booking_items holds one line per tier.
CREATE TABLE booking_items (
    booking_id       uuid    NOT NULL REFERENCES bookings (id) ON DELETE CASCADE,
    event_id         uuid    NOT NULL,
    tier             text    NOT NULL,
    quantity         integer NOT NULL CHECK (quantity > 0),
    unit_price_cents integer NOT NULL CHECK (unit_price_cents > 0),
    PRIMARY KEY (booking_id, tier),
    FOREIGN KEY (event_id, tier) REFERENCES ticket_inventory (event_id, tier)
);

INSERT INTO booking_items (booking_id, event_id, tier, quantity, unit_price_cents)
SELECT id, event_id, tier, quantity, unit_price_cents
FROM bookings
WHERE tier IS NOT NULL
ON CONFLICT (booking_id, tier) DO NOTHING;

-- The old columns stay, nullable, so instances still running the previous
-- release can keep inserting. A later release drops them.
ALTER TABLE bookings
    ALTER COLUMN tier DROP NOT NULL,
    ALTER COLUMN quantity DROP NOT NULL,
    ALTER COLUMN unit_price_cents DROP NOT NULL,
    ADD COLUMN customer_email text,
    -- The (event_id, tier) key no longer applies when tier is NULL.
    ADD CONSTRAINT bookings_event_id_fkey FOREIGN KEY (event_id) REFERENCES events (id);
