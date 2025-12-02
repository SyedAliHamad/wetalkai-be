package memory

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
)

// EmbeddingClient creates embeddings from text (OpenAI, etc.)
type EmbeddingClient interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}

// VectorWriter stores embeddings into Qdrant/Pinecone.
type VectorWriter interface {
	Upsert(ctx context.Context, userID string, vector []float32, metadata map[string]interface{}) error
}

type IngestRequest struct {
	UserID   string
	Text     string
	Metadata map[string]interface{}
}

type Ingestor struct {
	Embedder EmbeddingClient
	Writer   VectorWriter
	Logger   *zap.Logger
	Timeout  time.Duration
}

func NewIngestor(embedder EmbeddingClient, writer VectorWriter, logger *zap.Logger) *Ingestor {
	return &Ingestor{
		Embedder: embedder,
		Writer:   writer,
		Logger:   logger,
		Timeout:  3 * time.Second,
	}
}

// Ingest processes a single memory-writing event (async worker will call this)
func (i *Ingestor) Ingest(ctx context.Context, req IngestRequest) error {
	if req.UserID == "" || req.Text == "" {
		return errors.New("invalid ingest request")
	}

	ctx, cancel := context.WithTimeout(ctx, i.Timeout)
	defer cancel()

	// Step 1 → embedding
	vec, err := i.Embedder.Embed(ctx, req.Text)
	if err != nil {
		i.Logger.Error("embedding creation failed", zap.Error(err))
		return err
	}

	// Step 2 → write to vector DB
	err = i.Writer.Upsert(ctx, req.UserID, vec, req.Metadata)
	if err != nil {
		i.Logger.Error("vector upsert failed", zap.Error(err))
		return err
	}

	return nil
}
