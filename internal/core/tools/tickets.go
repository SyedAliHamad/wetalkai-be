package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
)

// TicketService is the persistence layer (Postgres / Supabase)
type TicketService interface {
	CreateTicket(ctx context.Context, data TicketCreateRequest) (int64, error)
	GetTicket(ctx context.Context, id int64) (*Ticket, error)
	UpdateTicketStatus(ctx context.Context, id int64, status string) error
}

type Ticket struct {
	ID        int64
	UserID    string
	Subject   string
	Message   string
	Status    string
	Metadata  map[string]interface{}
	CreatedAt time.Time
}

type TicketCreateRequest struct {
	UserID   string
	Subject  string
	Message  string
	Metadata map[string]interface{}
}

// TicketTool implements tool actions such as create_ticket, get_ticket, update_ticket
type TicketTool struct {
	Svc    TicketService
	Logger *zap.Logger
}

func NewTicketTool(svc TicketService, logger *zap.Logger) *TicketTool {
	return &TicketTool{Svc: svc, Logger: logger}
}

func (t *TicketTool) Execute(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error) {
	switch action {

	case "create_ticket":
		req := TicketCreateRequest{
			UserID:   getString(payload, "user_id"),
			Subject:  getString(payload, "subject"),
			Metadata: getMap(payload, "metadata"),
		}

		if req.UserID == "" || req.Subject == "" {
			return nil, errors.New("missing required fields")
		}

		id, err := t.Svc.CreateTicket(ctx, req)
		if err != nil {
			t.Logger.Error("failed to create ticket", zap.Error(err))
			return nil, err
		}

		return map[string]interface{}{
			"ticket_id": id,
			"status":    "created",
		}, nil

	case "update_ticket_status":
		id := getInt64(payload, "ticket_id")
		status := getString(payload, "status")
		if id == 0 || status == "" {
			return nil, errors.New("missing ticket ID or status")
		}
		err := t.Svc.UpdateTicketStatus(ctx, id, status)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"ticket_id": id,
			"status":    status,
		}, nil

	case "get_ticket":
		id := getInt64(payload, "ticket_id")
		if id == 0 {
			return nil, errors.New("missing ticket ID")
		}
		ticket, err := t.Svc.GetTicket(ctx, id)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"ticket": ticket,
		}, nil

	default:
		return nil, fmt.Errorf("unknown ticket tool action: %s", action)
	}
}

// Helpers
func getString(m map[string]interface{}, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func getMap(m map[string]interface{}, k string) map[string]interface{} {
	v, _ := m[k].(map[string]interface{})
	return v
}

func getInt64(m map[string]interface{}, k string) int64 {
	switch v := m[k].(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return 0
}
