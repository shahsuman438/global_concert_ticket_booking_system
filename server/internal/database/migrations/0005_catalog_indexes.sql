-- The catalog pages through future events by (starts_at, id) and searches names
-- by substring, which needs a trigram index.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX events_starts_at_id_idx ON events (starts_at, id);
CREATE INDEX events_name_trgm_idx ON events USING gin (lower(name) gin_trgm_ops);
