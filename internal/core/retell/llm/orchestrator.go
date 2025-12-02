package llm

import (
	"context"
	"encoding/json"
	"time"

	"go.uber.org/zap"
)

// This file implements an orchestration layer that:
// 1. Builds a prompt via PromptBuilder
// 2. Calls an LLM client
// 3. Detects "tool calls" from the LLM structured response or heuristics
// 4. Executes tools synchronously or enqueues async work
// 5. Returns final text to be used by Retell or other consumers

// Interfaces for dependencies (to be implemented in infra)
type LLMClient interface {
	// Generate sends a prompt and returns the raw model response (text or structured JSON)
	// Response should include tool call hints if applicable.
	Generate(ctx context.Context, req LLMRequest) (LLMResponse, error)
}

type VectorRetriever interface {
	// Retrieve returns top-k textual memory snippets for a given user id
	Retrieve(ctx context.Context, userID string, topK int) ([]string, error)
}

type ToolExecutor interface {
	// ExecuteSync executes a named action and returns the result map (fast path).
	ExecuteSync(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error)
	// EnqueueAsync enqueues the action for later execution.
	EnqueueAsync(ctx context.Context, action string, payload map[string]interface{}) error
}

// Orchestrator is the core service used by handlers to get LLM-driven replies.
type Orchestrator struct {
	LLM           LLMClient
	Retriever     VectorRetriever
	Tools         ToolExecutor
	PromptBuilder *PromptBuilder
	Logger        *zap.Logger

	// tuneable timeouts
	LLMTimeout   time.Duration
	ToolTimeout  time.Duration
	RetrievalTop int
}

// NewOrchestrator builds an Orchestrator with sane defaults.
func NewOrchestrator(llm LLMClient, r VectorRetriever, t ToolExecutor, pb *PromptBuilder, logger *zap.Logger) *Orchestrator {
	return &Orchestrator{
		LLM:           llm,
		Retriever:     r,
		Tools:         t,
		PromptBuilder: pb,
		Logger:        logger,
		LLMTimeout:    10 * time.Second,
		ToolTimeout:   3 * time.Second,
		RetrievalTop:  5,
	}
}

// SessionContext holds caller-specific context that may be injected into prompts.
type SessionContext struct {
	UserID      string                 `json:"user_id,omitempty"`
	PhoneNumber string                 `json:"phone_number,omitempty"`
	Profile     map[string]interface{} `json:"profile,omitempty"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

// LLMRequest and LLMResponse are provider-agnostic payloads.
// LLMResponse may embed a structured tool call in ResponseJSON.ToolCall (if model was instructed to produce one).
type LLMRequest struct {
	Prompt string `json:"prompt"`
	// optional: max tokens, temperature, stop sequences, etc.
	MaxTokens int `json:"max_tokens,omitempty"`
}

type ToolCall struct {
	Name    string                 `json:"name"`
	Payload map[string]interface{} `json:"payload"`
}

// LLMResponse is intentionally generic and may be implemented by provider adapters.
type LLMResponse struct {
	Text         string `json:"text"`
	ResponseJSON struct {
		// If the LLM is instructed to output a JSON object with a tool_call field,
		// adapter code should populate this accordingly.
		ToolCall *ToolCall `json:"tool_call,omitempty"`
		// additional structured fields are allowed
	} `json:"response_json"`
	// Raw provider output for debugging
	Raw json.RawMessage `json:"raw,omitempty"`
}

// Orchestrate handles the full flow for a single user input and returns the final textual reply.
// If a tool was executed, its result may be interpolated into the final reply if configured.
func (o *Orchestrator) Orchestrate(ctx context.Context, sess SessionContext, userInput string) (string, error) {
	// 1) Retrieve memory (best-effort)
	var memories []string
	if sess.UserID != "" && o.Retriever != nil {
		rctx, cancel := context.WithTimeout(ctx, 1*time.Second)
		defer cancel()
		mem, err := o.Retriever.Retrieve(rctx, sess.UserID, o.RetrievalTop)
		if err != nil {
			// do not fail the whole flow on retrieval errors
			o.Logger.Info("memory retrieval failed, continuing without memory", zap.Error(err), zap.String("user", sess.UserID))
		} else {
			memories = mem
		}
	}

	// 2) Build prompt using PromptBuilder
	prompt := o.PromptBuilder.BuildPrompt(sess, memories, userInput)

	// 3) Call LLM with timeout
	llmCtx, cancel := context.WithTimeout(ctx, o.LLMTimeout)
	defer cancel()

	req := LLMRequest{
		Prompt:    prompt,
		MaxTokens: 512,
	}

	resp, err := o.LLM.Generate(llmCtx, req)
	if err != nil {
		o.Logger.Error("llm generate failed", zap.Error(err))
		return "", err
	}

	// 4) If LLM suggests a tool call, handle it
	if resp.ResponseJSON.ToolCall != nil {
		tc := resp.ResponseJSON.ToolCall
		o.Logger.Info("llm requested tool call", zap.String("tool", tc.Name))

		// Execute sync with a short timeout; if times out, enqueue async and return a pending message.
		toolCtx, tcancel := context.WithTimeout(ctx, o.ToolTimeout)
		defer tcancel()

		result, err := o.Tools.ExecuteSync(toolCtx, tc.Name, tc.Payload)
		if err != nil {
			o.Logger.Info("tool exec sync failed, enqueueing async", zap.Error(err), zap.String("tool", tc.Name))
			// best-effort enqueue
			_ = o.Tools.EnqueueAsync(ctx, tc.Name, tc.Payload)
			return "I'm processing that for you and will update you shortly.", nil
		}

		// Optionally: incorporate result into a follow-up LLM call for a composed response.
		// We'll do a follow-up LLM call that includes the tool result for a natural language reply.
		followUpPrompt := o.PromptBuilder.BuildFollowUpWithToolResult(sess, prompt, resp.Text, tc, result)
		freq := LLMRequest{Prompt: followUpPrompt, MaxTokens: 512}

		finalResp, err := o.LLM.Generate(llmCtx, freq)
		if err != nil {
			o.Logger.Error("llm follow-up failed", zap.Error(err))
			// fallback: return a summarized form of the tool result
			return formatToolResultFallback(result), nil
		}
		return finalResp.Text, nil
	}

	// 5) No tool call — return textual reply directly
	return resp.Text, nil
}

// formatToolResultFallback converts a tool result map to a simple human text if LLM follow-up fails.
func formatToolResultFallback(res map[string]interface{}) string {
	if res == nil {
		return "Action completed."
	}
	// Simple fallback formatting — production systems may use templating.
	b, err := json.Marshal(res)
	if err != nil {
		return "Action completed."
	}
	return "Action result: " + string(b)
}
