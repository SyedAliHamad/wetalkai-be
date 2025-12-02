package workers

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/salihamad/ai-agent/internal/core/memory"

	"go.uber.org/zap"
)

// Queue interface matches RedisStreams
type Queue interface {
	Consume(ctx context.Context, handler func(event string, payload map[string]interface{}) error) error
}

// Ingestor handles long-term memory ingestion.
// ToolExecutor handles async tools.
// Summarizer handles transcripts → summaries (optional).
type (
	Ingestor interface {
		Ingest(ctx context.Context, req memory.IngestRequest) error
	}

	ToolExecutor interface {
		ExecuteSync(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error)
		EnqueueAsync(ctx context.Context, action string, payload map[string]interface{}) error
	}

	Summarizer interface {
		SummarizeTranscript(ctx context.Context, text string) (string, error)
	}
)

// AsyncProcessor is the central async job worker.
type AsyncProcessor struct {
	Queue      Queue
	Ingestor   Ingestor
	Tools      ToolExecutor
	Summarizer Summarizer

	Logger *zap.Logger
}

func NewAsyncProcessor(q Queue, ing Ingestor, tools ToolExecutor, sum Summarizer, logger *zap.Logger) *AsyncProcessor {
	return &AsyncProcessor{
		Queue:      q,
		Ingestor:   ing,
		Tools:      tools,
		Summarizer: sum,
		Logger:     logger,
	}
}

// Start begins processing in a blocking loop.
func (p *AsyncProcessor) Start(ctx context.Context) error {
	p.Logger.Info("async processor worker started")

	return p.Queue.Consume(ctx, func(event string, payload map[string]interface{}) error {
		switch event {

		case "call.ended":
			return p.handleCallEnded(ctx, payload)

		case "tool.async":
			return p.handleAsyncTool(ctx, payload)

		case "memory.ingest":
			return p.handleMemoryIngest(ctx, payload)

		case "transcript.summarize":
			return p.handleTranscriptSummarize(ctx, payload)

		default:
			p.Logger.Warn("unknown async job event", zap.String("event", event))
			return nil
		}
	})
}

// ------------------------------------------------------------
// JOB HANDLERS
// ------------------------------------------------------------

func (p *AsyncProcessor) handleCallEnded(ctx context.Context, payload map[string]interface{}) error {
	p.Logger.Info("processing call.ended")

	// Example logic
	userID, _ := payload["user_id"].(string)
	transcript, _ := payload["transcript"].(string)

	if userID != "" && transcript != "" {
		// Summarize transcript
		summary, err := p.Summarizer.SummarizeTranscript(ctx, transcript)
		if err == nil {
			// Ingest summary into vector memory
			return p.Ingestor.Ingest(ctx, memory.IngestRequest{
				UserID: userID,
				Text:   summary,
				Metadata: map[string]interface{}{
					"type":       "call_summary",
					"transcript": transcript,
				},
			})
		}
	}

	return nil
}

func (p *AsyncProcessor) handleAsyncTool(ctx context.Context, payload map[string]interface{}) error {
	action := getString(payload, "action")
	params := getMap(payload, "payload")

	if action == "" {
		return errors.New("missing action in async tool job")
	}

	p.Logger.Info("executing async tool", zap.String("action", action))

	_, err := p.Tools.ExecuteSync(ctx, action, params)
	return err
}

func (p *AsyncProcessor) handleMemoryIngest(ctx context.Context, payload map[string]interface{}) error {
	var req memory.IngestRequest
	b, _ := json.Marshal(payload)
	_ = json.Unmarshal(b, &req)

	if req.UserID == "" || req.Text == "" {
		return errors.New("invalid memory ingest payload")
	}

	p.Logger.Info("memory ingestion job", zap.String("user_id", req.UserID))
	return p.Ingestor.Ingest(ctx, req)
}

func (p *AsyncProcessor) handleTranscriptSummarize(ctx context.Context, payload map[string]interface{}) error {
	text := getString(payload, "text")
	userID := getString(payload, "user_id")
	if text == "" {
		return nil
	}

	summary, err := p.Summarizer.SummarizeTranscript(ctx, text)
	if err != nil {
		p.Logger.Error("summary failed", zap.Error(err))
		return err
	}

	// push summary into memory
	return p.Ingestor.Ingest(ctx, memory.IngestRequest{
		UserID: userID,
		Text:   summary,
		Metadata: map[string]interface{}{
			"type": "summary",
		},
	})
}

// helpers
func getString(m map[string]interface{}, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func getMap(m map[string]interface{}, k string) map[string]interface{} {
	if v, ok := m[k].(map[string]interface{}); ok {
		return v
	}
	return nil
}
