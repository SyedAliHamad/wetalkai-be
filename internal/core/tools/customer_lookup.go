package tools

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
)

type CustomerService interface {
    GetByPhone(ctx context.Context, phone string) (*CustomerProfile, error)
    GetByID(ctx context.Context, id string) (*CustomerProfile, error)
    GetTickets(ctx context.Context, userID string) ([]Ticket, error)
    GetRecentCalls(ctx context.Context, userID string, limit int) ([]CallLog, error)
}

type CustomerProfile struct {
	UserID   string                 `json:"user_id"`
	Name     string                 `json:"name"`
	Email    string                 `json:"email"`
	Phone    string                 `json:"phone"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

type CallLog struct {
	CallID     string    `json:"call_id"`
	FromNumber string    `json:"from_number"`
	ToNumber   string    `json:"to_number"`
	StartTime  time.Time `json:"start_time"`
	Duration   int       `json:"duration"`
}

type CustomerLookupTool struct {
	Svc    CustomerService
	Logger *zap.Logger
}

func NewCustomerLookupTool(svc CustomerService, logger *zap.Logger) *CustomerLookupTool {
	return &CustomerLookupTool{Svc: svc, Logger: logger}
}

func (t *CustomerLookupTool) Execute(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error) {
	switch action {

	case "lookup_customer":
		phone := getString(payload, "phone")
		if phone == "" {
			return nil, errors.New("missing phone")
		}
		profile, err := t.Svc.GetByPhone(ctx, phone)
		if err != nil {
			t.Logger.Error("customer lookup failed", zap.Error(err))
			return nil, err
		}
		return map[string]interface{}{"customer": profile}, nil

	case "lookup_customer_by_id":
		id := getString(payload, "user_id")
		if id == "" {
			return nil, errors.New("missing user_id")
		}
		profile, err := t.Svc.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"customer": profile}, nil

	case "customer_history":
		id := getString(payload, "user_id")
		if id == "" {
			return nil, errors.New("missing user_id")
		}

		tickets, _ := t.Svc.GetTickets(ctx, id)
		calls, _ := t.Svc.GetRecentCalls(ctx, id, 10)

		return map[string]interface{}{
			"tickets": tickets,
			"calls":   calls,
		}, nil

	default:
		return nil, errors.New("unknown customer tool action")
	}
}
