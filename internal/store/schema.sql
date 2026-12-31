-- Every webhook delivery is stored once per (provider, event_id).
-- The table doubles as a work queue for the workers (status = 'pending').
CREATE TABLE IF NOT EXISTS webhook_events (
    id              BIGSERIAL   PRIMARY KEY,
    provider        TEXT        NOT NULL,
    event_id        TEXT        NOT NULL,
    event_type      TEXT        NOT NULL,
    payment_id      TEXT        NOT NULL,
    amount          BIGINT      NOT NULL,          -- minor units (cents)
    currency        CHAR(3)     NOT NULL,
    payload         JSONB       NOT NULL,          -- raw body, kept for audit and replays
    status          TEXT        NOT NULL DEFAULT 'pending'
                                CHECK (status IN ('pending', 'done', 'dead')),
    attempts        INT         NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error      TEXT,
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at    TIMESTAMPTZ,
    CONSTRAINT webhook_events_provider_event_uniq UNIQUE (provider, event_id)
);

-- The workers only look for pending events that are due; a partial index
-- keeps that lookup small however many processed events pile up.
CREATE INDEX IF NOT EXISTS webhook_events_due_idx
    ON webhook_events (next_attempt_at, id)
    WHERE status = 'pending';

-- Current state of each payment, built from the events above.
CREATE TABLE IF NOT EXISTS payments (
    provider   TEXT        NOT NULL,
    payment_id TEXT        NOT NULL,
    status     TEXT        NOT NULL,
    amount     BIGINT      NOT NULL,
    currency   CHAR(3)     NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, payment_id)
);
