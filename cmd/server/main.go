package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	//"github.com/salihamad/ai-agent/internal/api/http" // router package
	"github.com/salihamad/ai-agent/infra/auth"
	"github.com/salihamad/ai-agent/infra/cache"
	"github.com/salihamad/ai-agent/infra/clients"
	"github.com/salihamad/ai-agent/infra/config"
	"github.com/salihamad/ai-agent/infra/db"
	"github.com/salihamad/ai-agent/infra/queue"
	"github.com/salihamad/ai-agent/infra/vector"
	"github.com/salihamad/ai-agent/infra/workers"
	http "github.com/salihamad/ai-agent/internal/api"
	adminhttp "github.com/salihamad/ai-agent/internal/api/http/admin"
	retellhttp "github.com/salihamad/ai-agent/internal/api/http/retell"
	corellm "github.com/salihamad/ai-agent/internal/core/retell/llm"
	"github.com/salihamad/ai-agent/internal/core/tools"

	//"github.com/salihamad/ai-agent/internal/config"
	//corellm "github.com/salihamad/ai-agent/internal/core/llm"
	"github.com/salihamad/ai-agent/internal/core/memory"
	corepipeline "github.com/salihamad/ai-agent/internal/core/pipeline"
	"github.com/salihamad/ai-agent/internal/core/retell"
	coretools "github.com/salihamad/ai-agent/internal/core/tools"

	pkglogger "github.com/salihamad/ai-agent/pkg/logger"

	"go.uber.org/zap"
)

// ---------- adapters (same as before) ----------
type ProfileAdapter struct {
	DB *db.Postgres
}

func (a *ProfileAdapter) GetByPhone(ctx context.Context, phone string) (map[string]interface{}, error) {
	prof, err := a.DB.GetByPhone(ctx, phone)
	if err != nil {
		return nil, err
	}
	out := map[string]interface{}{
		"user_id":  prof.UserID,
		"name":     prof.Name,
		"email":    prof.Email,
		"phone":    prof.Phone,
		"metadata": prof.Metadata,
	}
	return out, nil
}

// RetellService adapter expected by retell handler
type retellSvcImpl struct {
	verifier *retell.HMACSHA256Verifier
	builder  *corepipeline.CallContextBuilder
	db       *db.Postgres
}

func (r *retellSvcImpl) VerifySignature(ctx context.Context, rawBody []byte, signatureHeader string) error {
	return r.verifier.VerifySignature(ctx, rawBody, signatureHeader)
}
func (r *retellSvcImpl) AssembleContext(ctx context.Context, fromNumber string) (map[string]interface{}, error) {
	return r.builder.Build(ctx, fromNumber)
}

func (r *retellSvcImpl) SaveCallStarted(ctx context.Context, payload map[string]interface{}) error {
	log.Println("inside call started")
	call, ok := payload["call"].(map[string]interface{})
	if !ok {
		return nil // defensive: nothing to save
	}
	return r.db.SaveCallStarted(ctx, call)
}

func (r *retellSvcImpl) SaveCallEnded(ctx context.Context, payload map[string]interface{}) error {
	log.Println("inside call ended")
	call, ok := payload["call"].(map[string]interface{})
	if !ok {
		return nil
	}
	return r.db.SaveCallEnded(ctx, call)
}

func (r *retellSvcImpl) SaveCallAnalyzed(ctx context.Context, payload map[string]interface{}) error {
	log.Println("inside call analyzed")
	call, ok := payload["call"].(map[string]interface{})
	if !ok {
		return nil
	}
	return r.db.SaveCallAnalyzed(ctx, call)
}

type TicketHistoryAdapter struct {
	DB *db.Postgres
}

func (a *TicketHistoryAdapter) GetTickets(ctx context.Context, userID string) ([]map[string]interface{}, error) {
	items, err := a.DB.GetTickets(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, 0, len(items))
	for _, t := range items {
		out = append(out, map[string]interface{}{
			"id":         t.ID,
			"user_id":    t.UserID,
			"subject":    t.Subject,
			"status":     t.Status,
			"metadata":   t.Metadata,
			"created_at": t.CreatedAt,
		})
	}
	return out, nil
}

