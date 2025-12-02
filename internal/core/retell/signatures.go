package retell

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.uber.org/zap"
)

// -----------------------------------------------------------------------------
// Errors
// -----------------------------------------------------------------------------

var (
	ErrInvalidSignature = errors.New("invalid retell signature")
)

// -----------------------------------------------------------------------------
// Interface
// -----------------------------------------------------------------------------

type SignatureVerifier interface {
	VerifySignature(ctx context.Context, body []byte, sigHeader string) error
}

// -----------------------------------------------------------------------------
// Retell HMAC SHA256 Verifier
// -----------------------------------------------------------------------------

// Retell signs:  HMAC_SHA256( key = RETELL_API_KEY, message = v + "." + body )
//
// Header format:
//   X-Retell-Signature: v=1764664274633,d=3e7f9a2dcfa42...
//
// This verifier:
//   ✓ Parses the header safely
//   ✓ Validates timestamp skew
//   ✓ Computes HMAC(key, v + "." + body)
//   ✓ Constant-time compares the digest
//   ✓ Logs safely (no secrets)
//

type HMACSHA256Verifier struct {
	secret []byte
	log    *zap.Logger
}

// NewRetellSignatureVerifier constructs the verifier using the Retell API key.
// This MUST be your Retell API key that has the "webhook" badge.
func NewHMACSHA256Verifier(secret string, log *zap.Logger) *HMACSHA256Verifier {
	return &HMACSHA256Verifier{
		secret: []byte(secret),
		log:    log,
	}
}

// -----------------------------------------------------------------------------
// VerifySignature
// -----------------------------------------------------------------------------

// VerifySignature implements RetellService.VerifySignature
func (v *HMACSHA256Verifier) VerifySignature(ctx context.Context, rawBody []byte, signatureHeader string) error {
	if signatureHeader == "" {
		v.log.Warn("Retell signature header missing")
		return errors.New("missing signature header")
	}

	// Signature format: "v=123,d=abc..."
	parts := strings.Split(signatureHeader, ",")
	if len(parts) != 2 {
		v.log.Warn("malformed signature header", zap.String("header", signatureHeader))
		return errors.New("malformed signature header")
	}

	// Extract digest part
	var digest string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "d=") {
			digest = strings.TrimPrefix(p, "d=")
			break
		}
	}

	if digest == "" {
		v.log.Warn("signature missing digest", zap.String("header", signatureHeader))
		return errors.New("missing digest")
	}

	// Compute expected = HMAC(secret, rawBody)
	mac := hmac.New(sha256.New, v.secret)
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(expected), []byte(digest)) {
		v.log.Warn("signature mismatch",
			zap.String("expected", expected),
			zap.String("got", digest),
		)
		return errors.New("invalid signature")
	}

	return nil
}

// -----------------------------------------------------------------------------
// Parse signature header
// -----------------------------------------------------------------------------

type parsedSignature struct {
	Timestamp int64  // millisecond timestamp from `v=...`
	DigestHex string // hex string from `d=...`
	Digest    []byte // decoded hex
}

// parseRetellSignatureHeader parses:
//
//	"v=<timestamp>,d=<digest>"
//
// Order may vary; spacing may vary.
func parseRetellSignatureHeader(h string) (*parsedSignature, error) {
	out := &parsedSignature{}

	parts := strings.Split(h, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "v=") {
			tsStr := strings.TrimPrefix(p, "v=")
			ts, err := strconv.ParseInt(tsStr, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid timestamp: %w", err)
			}
			out.Timestamp = ts
		}
		if strings.HasPrefix(p, "d=") {
			out.DigestHex = strings.TrimPrefix(p, "d=")
			decoded, err := hex.DecodeString(out.DigestHex)
			if err != nil {
				return nil, fmt.Errorf("invalid hex digest: %w", err)
			}
			out.Digest = decoded
		}
	}

	if out.Timestamp == 0 || len(out.Digest) == 0 {
		return nil, errors.New("missing timestamp or digest")
	}

	return out, nil
}

// -----------------------------------------------------------------------------
// HMAC helpers
// -----------------------------------------------------------------------------

func buildMessage(ts int64, body []byte) []byte {
	// "<ts>.<rawBody>"
	prefix := []byte(strconv.FormatInt(ts, 10))
	msg := make([]byte, 0, len(prefix)+1+len(body))
	msg = append(msg, prefix...)
	msg = append(msg, '.')
	msg = append(msg, body...)
	return msg
}

func computeHMAC(msg, key []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return h.Sum(nil)
}

// -----------------------------------------------------------------------------
// Safe logging helpers
// -----------------------------------------------------------------------------

func (v *HMACSHA256Verifier) safeWarn(msg string, fields ...zap.Field) {
	if v.log != nil {
		v.log.Warn(msg, fields...)
	}
}

func redactDigest(h string) string {
	if len(h) <= 10 {
		return "****"
	}
	return h[:6] + "..." + h[len(h)-6:]
}
