package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"
)

type RetellClient struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
	Logger  *zap.Logger
}

func NewRetellClient(baseURL, apiKey string, logger *zap.Logger) *RetellClient {
	return &RetellClient{
		APIKey:  apiKey,
		BaseURL: baseURL,
		Logger:  logger,
		Client:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (r *RetellClient) Call(ctx context.Context, to string, agentID string) error {
	reqBody, _ := json.Marshal(map[string]string{
		"to":       to,
		"agent_id": agentID,
	})

	req, err := http.NewRequestWithContext(ctx, "POST", r.BaseURL+"/v1/calls", bytes.NewBuffer(reqBody))
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("retell call failed %d", resp.StatusCode)
	}

	return nil
}