// Tool service wrapper for handlers (ExecuteSync + EnqueueAsync)
type toolSvcWrapper struct {
	exec *ToolExecutorAdapter
	q    *queue.RedisStreams
}

func (w *toolSvcWrapper) ExecuteSync(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error) {
	return w.exec.ExecuteSync(ctx, action, payload)
}

func (w *toolSvcWrapper) EnqueueAsync(ctx context.Context, eventName string, payload map[string]interface{}) error {
	return w.q.Enqueue(ctx, eventName, payload)
}

type CallHistoryAdapter struct {
	DB *db.Postgres
}

func (a *CallHistoryAdapter) GetRecentCalls(ctx context.Context, userID string, limit int) ([]tools.CallLog, error) {
	return a.DB.GetRecentCalls(ctx, userID, limit)
}

type ToolExecutorAdapter struct {
	TicketTool   *coretools.TicketTool
	CustomerTool *coretools.CustomerLookupTool
	Queue        *queue.RedisStreams
	Logger       *zap.Logger
}

func (t *ToolExecutorAdapter) ExecuteSync(ctx context.Context, action string, payload map[string]interface{}) (map[string]interface{}, error) {
	switch action {
	case "create_ticket", "get_ticket", "update_ticket_status":
		return t.TicketTool.Execute(ctx, action, payload)
	case "lookup_customer", "lookup_customer_by_id", "customer_history":
		return t.CustomerTool.Execute(ctx, action, payload)
	default:
		return nil, fmt.Errorf("tool not implemented: %s", action)
	}
}

func (t *ToolExecutorAdapter) EnqueueAsync(ctx context.Context, eventName string, payload map[string]interface{}) error {
	return t.Queue.Enqueue(ctx, eventName, payload)
}

