package retell

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

// NOTE: This file assumes dependency injection wiring will provide implementations
// for the interfaces below. They are declared here to keep the handler package
// compile-friendly and to document expected behavior.

type RetellService interface {
	// VerifySignature validates the incoming webhook signature, returns nil if valid.
	VerifySignature(ctx context.Context, rawBody []byte, signatureHeader string) error

	// AssembleContext builds the small, token-budgeted context for a caller phone number.
	// It must be fast (cache-first) and suitable for embedding directly into the agent prompt.
	AssembleContext(ctx context.Context, fromNumber string) (map[string]interface{}, error)

	SaveCallStarted(ctx context.Context, payload map[string]interface{}) error
	SaveCallEnded(ctx context.Context, payload map[string]interface{}) error
	SaveCallAnalyzed(ctx context.Context, payload map[string]interface{}) error
}

type ToolService interface {
	// ExecuteSync executes a tool action synchronously and returns a serializable result.
	// Must be fast (sub-500ms) when used in a sync tool-call path.
	ExecuteSync(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error)

	// EnqueueAsync schedules an asynchronous job for later processing (e.g., summarization).
	EnqueueAsync(ctx context.Context, eventName string, payload map[string]interface{}) error
}

type Logger interface {
	Info(msg string, fields ...zap.Field)
	Error(msg string, fields ...zap.Field)
}

// Handler holds dependencies for the Retell webhook endpoints.
type Handler struct {
	RetellSvc RetellService
	ToolSvc   ToolService
	Logger    Logger

	// Configurable timeout for handling events synchronously.
	SyncTimeout time.Duration
}

// NewHandler constructs a new Retell Handler with sensible defaults.
func NewHandler(retell RetellService, toolSvc ToolService, logger Logger) *Handler {
	return &Handler{
		RetellSvc:   retell,
		ToolSvc:     toolSvc,
		Logger:      logger,
		SyncTimeout: 3 * time.Second, // default sync timeout (tune as needed)
	}
}

// webhookPayloadUnstructured is used for initial generic parsing of incoming webhooks.
// We keep it generic because vendors may send different schemas for different events.
type webhookPayloadUnstructured map[string]interface{}

// WebhookHandler handles incoming Retell webhook events.
// Routes: POST /retell/webhook
func (h *Handler) WebhookHandler(c *fiber.Ctx) error {

	log.Println("------------------------webhook handler-----------------------")
	fmt.Println("------------------------webhook handler-----------------------")
	// Read raw body for signature verification and parsing.
	raw := c.Body()
	if len(raw) == 0 {
		// Fall back to reading from Reader for large payloads (defensive)
		bodyBytes, err := ioutil.ReadAll(bytes.NewReader(c.Body()))
		if err != nil {
			h.Logger.Error("failed to read request body", zap.Error(err))
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
		}
		raw = bodyBytes
	}

	// Validate signature header
	signature := c.Get("X-Retell-Signature")
	ctx := c.Context() // fiber's context-as-context; safe for propagation

	// Verify signature; non-fatal verification paths can be toggled by implementation
	if err := h.RetellSvc.VerifySignature(ctx, raw, signature); err != nil {
		h.Logger.Info("webhook signature verification failed", zap.Error(err))
		// Reject with 401 to ensure unverified requests are not processed
		return c.Status(http.StatusUnauthorized).JSON(fiber.Map{"error": "invalid signature"})
	}

	// Parse JSON into map for flexible handling
	var payload webhookPayloadUnstructured
	if err := json.Unmarshal(raw, &payload); err != nil {
		h.Logger.Error("invalid webhook JSON", zap.Error(err))
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "invalid json"})
	}

	// Extract canonical fields with defensive type assertions
	eventName, _ := payload["event"].(string)
	if eventName == "" {
		// Some providers may use "type" or "event_type"; attempt alternatives
		if t, ok := payload["type"].(string); ok {
			eventName = t
		}
	}

	h.Logger.Info("received retell webhook", zap.String("event", eventName))
	log.Println("event", eventName)

	// Route based on event type
	switch eventName {
	case "call_started", "call.start":
		if err := h.RetellSvc.SaveCallStarted(ctx, payload); err != nil {
			h.Logger.Error("DB SAVE FAILED (call_started)", zap.Error(err), zap.Any("payload", payload))
		}
		return h.handleCallStarted(c, payload)

	case "call_ended", "call.end":
		err := h.RetellSvc.SaveCallEnded(ctx, payload)
		if err != nil {
			h.Logger.Error("DB SAVE FAILED (call_ended)", zap.Error(err), zap.Any("payload", payload))
		}
		return c.SendStatus(http.StatusNoContent)

	case "call_analyzed":
		err := h.RetellSvc.SaveCallAnalyzed(ctx, payload)
		if err != nil {
			h.Logger.Error("DB SAVE FAILED (call_Analyzed)", zap.Error(err), zap.Any("payload", payload))
		}
		return c.SendStatus(http.StatusNoContent)
	default:
		// Unknown event: enqueue for analytics, logging, or later handling
		_ = h.ToolSvc.EnqueueAsync(ctx, "event.unknown", payload)
		h.Logger.Info("unknown retell event, enqueued for background processing", zap.String("event", eventName))
		return c.SendStatus(http.StatusNoContent)
	}

}

