package admin

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

/*
   This handler provides:
   - GET /admin/call-logs
   - Pagination, filtering, ordering
   - Secure: should be protected by admin middleware (JWT/API key)
*/

// -------------------------------------------------------------------
// Interfaces (injected)
// -------------------------------------------------------------------

type CallLog struct {
	ID         int64                  `json:"id"`
	CallID     string                 `json:"call_id"`
	FromNumber string                 `json:"from_number"`
	ToNumber   string                 `json:"to_number"`
	StartTime  time.Time              `json:"start_time"`
	EndTime    time.Time              `json:"end_time"`
	Duration   int                    `json:"duration"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
}

type CallLogQuery struct {
	Limit   int
	Offset  int
	From    string
	Search  string
	OrderBy string
}

type CallLogService interface {
	// Fetches call logs based on pagination & filters.
	ListCallLogs(ctx context.Context, q CallLogQuery) ([]CallLog, int64, error)
}

type Logger interface {
	Info(msg string, fields ...zap.Field)
	Error(msg string, fields ...zap.Field)
}

// -------------------------------------------------------------------
// Handler
// -------------------------------------------------------------------

type CallLogsHandler struct {
	Svc     CallLogService
	Logger  Logger
	Timeout time.Duration
}

func NewCallLogsHandler(svc CallLogService, logger Logger) *CallLogsHandler {
	return &CallLogsHandler{
		Svc:     svc,
		Logger:  logger,
		Timeout: 3 * time.Second,
	}
}

// -------------------------------------------------------------------
// DTOs
// -------------------------------------------------------------------

type ListCallLogsResponse struct {
	Data       []CallLog `json:"data"`
	TotalCount int64     `json:"total_count"`
	Page       int       `json:"page"`
	Limit      int       `json:"limit"`
}

// -------------------------------------------------------------------
// Handler Function
// -------------------------------------------------------------------

func (h *CallLogsHandler) ListCallLogs(c *fiber.Ctx) error {
	// Pagination defaults
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "20"))
	offset := (page - 1) * limit

	// Filters
	fromNumber := c.Query("from", "")
	search := c.Query("search", "")
	orderBy := c.Query("order", "start_time_desc")

	query := CallLogQuery{
		Limit:   limit,
		Offset:  offset,
		From:    fromNumber,
		Search:  search,
		OrderBy: orderBy,
	}

	// Timeout for service layer
	ctx, cancel := context.WithTimeout(context.Background(), h.Timeout)
	defer cancel()

	logs, count, err := h.Svc.ListCallLogs(ctx, query)
	if err != nil {
		h.Logger.Error("failed to list call logs", zap.Error(err))
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{
			"error": "failed to fetch call logs",
		})
	}

	resp := ListCallLogsResponse{
		Data:       logs,
		TotalCount: count,
		Page:       page,
		Limit:      limit,
	}

	return c.Status(http.StatusOK).JSON(resp)
}
