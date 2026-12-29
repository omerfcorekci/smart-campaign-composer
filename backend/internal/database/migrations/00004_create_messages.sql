-- +goose Up
-- Set once, when a person approves. The text cannot change after that.
ALTER TABLE campaigns ADD COLUMN approved_at timestamptz;

-- One row per person and channel, written when the campaign is approved.
CREATE TABLE messages (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    campaign_id     bigint NOT NULL REFERENCES campaigns (id),
    user_id         bigint NOT NULL REFERENCES users (id),
    channel         text NOT NULL CHECK (channel IN ('sms', 'email')),
    -- Phone number or email address, and the text with its variables filled in.
    recipient       text NOT NULL,
    subject         text NOT NULL DEFAULT '',
    body            text NOT NULL,
    status          text NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'sent', 'failed', 'skipped')),
    -- Sent with every attempt, so the provider can recognize a repeat.
    idempotency_key uuid NOT NULL DEFAULT gen_random_uuid(),
    attempts        integer NOT NULL DEFAULT 0,
    provider_id     text,
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (campaign_id, user_id, channel)
);

-- +goose Down
DROP TABLE messages;
ALTER TABLE campaigns DROP COLUMN approved_at;
