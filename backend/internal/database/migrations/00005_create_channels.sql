-- +goose Up
-- Shared state of the rate limit. Every worker reserves its sends here.
CREATE TABLE channels (
    name         text PRIMARY KEY,
    -- The earliest time that nobody has reserved yet.
    next_slot_at timestamptz NOT NULL DEFAULT '-infinity',
    -- Set when the provider answers 429 with Retry-After.
    paused_until timestamptz NOT NULL DEFAULT '-infinity'
);
INSERT INTO channels (name) VALUES ('sms'), ('email');

-- +goose Down
DROP TABLE channels;
