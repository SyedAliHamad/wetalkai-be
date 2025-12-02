CREATE TABLE customers (
    user_id   VARCHAR(64) PRIMARY KEY,
    name      TEXT,
    email     TEXT,
    phone     TEXT UNIQUE,
    metadata  JSONB DEFAULT '{}'::jsonb
);

CREATE TABLE support_tickets (
    id         SERIAL PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    subject    TEXT NOT NULL,
    message    TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'open',
    metadata   JSONB DEFAULT '{}'::jsonb,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);
