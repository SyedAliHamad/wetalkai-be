package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// CORSConfig holds the CORS configuration for the middleware.
type CORSConfig struct {
	AllowedOrigins   []string      // e.g. ["https://app.example.com", "https://admin.example.com"]
	AllowedMethods   []string      // e.g. ["GET","POST","OPTIONS"]
	AllowedHeaders   []string      // e.g. ["Content-Type","Authorization","X-API-Key"]
	AllowCredentials bool          // whether to allow cookies
	MaxAge           time.Duration // how long results can be cached (e.g., 12h)
}

// DefaultCORS returns a sane default config for single-page-app backends.
func DefaultCORS() CORSConfig {
	return CORSConfig{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "X-API-Key", "X-Requested-With"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}
}

// NewCORS returns a fiber.Handler that enforces CORS according to the provided config.
func NewCORS(cfg CORSConfig) fiber.Handler {
	// Precompute header strings
	allowMethods := strings.Join(cfg.AllowedMethods, ", ")
	allowHeaders := strings.Join(cfg.AllowedHeaders, ", ")
	maxAge := int(cfg.MaxAge.Seconds())

	// If AllowedOrigins contains "*", allow all origins
	allowAll := len(cfg.AllowedOrigins) == 1 && cfg.AllowedOrigins[0] == "*"

	return func(c *fiber.Ctx) error {
		origin := c.Get("Origin")
		if origin == "" {
			// No origin header, continue
			return c.Next()
		}

		// Determine if origin is allowed
		allowed := allowAll
		if !allowAll {
			for _, o := range cfg.AllowedOrigins {
				if o == origin {
					allowed = true
					break
				}
				// allow simple wildcard suffix match like https://*.example.com
				if strings.HasPrefix(o, "*.") {
					domain := strings.TrimPrefix(o, "*.")
					if strings.HasSuffix(origin, domain) {
						allowed = true
						break
					}
				}
			}
		}

		if !allowed {
			// Not allowed origin -> continue without setting CORS headers (browser will block)
			return c.Status(fiber.StatusForbidden).SendString("CORS origin not allowed")
		}

		// Set CORS headers
		c.Set("Access-Control-Allow-Origin", origin)
		c.Set("Vary", "Origin")
		c.Set("Access-Control-Allow-Methods", allowMethods)
		c.Set("Access-Control-Allow-Headers", allowHeaders)
		c.Set("Access-Control-Max-Age", string(maxAge))
		if cfg.AllowCredentials {
			c.Set("Access-Control-Allow-Credentials", "true")
		}

		// Preflight handling
		if c.Method() == fiber.MethodOptions {
			// some browsers send Access-Control-Request-Headers — echo them back if present
			reqHeaders := c.Get("Access-Control-Request-Headers")
			if reqHeaders != "" {
				c.Set("Access-Control-Allow-Headers", reqHeaders)
			}
			return c.SendStatus(fiber.StatusNoContent)
		}
		return c.Next()
	}
}
