package memory

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// VectorClient abstracts Qdrant/Pinecone API.
type VectorClient interface {
	Search(ctx context.Context, userID string, topK int) ([]string, error)
}

type Retriever struct {
	Client  VectorClient
	Logger  *zap.Logger
	Timeout time.Duration
}

func NewRetriever(client VectorClient, logger *zap.Logger) *Retriever {
	return &Retriever{
		Client:  client,
		Logger:  logger,
		Timeout: 1 * time.Second,
	}
}

func (r *Retriever) Retrieve(ctx context.Context, userID string, topK int) ([]string, error) {
	if userID == "" {
		return nil, nil
	}

	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()

	res, err := r.Client.Search(ctx, userID, topK)
	if err != nil {
		r.Logger.Error("vector memory retrieval failed", zap.Error(err))
		return nil, err
	}

	return res, nil
}
