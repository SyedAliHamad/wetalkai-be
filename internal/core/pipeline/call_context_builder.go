package pipeline

import (
	"context"
	"time"

	"github.com/salihamad/ai-agent/internal/core/tools"
	"go.uber.org/zap"
)

// Dependencies
type ProfileService interface {
	GetByPhone(ctx context.Context, phone string) (map[string]interface{}, error)
}

type TicketHistoryService interface {
	GetTickets(ctx context.Context, userID string) ([]map[string]interface{}, error)
}

type CallHistoryService interface {
	GetRecentCalls(ctx context.Context, userID string, limit int) ([]tools.CallLog, error)
}

type MemoryRetriever interface {
	Retrieve(ctx context.Context, userID string, topK int) ([]string, error)
}

type CallContextBuilder struct {
	Profiles ProfileService
	Tickets  TicketHistoryService
	Calls    CallHistoryService
	Memory   MemoryRetriever
	Logger   *zap.Logger

	Timeout time.Duration
	TopK    int
}

func NewCallContextBuilder(
	p ProfileService,
	t TicketHistoryService,
	c CallHistoryService,
	m MemoryRetriever,
	l *zap.Logger,
) *CallContextBuilder {

	return &CallContextBuilder{
		Profiles: p,
		Tickets:  t,
		Calls:    c,
		Memory:   m,
		Logger:   l,
		Timeout:  2 * time.Second,
		TopK:     5,
	}
}

func (b *CallContextBuilder) Build(ctx context.Context, phone string) (map[string]interface{}, error) {
	ctx, cancel := context.WithTimeout(ctx, b.Timeout)
	defer cancel()

	contextData := map[string]interface{}{
		"phone": phone,
	}

	// 1. Customer profile
	profile, err := b.Profiles.GetByPhone(ctx, phone)
	if err != nil {
		b.Logger.Warn("profile lookup failed", zap.Error(err), zap.String("phone", phone))
	} else {
		contextData["profile"] = profile
	}

	userID := ""
	if profile != nil {
		if id, ok := profile["user_id"].(string); ok {
			userID = id
		}
	}

	if userID == "" {
		return contextData, nil
	}

	// 2. Tickets
	tickets, err := b.Tickets.GetTickets(ctx, userID)
	if err == nil {
		contextData["tickets"] = tickets
	}

	// 3. Calls
	calls, err := b.Calls.GetRecentCalls(ctx, userID, 10)
	if err == nil {
		contextData["recent_calls"] = calls
	}

	// 4. Memory
	mem, err := b.Memory.Retrieve(ctx, userID, b.TopK)
	if err == nil {
		contextData["memory"] = mem
	}

	return contextData, nil
}
