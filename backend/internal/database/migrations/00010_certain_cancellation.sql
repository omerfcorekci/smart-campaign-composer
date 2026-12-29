-- +goose Up
-- "sending" is set right before the first request, so "pending" means that the
-- provider has never heard of the message. "canceling" waits until the provider
-- has said whether the message got through.
ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check
    CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'skipped', 'canceling', 'canceled'));
UPDATE messages SET status = 'sending' WHERE status = 'pending' AND attempts > 0;

-- +goose Down
UPDATE messages SET status = 'pending' WHERE status = 'sending';
UPDATE messages SET status = 'canceled' WHERE status = 'canceling';
ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check
    CHECK (status IN ('pending', 'sent', 'failed', 'skipped', 'canceled'));