// callStartedResponse is the object we return to Retell to inject context into the agent.
type callStartedResponse struct {
	Context map[string]interface{} `json:"context"`
}

// handleCallStarted handles call.started: fast path lookup -> assemble context -> respond
func (h *Handler) handleCallStarted(c *fiber.Ctx, rawPayload webhookPayloadUnstructured) error {
	// Extract phone number (defensive)
	from, _ := rawPayload["from_number"].(string)
	if from == "" {
		// Try alt keys
		if caller, ok := rawPayload["from"].(string); ok {
			from = caller
		}
	}
	if from == "" {
		h.Logger.Error("call.started missing from_number")
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "missing from_number"})
	}

	// Use a short deadline for assembling context: must be fast (cache-first)
	ctx, cancel := context.WithTimeout(context.Background(), h.SyncTimeout)
	defer cancel()

	// AssembleContext is expected to be cache-first (Redis), fallback Postgres and vector retrieval.
	ctxPayload, err := h.RetellSvc.AssembleContext(ctx, from)
	if err != nil {
		// If context assembly fails, log and return an empty context rather than breaking the call flow.
		h.Logger.Error("failed to assemble context", zap.Error(err), zap.String("from", from))
		// Respond with an empty context to allow call to continue
		return c.Status(http.StatusOK).JSON(callStartedResponse{Context: map[string]interface{}{}})
	}

	resp := callStartedResponse{Context: ctxPayload}
	return c.Status(http.StatusOK).JSON(resp)
}

// // handleAgentToolCall handles synchronous agent tool-calls coming from Retell (e.g. "create_ticket")
// func (h *Handler) handleAgentToolCall(c *fiber.Ctx, rawPayload webhookPayloadUnstructured) error {
// 	// Extract action / tool name and payload
// 	action, _ := rawPayload["action"].(string)
// 	toolPayload := map[string]interface{}{}

// 	// Some payloads may nest data in "data" or "payload"
// 	if d, ok := rawPayload["data"].(map[string]interface{}); ok {
// 		toolPayload = d
// 	} else if p, ok := rawPayload["payload"].(map[string]interface{}); ok {
// 		toolPayload = p
// 	} else {
// 		// attempt to use entire payload as toolPayload (defensive)
// 		toolPayload = rawPayload
// 	}

// 	if action == "" {
// 		h.Logger.Error("tool_call missing action")
// 		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "missing action"})
// 	}

// 	// Execute synchronously but with a timeout; if it times out, return a pending response.
// 	ctx, cancel := context.WithTimeout(context.Background(), h.SyncTimeout)
// 	defer cancel()

// 	result, err := h.ToolSvc.ExecuteSync(ctx, action, toolPayload)
// 	if err != nil {
// 		// Distinguish between transient/timeout vs permanent error if possible.
// 		if errors.Is(err, context.DeadlineExceeded) {
// 			h.Logger.Info("tool execution timed out, enqueueing async fallback", zap.String("action", action))
// 			// Best-effort enqueue async job so the action still runs later.
// 			_ = h.ToolSvc.EnqueueAsync(c.Context(), action, toolPayload)
// 			// Standard pending response (depends on Retell schema expectations)
// 			return c.Status(http.StatusAccepted).JSON(fiber.Map{"status": "pending", "reason": "tool execution timed out"})
// 		}
// 		h.Logger.Error("tool execution failed", zap.String("action", action), zap.Error(err))
// 		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": "tool execution failed"})
// 	}

// 	// Successful synchronous result — return it directly to Retell.
// 	return c.Status(http.StatusOK).JSON(result)
// }
