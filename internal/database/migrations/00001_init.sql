-- +goose Up
-- One row per code sent. The row IS the audit trail and the rate-limit
-- counter: limits are counted from it, so there is no second store to drift.
CREATE TABLE verifications (
    id                uuid        PRIMARY KEY,
    phone             text        NOT NULL,
    channel           text        NOT NULL,
    locale            text        NOT NULL DEFAULT '',
    -- HMAC-SHA256(CODE_PEPPER, id || ':' || code), hex. The code itself is
    -- never stored.
    code_hash         text        NOT NULL,
    -- pending: reserved, provider call in flight. sent: the provider accepted
    -- it. send_failed: it did not (does not count against the limits).
    -- verified / superseded (a newer code was sent) / locked (attempts used up).
    status            text        NOT NULL,
    attempts          integer     NOT NULL DEFAULT 0,
    max_attempts      integer     NOT NULL,
    expires_at        timestamptz NOT NULL,
    provider_ref      text,
    -- What the provider answered, with credentials and the code removed.
    provider_response jsonb,
    error             text,
    created_at        timestamptz NOT NULL,
    sent_at           timestamptz,
    verified_at       timestamptz,
    CONSTRAINT verifications_status_check CHECK (status IN
        ('pending', 'sent', 'send_failed', 'verified', 'superseded', 'locked'))
);

CREATE INDEX verifications_phone_created_idx ON verifications (phone, created_at DESC);
CREATE INDEX verifications_created_idx ON verifications (created_at);

-- +goose Down
DROP TABLE verifications;
