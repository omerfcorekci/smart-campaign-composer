-- +goose Up
-- When to send. NULL means right after the approval.
ALTER TABLE campaigns ADD COLUMN send_at timestamptz;
ALTER TABLE campaigns ADD COLUMN canceled_at timestamptz;

ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check
    CHECK (status IN ('pending', 'sent', 'failed', 'skipped', 'canceled'));

-- +goose Down
UPDATE messages SET status = 'skipped' WHERE status = 'canceled';
ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check
    CHECK (status IN ('pending', 'sent', 'failed', 'skipped'));
ALTER TABLE campaigns DROP COLUMN canceled_at;
ALTER TABLE campaigns DROP COLUMN send_at;
