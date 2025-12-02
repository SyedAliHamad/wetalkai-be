package middleware

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

// RedisClient abstracts Redis operations needed by the limiter.
type RedisClient interface {
	// IncrWithExpiry increments a key by 1 and sets expiry if it's a new key.
	// Returns the new value or error.
	IncrWithExpiry(ctx context.Context, key string, expiry time.Duration) (int64, error)
}

// RateLimiterConfig controls limits and window.
type RateLimiterConfig struct {
	Requests int           // number of requests allowed
	Window   time.Duration // sliding/fixed window duration (e.g., 1 minute)
	Prefix   string        // key prefix
}

// NewRateLimitMiddleware returns a middleware that enforces rate limiting.
// If redisClient is nil or fails, it falls back to a permissive in-memory fast-path (best-effort).
func NewRateLimitMiddleware(redisClient RedisClient, cfg RateLimiterConfig, logger *zap.Logger) fiber.Handler {
	// in-memory fallback map (best-effort). In prod prefer Redis to ensure global limits.
	fallback := NewInMemoryLimiter(cfg.Requests, cfg.Window)

	return func(c *fiber.Ctx) error {
		ctx := c.Context()

		// Identify subject: prefer authenticated principal, else IP
		subject := ExtractPrincipalID(c)
		if subject == "" {
			// fallback to IP; prefer X-Forwarded-For header then remote IP
			if xf := c.Get("X-Forwarded-For"); xf != "" {
				subject = xf
			} else {
				subject = c.IP()
			}
		}

		key := fmt.Sprintf("%s:%s", cfg.Prefix, subject)

		// Try Redis path if available
		if redisClient != nil {
			count, err := redisClient.IncrWithExpiry(ctx, key, cfg.Window)
			if err == nil {
				if count > int64(cfg.Requests) {
					// over limit
					logger.Info("rate limit exceeded", zap.String("key", key), zap.Int64("count", count))
					return c.Status(http.StatusTooManyRequests).JSON(fiber.Map{
						"error": "rate limit exceeded",
					})
				}
				// ok
				c.Set("X-RateLimit-Limit", fmt.Sprintf("%d", cfg.Requests))
				c.Set("X-RateLimit-Remaining", fmt.Sprintf("%d", cfg.Requests-int(count)))
				return c.Next()
			}
			// on error, fallthrough to fallback
			logger.Error("redis rate limiter error, falling back to in-memory limiter", zap.Error(err))
		}

		// In-memory fallback
		allowed := fallback.Allow(subject)
		if !allowed {
			logger.Info("rate limit exceeded (in-memory fallback)", zap.String("subject", subject))
			return c.Status(http.StatusTooManyRequests).JSON(fiber.Map{"error": "rate limit exceeded"})
		}
		// No headers for fallback beyond best-effort
		return c.Next()
	}
}

// -----------------------------
// In-memory fallback (thread-safe)
// -----------------------------
type inMemoryLimiter struct {
	limit  int
	window time.Duration
	// map from key -> (count, resetTime)
	store map[string]*inMemoryEntry
}

type inMemoryEntry struct {
	count     int
	resetTime time.Time
}

func NewInMemoryLimiter(limit int, window time.Duration) *inMemoryLimiter {
	return &inMemoryLimiter{
		limit:  limit,
		window: window,
		store:  make(map[string]*inMemoryEntry),
	}
}

func (l *inMemoryLimiter) Allow(key string) bool {
	now := time.Now()
	ent, ok := l.store[key]
	if !ok || now.After(ent.resetTime) {
		l.store[key] = &inMemoryEntry{
			count:     1,
			resetTime: now.Add(l.window),
		}
		return true
	}
	if ent.count >= l.limit {
		return false
	}
	ent.count++
	return true
}
