CREATE TABLE call_logs (
    id          SERIAL PRIMARY KEY,
    user_id     VARCHAR(64),
    call_id     TEXT,
    from_number TEXT,
    to_number   TEXT,
    start_time  TIMESTAMP NOT NULL,
    end_time    TIMESTAMP,
    duration    INT,
    metadata    JSONB DEFAULT '{}'::jsonb
);

CREATE INDEX idx_call_logs_user_id ON call_logs(user_id);
CREATE INDEX idx_call_logs_start_time ON call_logs(start_time DESC);
