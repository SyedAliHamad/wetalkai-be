package db

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"github.com/salihamad/ai-agent/internal/api/http/admin"
	"github.com/salihamad/ai-agent/internal/core/tools"
)

// -----------------------------------------------------------------------------
// POSTGRES CLIENT
// -----------------------------------------------------------------------------

type Postgres struct {
	Pool   *pgxpool.Pool
	Logger *zap.Logger
}

func NewPostgres(dsn string, logger *zap.Logger) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid postgres config: %w", err)
	}
	cfg.MaxConns = 20
	cfg.MinConns = 5

	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, fmt.Errorf("failed creating postgres pool: %w", err)
	}

	return &Postgres{Pool: pool, Logger: logger}, nil
}

// -----------------------------------------------------------------------------
// TicketService Implementation
// -----------------------------------------------------------------------------

func (p *Postgres) CreateTicket(ctx context.Context, req tools.TicketCreateRequest) (int64, error) {
	query := `
		INSERT INTO support_tickets (user_id, subject, message, status, metadata, created_at)
		VALUES ($1, $2, $3, 'open', $4, NOW())
		RETURNING id
	`

	var metaJSON []byte
	if req.Metadata != nil {
		metaJSON, _ = json.Marshal(req.Metadata)
	}

	var id int64
	err := p.Pool.QueryRow(ctx, query,
		req.UserID,
		req.Subject,
		req.Message,
		metaJSON,
	).Scan(&id)

	return id, err
}

func (p *Postgres) GetTicket(ctx context.Context, id int64) (*tools.Ticket, error) {
	query := `
		SELECT id, user_id, subject, message, status, metadata, created_at 
		FROM support_tickets WHERE id = $1
	`

	var (
		metaJSON []byte
		t        tools.Ticket
	)

	err := p.Pool.QueryRow(ctx, query, id).Scan(
		&t.ID,
		&t.UserID,
		&t.Subject,
		&t.Message,
		&t.Status,
		&metaJSON,
		&t.CreatedAt,
	)

	if err != nil {
		return nil, err
	}

	if len(metaJSON) > 0 {
		_ = json.Unmarshal(metaJSON, &t.Metadata)
	}

	return &t, nil
}

func (p *Postgres) UpdateTicketStatus(ctx context.Context, id int64, status string) error {
	query := `
		UPDATE support_tickets SET status = $1 WHERE id = $2
	`
	_, err := p.Pool.Exec(ctx, query, status, id)
	return err
}

// -----------------------------------------------------------------------------
// CustomerService Implementation
// -----------------------------------------------------------------------------

type CustomerProfile = tools.CustomerProfile

func (p *Postgres) GetByPhone(ctx context.Context, phone string) (*CustomerProfile, error) {
	p.Logger.Info("DB lookup phone", zap.String("phone", phone))

	q := `
		SELECT user_id, name, email, phone, metadata
		FROM customers
		WHERE phone = $1
		LIMIT 1;
	`
	var prof CustomerProfile
	err := p.Pool.QueryRow(ctx, q, phone).Scan(
		&prof.UserID, &prof.Name, &prof.Email, &prof.Phone, &prof.Metadata,
	)
	if err != nil {
		return nil, err
	}
	return &prof, nil
}

func (p *Postgres) GetByID(ctx context.Context, id string) (*CustomerProfile, error) {
	q := `
		SELECT user_id, name, email, phone, metadata
		FROM customers
		WHERE user_id = $1;
	`
	var prof CustomerProfile
	err := p.Pool.QueryRow(ctx, q, id).Scan(
		&prof.UserID, &prof.Name, &prof.Email, &prof.Phone, &prof.Metadata,
	)
	if err != nil {
		return nil, err
	}
	return &prof, nil
}

func (p *Postgres) GetTickets(ctx context.Context, userID string) ([]tools.Ticket, error) {
	q := `
		SELECT id, user_id, subject, status, metadata, created_at
		FROM tickets
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT 50;
	`

	rows, err := p.Pool.Query(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []tools.Ticket
	for rows.Next() {
		var t tools.Ticket
		err = rows.Scan(&t.ID, &t.UserID, &t.Subject, &t.Status, &t.Metadata, &t.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// CallLogService Implementation
// -----------------------------------------------------------------------------

type CallLog = admin.CallLog

func (p *Postgres) GetRecentCalls(ctx context.Context, userID string, limit int) ([]tools.CallLog, error) {
	q := `
		SELECT call_id, from_number, to_number, start_time, duration
		FROM call_logs
		WHERE user_id = $1
		ORDER BY start_time DESC
		LIMIT $2;
	`

	rows, err := p.Pool.Query(ctx, q, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []tools.CallLog

	for rows.Next() {
		var cl tools.CallLog
		if err := rows.Scan(
			&cl.CallID,
			&cl.FromNumber,
			&cl.ToNumber,
			&cl.StartTime,
			&cl.Duration,
		); err != nil {
			return nil, err
		}
		out = append(out, cl)
	}

	return out, nil
}

// Admin call logs list (pagination)
func (p *Postgres) ListCallLogs(ctx context.Context, q admin.CallLogQuery) ([]admin.CallLog, int64, error) {
	order := "start_time DESC"
	if q.OrderBy == "duration_asc" {
		order = "duration ASC"
	}

	baseQuery := `
		SELECT call_id, from_number, to_number, start_time, end_time, duration, metadata
		FROM call_logs
	`

	// Filtering
	where := "WHERE 1=1"
	args := []interface{}{}
	argN := 1

	if q.From != "" {
		where += fmt.Sprintf(" AND from_number = $%d", argN)
		args = append(args, q.From)
		argN++
	}

	if q.Search != "" {
		where += fmt.Sprintf(" AND metadata->>'transcript' ILIKE $%d", argN)
		args = append(args, "%"+q.Search+"%")
		argN++
	}

	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM call_logs %s`, where)

	var total int64
	err := p.Pool.QueryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	query := fmt.Sprintf(`
		%s
		%s
		ORDER BY %s
		LIMIT %d OFFSET %d
	`, baseQuery, where, order, q.Limit, q.Offset)

	rows, err := p.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []admin.CallLog{}
	for rows.Next() {
		var cl admin.CallLog
		err = rows.Scan(
			&cl.CallID,
			&cl.FromNumber,
			&cl.ToNumber,
			&cl.StartTime,
			&cl.EndTime,
			&cl.Duration,
			&cl.Metadata,
		)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, cl)
	}

	return out, total, nil
}
