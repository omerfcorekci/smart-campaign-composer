-- +goose Up
ALTER TABLE users ADD COLUMN language text NOT NULL DEFAULT 'tr' CHECK (language IN ('tr', 'en'));

-- One text per language. The first one that was written is the original; the
-- others say the same in another language.
CREATE TABLE campaign_texts (
    campaign_id   bigint NOT NULL REFERENCES campaigns (id),
    language      text NOT NULL CHECK (language IN ('tr', 'en')),
    sms           text NOT NULL,
    email_subject text NOT NULL,
    email_body    text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (campaign_id, language)
);

INSERT INTO campaign_texts (campaign_id, language, sms, email_subject, email_body, created_at, updated_at)
SELECT id, 'tr', sms, email_subject, email_body, created_at, updated_at
FROM campaigns WHERE sms IS NOT NULL;

ALTER TABLE campaigns DROP COLUMN sms, DROP COLUMN email_subject, DROP COLUMN email_body;

-- +goose Down
ALTER TABLE campaigns ADD COLUMN sms text, ADD COLUMN email_subject text, ADD COLUMN email_body text;
UPDATE campaigns c
SET sms = t.sms, email_subject = t.email_subject, email_body = t.email_body
FROM campaign_texts t WHERE t.campaign_id = c.id AND t.language = 'tr';
ALTER TABLE campaigns ADD CHECK (num_nulls(sms, email_subject, email_body) IN (0, 3));
DROP TABLE campaign_texts;
ALTER TABLE users DROP COLUMN language;
