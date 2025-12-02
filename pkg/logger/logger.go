package logger

import (
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// NewProduction returns a production-ready *zap.Logger configured with JSON encoding,
// environment-aware log level and timestamps in RFC3339. Call Sync() on returned logger
// (deferred) to flush buffers.
func NewProduction(level string) (*zap.Logger, error) {
	encCfg := zap.NewProductionEncoderConfig()
	encCfg.TimeKey = "ts"
	encCfg.EncodeTime = zapcore.TimeEncoderOfLayout(time.RFC3339)
	encCfg.EncodeLevel = zapcore.CapitalLevelEncoder
	encCfg.CallerKey = "caller"
	encCfg.MessageKey = "msg"

	var lvl zapcore.Level
	if err := lvl.UnmarshalText([]byte(strings.ToLower(level))); err != nil {
		// default to info if invalid
		lvl = zapcore.InfoLevel
	}

	// core := zapcore.NewCore(
	// 	zapcore.NewJSONEncoder(encCfg),
	// 	zapcore.Lock(os.Stdout),
	// 	zap.NewAtomicLevelAt(lvl),
	// )

	cfg := zap.Config{
		Encoding:         "json",
		Level:            zap.NewAtomicLevelAt(lvl),
		EncoderConfig:    encCfg,
		OutputPaths:      []string{"stdout"},
		ErrorOutputPaths: []string{"stderr"},
	}

	logger, err := cfg.Build(zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
	if err != nil {
		// fallback to simpler logger
		fallback := zap.NewExample()
		return fallback, fmt.Errorf("failed to build zap logger: %w", err)
	}

	return logger, nil
}

// NewDevelopment returns a human friendly console logger suitable for local dev.
func NewDevelopment() (*zap.Logger, error) {
	cfg := zap.NewDevelopmentConfig()
	cfg.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout(time.RFC3339)
	cfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	return cfg.Build(zap.AddCaller())
}

// SafeSync calls logger.Sync() and ignores known benign errors.
func SafeSync(l *zap.Logger) {
	if l == nil {
		return
	}
	_ = l.Sync() // ignore error (most environments return error when stdout is closed)
}