// ---------- main ----------
func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed loading config: %v\n", err)
		os.Exit(1)
	}

	logger, err := pkglogger.NewProduction("info")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed init logger: %v\n", err)
		os.Exit(2)
	}
	defer pkglogger.SafeSync(logger)
	slog := logger.Named("server")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// infra
	slog.Info("initializing infra")
	pg, err := db.NewPostgres(cfg.PostgresDSN, slog)
	if err != nil {
		slog.Fatal("postgres init failed", zap.Error(err))
	}
	redisCache := cache.NewRedis(cfg.RedisURL, cfg.RedisPassword, slog)
	redisClient := redisCache.Client
	qdrant := vector.NewQdrant(cfg.QdrantURL, cfg.QdrantKey, slog)

	// consumer group name: unique per environment
	env := os.Getenv("APP_ENV")
	if env == "" {
		env = "dev"
	}
	streamName := cfg.QueueStream
	consumerGroup := fmt.Sprintf("%s-%s", streamName, env)
	streams := queue.NewRedisStreamsWithGroup(redisClient, slog, streamName, consumerGroup, fmt.Sprintf("consumer-%d", os.Getpid()))

	// clients
	openai := clients.NewOpenAI(cfg.OpenAIKey, cfg.OpenAIModel, slog)
	// retellClient := clients.NewRetellClient(cfg.RetellURL, cfg.RetellAPIKey, slog)
	//eleven := clients.NewElevenLabs(cfg.ElevenLabsKey, slog)

	// core components
	ticketTool := coretools.NewTicketTool(pg, slog)
	customerTool := coretools.NewCustomerLookupTool(pg, slog)
	memIngestor := memory.NewIngestor(openai, qdrant, slog)
	memRetriever := memory.NewRetriever(qdrant, slog)

	profileAdapter := &ProfileAdapter{DB: pg}
	ticketsAdapter := &TicketHistoryAdapter{DB: pg}
	callsAdapter := &CallHistoryAdapter{DB: pg}
	callContextBuilder := corepipeline.NewCallContextBuilder(profileAdapter, ticketsAdapter, callsAdapter, memRetriever, slog)

	promptBuilder := corellm.NewPromptBuilder("You are an assistant that helps customers via phone in a polite and professional tone.")
	toolExecutor := &ToolExecutorAdapter{TicketTool: ticketTool, CustomerTool: customerTool, Queue: streams, Logger: slog}
	orchestrator := corellm.NewOrchestrator(openai, memRetriever, toolExecutor, promptBuilder, slog)

	toolSvc := &toolSvcWrapper{exec: toolExecutor, q: streams}
	toolHandler := retellhttp.NewToolHandler(toolSvc, slog)

	// signature verifier — use real implementation from internal/core/retell
	retellVerifier := retell.NewHMACSHA256Verifier(cfg.RetellAPIKey, slog)
	retellSvc := &retellSvcImpl{
		verifier: retellVerifier,
		builder:  callContextBuilder,
		db:       pg,
	}
	retellHandler := retellhttp.NewHandler(retellSvc, toolSvc, slog)

	// AuthService — supports JWKS (if JWKS_URL provided) or HMAC secret fallback + API_KEYS csv
	jwksURL := os.Getenv("JWKS_URL")
	jwtHMACSecret := os.Getenv("JWT_HMAC_SECRET")
	apiKeysCSV := os.Getenv("API_KEYS") // comma separated
	authSvc := auth.NewAuthService(jwksURL, jwtHMACSecret, apiKeysCSV, slog)
	callLogsHandler := adminhttp.NewCallLogsHandler(pg, slog)

	// router deps
	routerDeps := http.RouterDeps{
		RetellHandler:     retellHandler,
		ToolHandler:       toolHandler,
		CallLogsH:         callLogsHandler,
		AuthSvc:           authSvc,    // <-- concrete AuthService wired
		RedisClient:       redisCache, // redis cache provides IncrWithExpiry
		Logger:            slog,
		RateLimitRequests: cfg.RateLimitRequests,
		RateLimitWindow:   cfg.RateLimitWindow,
	}

	app := http.NewRouter(routerDeps)

	// start http server
	serverErrCh := make(chan error, 1)
	go func() {
		slog.Info("starting HTTP server", zap.String("port", cfg.Port))
		if err := app.Listen(":" + cfg.Port); err != nil {
			serverErrCh <- err
		}
	}()

	// workers
	wg := &sync.WaitGroup{}
	ctxWorkers, cancelWorkers := context.WithCancel(ctx)

	// Use the typed AsyncProcessor and EmbeddingsWorker (we implemented earlier)
	asyncProc := workers.NewAsyncProcessor(streams, memIngestor, toolExecutor, &simpleSummarizer{orchestrator: orchestrator, logger: slog}, slog)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := asyncProc.Start(ctxWorkers); err != nil {
			slog.Error("async processor failed", zap.Error(err))
		}
	}()

	embWorker := workers.NewEmbeddingsWorker(streams, memIngestor, slog)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := embWorker.Start(ctxWorkers); err != nil {
			slog.Error("embeddings worker failed", zap.Error(err))
		}
	}()

	// graceful shutdown / signal handling
	select {
	case sig := <-sigCh:
		slog.Info("shutdown signal received", zap.String("signal", sig.String()))
	case err := <-serverErrCh:
		slog.Error("http server error", zap.Error(err))
	}

	cancelWorkers()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("workers gracefully stopped")
	case <-time.After(15 * time.Second):
		slog.Warn("timed out waiting for workers to stop")
	}

	if err := app.Shutdown(); err != nil {
		slog.Error("failed to shutdown http server", zap.Error(err))
	}

	slog.Info("shutdown complete")
}

// simpleSummarizer is a lightweight Summarizer implementation that uses the orchestrator to summarize text.
// In production you may replace it with a dedicated summarizer service or use a smaller model.
type simpleSummarizer struct {
	orchestrator *corellm.Orchestrator
	logger       *zap.Logger
}

func (s *simpleSummarizer) SummarizeTranscript(ctx context.Context, text string) (string, error) {
	// Use orchestrator to ask LLM for a short summary
	resp, err := s.orchestrator.Orchestrate(ctx, corellm.SessionContext{}, "Summarize the following transcript in 2-3 sentences: "+text)
	if err != nil {
		s.logger.Error("summarize failed", zap.Error(err))
		return "", err
	}
	return resp, nil
}
