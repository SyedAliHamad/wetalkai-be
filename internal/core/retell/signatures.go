package retell

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
)

// ErrInvalidSignature is returned when signature verification fails.
var ErrInvalidSignature = errors.New("invalid signature")

// SignatureVerifier verifies webhook signatures from Retell (or other vendors).
// This implementation uses HMAC-SHA256 but the interface can support alternate schemes.
type SignatureVerifier interface {
	// VerifySignature verifies the raw body against the provided signature header value.
	// Returns nil if signature is valid.
	VerifySignature(ctx context.Context, rawBody []byte, signatureHeader string) error
}

// HMACSHA256Verifier implements SignatureVerifier using a shared secret and HMAC-SHA256.
type HMACSHA256Verifier struct {
	Secret          []byte // the shared secret (raw bytes)
	HeaderPrefix    string // e.g. "sha256=" or empty if header is the raw hex
	AllowedSkew     time.Duration
	Logger          *zap.Logger
	HeaderSeparator string // e.g. "," when header contains multiple parts
}

// NewHMACSHA256Verifier constructs a verifier. secret must be non-empty.
func NewHMACSHA256Verifier(secret string, logger *zap.Logger) *HMACSHA256Verifier {
	return &HMACSHA256Verifier{
		Secret:          []byte(secret),
		HeaderPrefix:    "sha256=",
		AllowedSkew:     5 * time.Minute, // optional: some providers include timestamp in header; not used by default
		Logger:          logger,
		HeaderSeparator: ",",
	}
}

// parseHeader returns the hex signature part (without prefix) and any timestamp if present.
// The function is tolerant to a few common header formats.
func (v *HMACSHA256Verifier) parseHeader(signatureHeader string) (sigHex string) {
	// Example header values:
	//   "sha256=abcdef..."
	//   "abcdef..." (raw hex)
	//   "t=1600000000,sha256=abcdef..."
	// We'll return the first sha256=... or the raw token.
	if signatureHeader == "" {
		return ""
	}
	parts := strings.Split(signatureHeader, v.HeaderSeparator)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, v.HeaderPrefix) {
			return strings.TrimPrefix(p, v.HeaderPrefix)
		}
		// fallback: if the part looks like hex and reasonable length
		if len(p) >= 32 && isHex(p) {
			return p
		}
	}
	// last-resort: return the whole header if it looks hex-like
	if isHex(signatureHeader) {
		return signatureHeader
	}
	return ""
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil
}

// VerifySignature verifies HMAC-SHA256. It returns ErrInvalidSignature on mismatch.
func (v *HMACSHA256Verifier) VerifySignature(ctx context.Context, rawBody []byte, signatureHeader string) error {
	if len(v.Secret) == 0 {
		return errors.New("verifier: secret not configured")
	}
	if len(rawBody) == 0 {
		return errors.New("verifier: empty body")
	}
	sigHex := v.parseHeader(signatureHeader)
	if sigHex == "" {
		v.Logger.Warn("signature header missing or unparsable", zap.String("header", signatureHeader))
		return ErrInvalidSignature
	}
	expectedMAC := computeHMAC(rawBody, v.Secret)
	expectedHex := hex.EncodeToString(expectedMAC)

	// Constant-time comparison
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(expectedHex)), []byte(strings.ToLower(sigHex))) != 1 {
		// Log minimal info to avoid leaking secrets while still helping debug
		v.Logger.Info("signature mismatch", zap.Int("body_len", len(rawBody)))
		return ErrInvalidSignature
	}

	// Optionally: support timestamp checks if header includes a timestamp key.
	// For brevity we do not parse timestamps here.

	return nil
}

func computeHMAC(message, key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(message)
	return mac.Sum(nil)
}

// Example helper function that formats signature for logs (redacted)
func redactSignature(sig string) string {
	if sig == "" {
		return ""
	}
	if len(sig) <= 8 {
		return "redacted"
	}
	return fmt.Sprintf("%s...%s", sig[:4], sig[len(sig)-4:])
}
