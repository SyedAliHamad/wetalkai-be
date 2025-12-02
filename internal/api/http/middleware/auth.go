package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

// AuthService abstracts authentication logic so handlers/middleware are testable.
type AuthService interface {
	// ValidateJWT validates a bearer token and returns a claims map (or error).
	ValidateJWT(ctx context.Context, token string) (map[string]interface{}, error)

	// ValidateAPIKey validates an API key and returns a principal (id/metadata) or error.
	ValidateAPIKey(ctx context.Context, apiKey string) (map[string]interface{}, error)
}

// Context keys for Fiber locals
const (
	AuthClaimsKey    = "auth_claims"
	AuthPrincipalKey = "auth_principal"
)

// ErrUnauthenticated is returned when no valid credential is found.
var ErrUnauthenticated = errors.New("unauthenticated")

// NewAuthMiddleware returns a Fiber middleware that enforces authentication.
// It accepts an AuthService implementation and a zap.Logger.
func NewAuthMiddleware(authSvc AuthService, logger *zap.Logger) fiber.Handler {
	return func(c *fiber.Ctx) error {
		ctx := c.Context() // underlying context.Context

		// 1. Try Bearer token from Authorization header
		authHeader := string(c.Request().Header.Peek("Authorization"))
		if authHeader != "" {
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
				token := strings.TrimSpace(parts[1])
				claims, err := authSvc.ValidateJWT(ctx, token)
				if err == nil {
					// attach claims to fiber locals for handlers
					c.Locals(AuthClaimsKey, claims)
					c.Locals(AuthPrincipalKey, claims) // claims often contain id/email
					return c.Next()
				}
				logger.Info("bearer token validation failed", zap.Error(err))
				// don't return here — allow API key fallback
			}
		}

		// 2. Try API key header
		apiKey := string(c.Request().Header.Peek("X-API-Key"))
		if apiKey != "" {
			principal, err := authSvc.ValidateAPIKey(ctx, apiKey)
			if err == nil {
				c.Locals(AuthPrincipalKey, principal)
				// minimal claims
				c.Locals(AuthClaimsKey, map[string]interface{}{"api_key": true})
				return c.Next()
			}
			logger.Info("api key validation failed", zap.Error(err))
		}

		// 3. No credential passed -> reject
		logger.Info("request unauthenticated", zap.String("path", c.OriginalURL()))
		return c.Status(http.StatusUnauthorized).JSON(fiber.Map{"error": "unauthenticated"})
	}
}

// NewOptionalAuthMiddleware returns a middleware that attempts to authenticate but does not require it.
// Useful for public endpoints that behave differently for authenticated users.
func NewOptionalAuthMiddleware(authSvc AuthService, logger *zap.Logger) fiber.Handler {
	return func(c *fiber.Ctx) error {
		ctx := c.Context()
		// try bearer
		authHeader := string(c.Request().Header.Peek("Authorization"))
		if authHeader != "" {
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
				token := strings.TrimSpace(parts[1])
				if claims, err := authSvc.ValidateJWT(ctx, token); err == nil {
					c.Locals(AuthClaimsKey, claims)
					c.Locals(AuthPrincipalKey, claims)
				}
			}
		}
		// try API key
		apiKey := string(c.Request().Header.Peek("X-API-Key"))
		if apiKey != "" {
			if principal, err := authSvc.ValidateAPIKey(ctx, apiKey); err == nil {
				c.Locals(AuthPrincipalKey, principal)
			}
		}
		return c.Next()
	}
}

// NewAdminOnlyMiddleware returns a middleware that requires 'admin' scope in the claims.
// Expects that an earlier auth middleware populated AuthClaimsKey or AuthPrincipalKey.
func NewAdminOnlyMiddleware(logger *zap.Logger) fiber.Handler {
	return func(c *fiber.Ctx) error {
		claims := c.Locals(AuthClaimsKey)
		if claims == nil {
			// try principal
			pr := c.Locals(AuthPrincipalKey)
			if pr == nil {
				logger.Info("admin middleware: no auth present")
				return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
			}
			// if principal contains role
			if mp, ok := pr.(map[string]interface{}); ok {
				if role, ok := mp["role"].(string); ok && role == "admin" {
					return c.Next()
				}
			}
			logger.Info("admin middleware: principal missing admin role")
			return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
		}

		// claims path
		if mp, ok := claims.(map[string]interface{}); ok {
			// common claims names: role, roles, scope
			if role, ok := mp["role"].(string); ok && role == "admin" {
				return c.Next()
			}
			if roles, ok := mp["roles"].([]interface{}); ok {
				for _, r := range roles {
					if rs, ok := r.(string); ok && rs == "admin" {
						return c.Next()
					}
				}
			}
			if scope, ok := mp["scope"].(string); ok && strings.Contains(scope, "admin") {
				return c.Next()
			}
		}

		logger.Info("admin middleware: claims don't include admin role")
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
	}
}

// Convenience helper: extracts principal ID if present (string) else empty.
func ExtractPrincipalID(c *fiber.Ctx) string {
	if pr := c.Locals(AuthPrincipalKey); pr != nil {
		if mp, ok := pr.(map[string]interface{}); ok {
			// common keys: sub, user_id, id
			if sub, ok := mp["sub"].(string); ok && sub != "" {
				return sub
			}
			if id, ok := mp["user_id"].(string); ok && id != "" {
				return id
			}
			if idn, ok := mp["id"]; ok {
				// try numeric
				switch v := idn.(type) {
				case string:
					return v
				case int:
					return fmt.Sprintf("%d", v)
				case int64:
					return fmt.Sprintf("%d", v)
				}
			}
		}
	}
	return ""
}
