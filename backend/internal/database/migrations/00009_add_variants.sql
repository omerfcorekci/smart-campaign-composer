-- +goose Up
-- An A/B test has a second text, B, in each language.
ALTER TABLE campaign_texts ADD COLUMN variant text NOT NULL DEFAULT 'A' CHECK (variant IN ('A', 'B'));
ALTER TABLE campaign_texts DROP CONSTRAINT campaign_texts_pkey;
ALTER TABLE campaign_texts ADD PRIMARY KEY (campaign_id, language, variant);

ALTER TABLE messages ADD COLUMN variant text NOT NULL DEFAULT 'A' CHECK (variant IN ('A', 'B'));

-- +goose Down
ALTER TABLE messages DROP COLUMN variant;
DELETE FROM campaign_texts WHERE variant = 'B';
ALTER TABLE campaign_texts DROP CONSTRAINT campaign_texts_pkey;
ALTER TABLE campaign_texts ADD PRIMARY KEY (campaign_id, language);
ALTER TABLE campaign_texts DROP COLUMN variant;
