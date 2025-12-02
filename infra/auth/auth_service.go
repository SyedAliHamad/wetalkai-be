package auth

import (
	"context"
	"crypto"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lestrrat-go/jwx/jwk"
	"go.uber.org/zap"
)

// AuthService concrete implementation
type AuthService struct {
	jwksURL     string
	hmacSecret  []byte
	apiKeys     map[string]struct{}
	jwksCache   jwk.Set
	jwksFetched time.Time
	jwksLock    sync.RWMutex
	jwksTTL     time.Duration
	logger      *zap.Logger
	httpClient  *http.Client
}

// NewAuthService creates an auth service.
// - jwksURL: if set, JWKS will be used to validate JWTs (RS256, ES256, etc).
// - hmacSecret: if non-empty, a fallback HMAC validation will be used (HS256).
// - apiKeysCSV: comma-separated API keys for simple API key auth.
func NewAuthService(jwksURL string, hmacSecret string, apiKeysCSV string, logger *zap.Logger) *AuthService {
	a := &AuthService{
		jwksURL:    strings.TrimSpace(jwksURL),
		hmacSecret: []byte(hmacSecret),
		apiKeys:    map[string]struct{}{},
		jwksTTL:    1 * time.Hour,
		logger:     logger,
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
	for _, k := range strings.Split(apiKeysCSV, ",") {
		if s := strings.TrimSpace(k); s != "" {
			a.apiKeys[s] = struct{}{}
		}
	}
	return a
}

// ValidateJWT validates a bearer token and returns the claims map.
func (a *AuthService) ValidateJWT(ctx context.Context, tokenStr string) (map[string]interface{}, error) {
	if tokenStr == "" {
		return nil, errors.New("empty token")
	}

	// If JWKS configured, try JWKS validation first.
	if a.jwksURL != "" {
		claims, err := a.validateWithJWKS(ctx, tokenStr)
		if err == nil {
			return claims, nil
		}
		a.logger.Info("jwks validation failed, falling back to hmac if configured", zap.Error(err))
	}

	// Fallback to HMAC if configured (HS256)
	if len(a.hmacSecret) > 0 {
		claims, err := a.validateWithHMAC(tokenStr)
		if err == nil {
			return claims, nil
		}
		a.logger.Info("hmac validation failed", zap.Error(err))
		return nil, fmt.Errorf("jwt validation failed: %w", err)
	}

	return nil, errors.New("no jwt verification method available")
}

func (a *AuthService) validateWithHMAC(tokenStr string) (map[string]interface{}, error) {
	parser := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}))
	token, err := parser.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		// Only HS256 supported for HMAC path
		if t.Method.Alg() != "HS256" {
			return nil, fmt.Errorf("unexpected signing method: %s", t.Method.Alg())
		}
		return a.hmacSecret, nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("invalid token")
	}
	claims := map[string]interface{}{}
	if m, ok := token.Claims.(jwt.MapClaims); ok {
		for k, v := range m {
			claims[k] = v
		}
	}
	return claims, nil
}

func (a *AuthService) validateWithJWKS(ctx context.Context, tokenStr string) (map[string]interface{}, error) {
	// Ensure JWKS cached and fresh
	if err := a.ensureJWKS(ctx); err != nil {
		return nil, err
	}

	parser := jwt.NewParser()
	token, err := parser.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			// try to find any usable key (not ideal)
			a.jwksLock.RLock()
			defer a.jwksLock.RUnlock()
			for it := a.jwksCache.Iterate(context.Background()); it.Next(context.Background()); {
				// iterate to find first key that matches alg
				key := it.Pair().Value.(jwk.Key)
				var pubkey crypto.PublicKey
				if err := key.Raw(&pubkey); err == nil {
					return pubkey, nil
				}
			}
			return nil, errors.New("no jwk found")
		}

		a.jwksLock.RLock()
		defer a.jwksLock.RUnlock()
		key, ok := a.jwksCache.LookupKeyID(kid)
		if !ok {
			return nil, fmt.Errorf("kid not found: %s", kid)
		}
		var pubkey crypto.PublicKey
		if err := key.Raw(&pubkey); err != nil {
			return nil, fmt.Errorf("failed to parse jwk: %w", err)
		}
		return pubkey, nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("invalid token")
	}
	claims := map[string]interface{}{}
	if m, ok := token.Claims.(jwt.MapClaims); ok {
		for k, v := range m {
			claims[k] = v
		}
	}
	return claims, nil
}

// ensureJWKS fetches or refreshes JWKS if TTL expired.
func (a *AuthService) ensureJWKS(ctx context.Context) error {
	a.jwksLock.RLock()
	if a.jwksCache != nil && time.Since(a.jwksFetched) < a.jwksTTL {
		a.jwksLock.RUnlock()
		return nil
	}
	a.jwksLock.RUnlock()

	a.jwksLock.Lock()
	defer a.jwksLock.Unlock()

	// Double-check after acquiring write lock
	if a.jwksCache != nil && time.Since(a.jwksFetched) < a.jwksTTL {
		return nil
	}

	req, _ := http.NewRequestWithContext(ctx, "GET", a.jwksURL, nil)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed fetch jwks: %w", err)
	}
	defer resp.Body.Close()

	set, err := jwk.ParseReader(resp.Body)
	if err != nil {
		return fmt.Errorf("failed parse jwks: %w", err)
	}
	a.jwksCache = set
	a.jwksFetched = time.Now()
	a.logger.Info("fetched jwks", zap.Time("fetched_at", a.jwksFetched))
	return nil
}

// ValidateAPIKey checks whether provided API key is allowed.
func (a *AuthService) ValidateAPIKey(ctx context.Context, apiKey string) (map[string]interface{}, error) {
	if apiKey == "" {
		return nil, errors.New("empty api key")
	}
	if _, ok := a.apiKeys[apiKey]; ok {
		// return simple principal metadata
		return map[string]interface{}{"api_key": apiKey}, nil
	}
	return nil, errors.New("invalid api key")
}
