package vector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// Qdrant schema:
type Qdrant struct {
	Endpoint string
	APIKey   string
	Client   *http.Client
	Logger   *zap.Logger
}

func NewQdrant(endpoint, apiKey string, logger *zap.Logger) *Qdrant {
	return &Qdrant{
		Endpoint: endpoint,
		APIKey:   apiKey,
		Logger:   logger,
		Client: &http.Client{
			Timeout: 4 * time.Second,
		},
	}
}

// -----------------------------------------------------------------------------
// Search (implements VectorClient.Search)
// -----------------------------------------------------------------------------

func (q *Qdrant) Search(ctx context.Context, userID string, topK int) ([]string, error) {
	payload := map[string]interface{}{
		"filter": map[string]interface{}{
			"must": []map[string]interface{}{
				{
					"key":   "user_id",
					"match": map[string]string{"value": userID},
				},
			},
		},
		"limit": topK,
	}

	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx,
		"POST",
		fmt.Sprintf("%s/collections/memory/points/search", q.Endpoint),
		bytes.NewBuffer(body),
	)
	if err != nil {
		return nil, err
	}

	if q.APIKey != "" {
		req.Header.Set("api-key", q.APIKey)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := q.Client.Do(req)
	if err != nil {
		q.Logger.Error("qdrant search failed", zap.Error(err))
		return nil, err
	}
	defer resp.Body.Close()

	var parsed struct {
		Result []struct {
			Payload map[string]interface{} `json:"payload"`
		} `json:"result"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	var out []string
	for _, r := range parsed.Result {
		if text, ok := r.Payload["text"].(string); ok {
			out = append(out, text)
		}
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// Upsert (implements VectorWriter.Upsert)
// -----------------------------------------------------------------------------

func (q *Qdrant) Upsert(ctx context.Context, userID string, vec []float32, metadata map[string]interface{}) error {
	if metadata == nil {
		metadata = map[string]interface{}{}
	}
	metadata["user_id"] = userID
	metadata["text"] = metadata["text"]

	payload := map[string]interface{}{
		"points": []map[string]interface{}{
			{
				"vector":  vec,
				"payload": metadata,
			},
		},
	}

	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx,
		"PUT",
		fmt.Sprintf("%s/collections/memory/points", q.Endpoint),
		bytes.NewBuffer(body),
	)
	if err != nil {
		return err
	}

	if q.APIKey != "" {
		req.Header.Set("api-key", q.APIKey)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := q.Client.Do(req)
	if err != nil {
		q.Logger.Error("qdrant upsert failed", zap.Error(err))
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("qdrant returned status %d", resp.StatusCode)
	}

	return nil
}
