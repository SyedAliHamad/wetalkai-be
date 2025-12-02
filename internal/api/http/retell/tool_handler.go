package retell

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

// ToolHandler exposes explicit tool endpoints for Retell to call directly.
// Route pattern: POST /retell/tool/:action
// This provides more clarity and better auth than generic webhook tool_call routing.

type ToolHandler struct {
	ToolSvc ToolService
	Logger  Logger

	// Per-request timeout for direct tool endpoints
	Timeout time.Duration
}

// NewToolHandler constructs a ToolHandler with sane defaults.
func NewToolHandler(toolSvc ToolService, logger Logger) *ToolHandler {
	return &ToolHandler{
		ToolSvc: toolSvc,
		Logger:  logger,
		Timeout: 3 * time.Second,
	}
}

// toolRequest is the expected body shape for direct tool calls.
type toolRequest struct {
	// Payload contains action-specific parameters.
	Payload map[string]interface{} `json:"payload"`
	// Optional: correlation id to trace calls across systems
	CorrelationID string `json:"correlation_id,omitempty"`
	// Caller metadata (optional)
	Caller map[string]interface{} `json:"caller,omitempty"`
}

// toolResponse is a generic success envelope.
type toolResponse struct {
	Success bool                   `json:"success"`
	Result  map[string]interface{} `json:"result,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

// ToolHTTPHandler handles POST /retell/tool/:action
func (h *ToolHandler) ToolHTTPHandler(c *fiber.Ctx) error {
	action := c.Params("action")
	if action == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "missing action param"})
	}

	// Parse body
	var req toolRequest
	if err := c.BodyParser(&req); err != nil {
		h.Logger.Error("invalid tool request body", zap.Error(err), zap.String("action", action))
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "invalid json"})
	}

	// Optional: basic RBAC/assertion for tool endpoints. In production you should
	// validate an internal API key or JWT here. We'll assume middleware enforces this
	// but add a defensive check if caller metadata is required.
	// e.g., if req.Caller == nil { return 401 ... }

	// Execute synchronously with a timeout. If sync fails due to timeout, respond accepted.
	ctx, cancel := context.WithTimeout(context.Background(), h.Timeout)
	defer cancel()

	result, err := h.ToolSvc.ExecuteSync(ctx, action, req.Payload)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			h.Logger.Info("tool sync timed out; enqueuing async fallback", zap.String("action", action))
			_ = h.ToolSvc.EnqueueAsync(c.Context(), action, req.Payload)
			return c.Status(http.StatusAccepted).JSON(toolResponse{
				Success: false,
				Error:   "execution timed out; queued for async processing",
			})
		}
		h.Logger.Error("tool execution error", zap.Error(err), zap.String("action", action))
		return c.Status(http.StatusInternalServerError).JSON(toolResponse{
			Success: false,
			Error:   "execution failed",
		})
	}

	// Success
	return c.Status(http.StatusOK).JSON(toolResponse{
		Success: true,
		Result:  result,
	})
}
