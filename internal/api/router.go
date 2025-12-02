package http

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"go.uber.org/zap"

	"github.com/salihamad/ai-agent/internal/api/http/admin"
	"github.com/salihamad/ai-agent/internal/api/http/middleware"
	"github.com/salihamad/ai-agent/internal/api/http/retell"
)

// RouterDeps collects dependencies needed to construct the router.
type RouterDeps struct {
	// Handlers
	RetellHandler *retell.Handler
	ToolHandler   *retell.ToolHandler
	CallLogsH     *admin.CallLogsHandler

	// Middleware services
	AuthSvc     middleware.AuthService
	RedisClient middleware.RedisClient
	Logger      *zap.Logger

	// Config
	RateLimitRequests int
	RateLimitWindow   time.Duration
}

// NewRouter builds and returns a configured Fiber app instance.
//
// Note: this function wires middleware and mounts handlers. Authentication
// and rate-limits are applied per-route to allow flexible policies.
func NewRouter(deps RouterDeps) *fiber.App {
	app := fiber.New(fiber.Config{
		// you may set other configs: Prefork, ReadTimeout, WriteTimeout etc.
	})

	// global recover middleware
	app.Use(recover.New())

	// health & metrics
	app.Get("/healthz", func(c *fiber.Ctx) error { return c.SendString("ok") })

		// -------------- DEBUG ENDPOINT (DEV ONLY) --------------
	// Completely bypasses signature verification.
	// This will help us inspect Retell's real payload + signature.
	app.Post("/debug/retell", func(c *fiber.Ctx) error {
		rawBody := c.Body()
		signature := c.Get("X-Retell-Signature")
		allHeaders := c.GetReqHeaders()

		// Log everything
		deps.Logger.Info("DEBUG RETELL WEBHOOK RECEIVED",
			zap.ByteString("raw_body", rawBody),
			zap.String("signature", signature),
			zap.Any("headers", allHeaders),
		)

		// Return debug info back
		return c.JSON(fiber.Map{
			"message":   "debug webhook received",
			"signature": signature,
			"headers":   allHeaders,
			"rawBody":   string(rawBody),
		})
	})

	// instantiate middleware
	authMw := middleware.NewAuthMiddleware(deps.AuthSvc, deps.Logger)
	optionalAuth := middleware.NewOptionalAuthMiddleware(deps.AuthSvc, deps.Logger)
	adminOnly := middleware.NewAdminOnlyMiddleware(deps.Logger)
	rateCfg := middleware.RateLimiterConfig{
		Requests: deps.RateLimitRequests,
		Window:   deps.RateLimitWindow,
		Prefix:   "rl",
	}
	rateMw := middleware.NewRateLimitMiddleware(deps.RedisClient, rateCfg, deps.Logger)

	// Mount Retell webhooks (Retell will verify signature inside handler)
	// We keep Retell webhook public but protected by rate limiting and optional auth.
	// For tool endpoints (internal) we require auth (API key or JWT).
	retellGroup := app.Group("/retell")
	retellGroup.Use(rateMw) // basic rate limiting
	retellGroup.Post("/webhook", deps.RetellHandler.WebhookHandler)
	// tool endpoints should be authenticated (internal callers)
	retellGroup.Post("/tool/:action", authMw, deps.ToolHandler.ToolHTTPHandler)

	// Admin routes (protected)
	adminGroup := app.Group("/admin")
	adminGroup.Use(authMw)    // must be authenticated
	adminGroup.Use(adminOnly) // must be admin
	adminGroup.Get("/call-logs", deps.CallLogsH.ListCallLogs)

	// Example: mount additional admin routes, tickets handler, metrics, etc.
	// adminGroup.Post("/tickets", deps.TicketsH.CreateTicket)

	// Public routes (optional auth)
	app.Get("/status", optionalAuth, func(c *fiber.Ctx) error {
		// example endpoint that behaves differently for authenticated users
		if c.Locals(middleware.AuthPrincipalKey) != nil {
			return c.JSON(fiber.Map{"status": "ok", "user": c.Locals(middleware.AuthPrincipalKey)})
		}
		return c.JSON(fiber.Map{"status": "ok", "user": nil})
	})

	return app
}
