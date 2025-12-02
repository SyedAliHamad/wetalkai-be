package workers

import (
	"context"
	"encoding/json"

	"github.com/salihamad/ai-agent/internal/core/memory"
	"go.uber.org/zap"
)

// EmbeddingQueue interface reuses Redis Streams queue
type EmbeddingQueue interface {
	Consume(ctx context.Context, handler func(event string, payload map[string]interface{}) error) error
}

type EmbeddingIngestor interface {
	Ingest(ctx context.Context, req memory.IngestRequest) error
}

type EmbeddingsWorker struct {
	Queue    EmbeddingQueue
	Ingestor EmbeddingIngestor
	Logger   *zap.Logger
}

func NewEmbeddingsWorker(q EmbeddingQueue, ing EmbeddingIngestor, logger *zap.Logger) *EmbeddingsWorker {
	return &EmbeddingsWorker{
		Queue:    q,
		Ingestor: ing,
		Logger:   logger,
	}
}

// Start blocks and processes embedding jobs
func (w *EmbeddingsWorker) Start(ctx context.Context) error {
	w.Logger.Info("embeddings worker started")

	return w.Queue.Consume(ctx, func(event string, payload map[string]interface{}) error {
		if event != "embedding.create" {
			return nil
		}

		var req memory.IngestRequest
		b, _ := json.Marshal(payload)
		_ = json.Unmarshal(b, &req)

		if req.UserID == "" || req.Text == "" {
			w.Logger.Warn("invalid embedding job payload")
			return nil
		}

		// Embedding ingestion
		w.Logger.Info("embedding job", zap.String("user_id", req.UserID))
		return w.Ingestor.Ingest(ctx, req)
	})
}
