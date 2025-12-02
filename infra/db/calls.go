package db

import (
	"context"
	"encoding/json"
	"time"

	"go.uber.org/zap"
)

func (p *Postgres) SaveCallStarted(ctx context.Context, call map[string]interface{}) error {
	callID, ok := call["call_id"].(string)
	if !ok || callID == "" {
		p.Logger.Error("call_id missing inside payload", zap.Any("call", call))
	}
	agentID, _ := call["agent_id"].(string)
	callType, _ := call["call_type"].(string)
	startTSFloat, _ := call["start_timestamp"].(float64)
	startTS := time.UnixMilli(int64(startTSFloat))

	q := `
        INSERT INTO calls (call_id, agent_id, call_type, status, start_time, created_at, updated_at)
        VALUES ($1, $2, $3, 'started', $4, NOW(), NOW())
        ON CONFLICT (call_id) DO NOTHING;
    `

	_, err := p.Pool.Exec(ctx, q,
		callID,
		agentID,
		callType,
		startTS,
	)
	return err
}

func (p *Postgres) SaveCallEnded(ctx context.Context, call map[string]interface{}) error {
	callID, _ := call["call_id"].(string)
	endTSFloat, _ := call["end_timestamp"].(float64)
	endTS := time.UnixMilli(int64(endTSFloat))
	duration, _ := call["duration_ms"].(float64)

	// Update calls
	_, err := p.Pool.Exec(ctx, `
        UPDATE calls
        SET status='ended',
            end_time=$2,
            duration_ms=$3,
            updated_at=NOW()
        WHERE call_id=$1;
    `,
		callID,
		endTS,
		int(duration),
	)
	if err != nil {
		return err
	}

	// Insert transcript
	transcriptText, _ := call["transcript"].(string)
	transcriptObj := call["transcript_object"]

	jsonTranscript, _ := json.Marshal(transcriptObj)

	_, err = p.Pool.Exec(ctx, `
        INSERT INTO call_transcripts (
            call_id,
            transcript_text,
            transcript_json,
            recording_url,
            recording_multichannel_url,
            scrubbed_recording_url,
            scrubbed_multichannel_url,
            public_log_url,
            scrubbed_public_log_url
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
    `,
		callID,
		transcriptText,
		jsonTranscript,
		call["recording_url"],
		call["recording_multi_channel_url"],
		call["scrubbed_recording_url"],
		call["scrubbed_recording_multi_channel_url"],
		call["public_log_url"],
		call["scrubbed_public_log_url"],
	)
	return err
}

func (p *Postgres) SaveCallAnalyzed(ctx context.Context, call map[string]interface{}) error {
	callID, _ := call["call_id"].(string)

	analysis, _ := call["call_analysis"].(map[string]interface{})
	scrubbed, _ := call["scrubbed_call_analysis"].(map[string]interface{})

	custom, _ := json.Marshal(analysis["custom_analysis_data"])
	scrubbedJSON, _ := json.Marshal(scrubbed["custom_analysis_data"])

	_, err := p.Pool.Exec(ctx, `
        UPDATE calls SET status='analyzed', updated_at=NOW()
        WHERE call_id = $1
    `,
		callID,
	)
	if err != nil {
		return err
	}

	_, err = p.Pool.Exec(ctx, `
        INSERT INTO call_analysis (
            call_id,
            call_summary,
            user_sentiment,
            call_successful,
            custom_analysis_json,
            scrubbed_analysis_json
        ) VALUES ($1,$2,$3,$4,$5,$6)
    `,
		callID,
		analysis["call_summary"],
		analysis["user_sentiment"],
		analysis["call_successful"],
		custom,
		scrubbedJSON,
	)
	return err
}
