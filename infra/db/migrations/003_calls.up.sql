CREATE TABLE IF NOT EXISTS calls (
    id BIGSERIAL PRIMARY KEY,
    call_id TEXT UNIQUE NOT NULL,          -- retell call_id
    user_id TEXT,                          -- nullable
    agent_id TEXT,
    call_type TEXT,
    status TEXT NOT NULL DEFAULT 'started', -- started | ended | analyzed
    start_time TIMESTAMPTZ,
    end_time TIMESTAMPTZ,
    duration_ms BIGINT,
    disconnection_reason TEXT,
    
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_calls_call_id ON calls(call_id);


CREATE TABLE IF NOT EXISTS call_transcripts (
    id BIGSERIAL PRIMARY KEY,
    call_id TEXT NOT NULL REFERENCES calls(call_id) ON DELETE CASCADE,

    transcript_text TEXT,
    transcript_json JSONB,

    recording_url TEXT,
    recording_multichannel_url TEXT,
    scrubbed_recording_url TEXT,
    scrubbed_multichannel_url TEXT,

    public_log_url TEXT,
    scrubbed_public_log_url TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_call_transcripts_call_id
    ON call_transcripts(call_id);


CREATE TABLE IF NOT EXISTS call_analysis (
    id BIGSERIAL PRIMARY KEY,
    call_id TEXT NOT NULL REFERENCES calls(call_id) ON DELETE CASCADE,

    call_summary TEXT,
    user_sentiment TEXT,
    call_successful BOOLEAN,
    custom_analysis_json JSONB,
    scrubbed_analysis_json JSONB,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_call_analysis_call_id 
    ON call_analysis(call_id);
