-- +goose Up
CREATE TABLE user_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    type        text NOT NULL CHECK (type IN ('cart_add', 'purchase')),
    -- Purchase total in Turkish lira.
    amount      numeric(12, 2) CHECK (amount > 0),
    occurred_at timestamptz NOT NULL,
    CHECK ((type = 'purchase') = (amount IS NOT NULL))
);

-- Segment queries look up one user's events of one type in a period.
CREATE INDEX user_events_lookup ON user_events (user_id, type, occurred_at);

-- +goose Down
DROP TABLE user_events;
