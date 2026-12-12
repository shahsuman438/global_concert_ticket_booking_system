CREATE TABLE events (
    id        uuid PRIMARY KEY,
    name      text        NOT NULL,
    venue     text        NOT NULL,
    starts_at timestamptz NOT NULL
);

CREATE TABLE ticket_inventory (
    event_id           uuid    NOT NULL REFERENCES events (id),
    tier               text    NOT NULL CHECK (tier IN ('VIP', 'FRONT_ROW', 'GA')),
    price_cents        integer NOT NULL CHECK (price_cents > 0),
    total_quantity     integer NOT NULL CHECK (total_quantity >= 0),
    available_quantity integer NOT NULL,
    PRIMARY KEY (event_id, tier),
    CHECK (available_quantity >= 0 AND available_quantity <= total_quantity)
);

CREATE TABLE bookings (
    id                uuid        PRIMARY KEY,
    event_id          uuid        NOT NULL,
    tier              text        NOT NULL,
    quantity          integer     NOT NULL CHECK (quantity > 0),
    unit_price_cents  integer     NOT NULL CHECK (unit_price_cents > 0),
    total_price_cents integer     NOT NULL CHECK (total_price_cents > 0),
    status            text        NOT NULL CHECK (status IN ('confirmed', 'payment_failed')),
    mock_user_id      text        NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (event_id, tier) REFERENCES ticket_inventory (event_id, tier)
);

CREATE INDEX bookings_event_tier_idx ON bookings (event_id, tier);

CREATE TABLE idempotency_records (
    mock_user_id    text        NOT NULL,
    idempotency_key text        NOT NULL,
    request_hash    text        NOT NULL,
    booking_id      uuid        REFERENCES bookings (id),
    response_status integer,
    response_body   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (mock_user_id, idempotency_key)
);

CREATE INDEX idempotency_records_created_at_idx ON idempotency_records (created_at);
