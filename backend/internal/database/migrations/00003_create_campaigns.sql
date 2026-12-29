-- +goose Up
CREATE TABLE campaigns (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brief         text NOT NULL,
    -- Validated segment rule. It is validated again whenever it is read.
    rule          jsonb NOT NULL,
    -- Text with variables such as {{first_name}}, or NULL until it is written.
    sms           text,
    email_subject text,
    email_body    text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nulls(sms, email_subject, email_body) IN (0, 3))
);

-- +goose Down
DROP TABLE campaigns;
