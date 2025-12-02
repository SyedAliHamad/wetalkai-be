package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/salihamad/ai-agent/internal/core/retell/llm"
)

type OpenAIClient struct {
	APIKey string
	Client *http.Client
	Logger *zap.Logger
	Model  string
}

func NewOpenAI(apiKey string, model string, logger *zap.Logger) *OpenAIClient {
	return &OpenAIClient{
		APIKey: apiKey,
		Model:  model,
		Logger: logger,
		Client: &http.Client{Timeout: 12 * time.Second},
	}
}

// ----------------------------------------------------------------------------
// Generate (implements LLMClient)
// ----------------------------------------------------------------------------

func (o *OpenAIClient) Generate(ctx context.Context, req llm.LLMRequest) (llm.LLMResponse, error) {
	payload := map[string]interface{}{
		"model":      o.Model,
		"max_tokens": req.MaxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": req.Prompt},
		},
		"response_format": map[string]string{
			"type": "json_object",
		},
	}

	b, _ := json.Marshal(payload)

	httpReq, err := http.NewRequestWithContext(ctx,
		"POST",
		"https://api.openai.com/v1/chat/completions",
		bytes.NewBuffer(b),
	)
	if err != nil {
		return llm.LLMResponse{}, err
	}

	httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.Client.Do(httpReq)
	if err != nil {
		return llm.LLMResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return llm.LLMResponse{}, fmt.Errorf("openai returned %d", resp.StatusCode)
	}

	var raw struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return llm.LLMResponse{}, err
	}

	content := raw.Choices[0].Message.Content

	var parsed struct {
		Text     string        `json:"text"`
		ToolCall *llm.ToolCall `json:"tool_call"`
	}

	// Attempt to parse content as JSON object with tool_call
	_ = json.Unmarshal([]byte(content), &parsed)

	return llm.LLMResponse{
		Text: content,
		ResponseJSON: struct {
			ToolCall *llm.ToolCall `json:"tool_call,omitempty"`
		}{
			ToolCall: parsed.ToolCall,
		},
		Raw: []byte(content),
	}, nil
}

// ----------------------------------------------------------------------------
// Embeddings (implements EmbeddingClient)
// ----------------------------------------------------------------------------

func (o *OpenAIClient) Embed(ctx context.Context, text string) ([]float32, error) {
	payload := map[string]interface{}{
		"model": "text-embedding-3-small",
		"input": text,
	}

	b, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx,
		"POST",
		"https://api.openai.com/v1/embeddings",
		bytes.NewBuffer(b),
	)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+o.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var parsed struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	if len(parsed.Data) == 0 {
		return nil, fmt.Errorf("no embedding returned")
	}

	return parsed.Data[0].Embedding, nil
}
