package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gofiber/fiber/v2"
)

// Marshal marshals v into JSON bytes with a stable ordering and returns them.
// It uses json.Encoder with SetEscapeHTML(false) to avoid escaping < & > in text.
func Marshal(v interface{}) ([]byte, error) {
	buf := bytes.NewBuffer(nil)
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	// Encoder adds a trailing newline; remove it for consumers expecting compact bytes.
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

// PrettyMarshal returns pretty-printed JSON (2-space indent). Useful for logs or debug.
func PrettyMarshal(v interface{}) ([]byte, error) {
	buf := bytes.NewBuffer(nil)
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	// trim trailing newline
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

// Unmarshal parses JSON bytes into the provided destination.
func Unmarshal(b []byte, dest interface{}) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(dest)
}

// ToMap attempts to convert an interface{} (commonly result of json decode) into a map[string]interface{}.
// If the provided value is a struct, it will marshal then unmarshal into a map.
func ToMap(v interface{}) (map[string]interface{}, error) {
	switch m := v.(type) {
	case map[string]interface{}:
		return m, nil
	case nil:
		return nil, nil
	default:
		b, err := Marshal(v)
		if err != nil {
			return nil, err
		}
		var out map[string]interface{}
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// WriteJSONHTTP writes a JSON response using net/http ResponseWriter with the provided status code.
func WriteJSONHTTP(w http.ResponseWriter, status int, v interface{}) error {
	b, err := Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"internal json marshal error"}`, http.StatusInternalServerError)
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, err = w.Write(b)
	return err
}

// WriteJSONFiber writes a JSON response to a fiber context with the provided status code.
// It returns the fiber error if write fails.
func WriteJSONFiber(c *fiber.Ctx, status int, v interface{}) error {
	b, err := Marshal(v)
	if err != nil {
		// write a generic error with 500
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal json marshal error"})
	}
	c.Set("Content-Type", "application/json; charset=utf-8")
	c.Status(status)
	_, writeErr := c.Write(b)
	return writeErr
}

// MustMarshal helper for places where failure is unrecoverable (tests or debug).
// It panics on error — use sparingly.
func MustMarshal(v interface{}) []byte {
	b, err := Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("must marshal failed: %v", err))
	}
	return b
}
