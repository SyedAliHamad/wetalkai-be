package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
	"github.com/joho/godotenv"
)

// Config is the full application configuration.
type Config struct {
	// Server
	Port string

	// Postgres
	PostgresDSN string

	// Redis
	RedisURL      string
	RedisPassword string

	// Qdrant
	QdrantURL string
	QdrantKey string

	// APIs / Clients
	OpenAIKey     string
	OpenAIModel   string
	RetellAPIKey  string
	RetellURL     string
	ElevenLabsKey string

	// Job queues
	QueueStream string

	// Limits
	RateLimitRequests int
	RateLimitWindow   time.Duration

	// Workers
	WorkerPollInterval time.Duration
}

// Load loads config from environment variables with defaults & validation.
func Load() (*Config, error) {
	  // Load .env if present
    _ = godotenv.Load()

	cfg := &Config{
		Port:               getEnv("PORT", "8080"),
		PostgresDSN:        mustGet("POSTGRES_DSN"),
		RedisURL:           getEnv("REDIS_URL", "localhost:6379"),
		RedisPassword:      getEnv("REDIS_PASSWORD", ""),
		QdrantURL:          getEnv("QDRANT_URL", "http://localhost:6333"),
		QdrantKey:          getEnv("QDRANT_KEY", ""),
		OpenAIKey:          mustGet("OPENAI_API_KEY"),
		OpenAIModel:        getEnv("OPENAI_MODEL", "gpt-4.1"),
		RetellAPIKey:       mustGet("RETELL_API_KEY"),
		RetellURL:          getEnv("RETELL_API_URL", "https://api.retell.ai"),
		ElevenLabsKey:      getEnv("ELEVENLABS_KEY", ""),
		QueueStream:        getEnv("QUEUE_STREAM", "ai_jobs"),
		RateLimitRequests:  mustGetInt("RATE_LIMIT_REQUESTS", 30),
		RateLimitWindow:    mustGetDuration("RATE_LIMIT_WINDOW", "1m"),
		WorkerPollInterval: mustGetDuration("WORKER_POLL_INTERVAL", "1s"),
	}

	if cfg.PostgresDSN == "" {
		return nil, fmt.Errorf("POSTGRES_DSN is required")
	}
	if cfg.OpenAIKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}
	if cfg.RetellAPIKey == "" {
		return nil, fmt.Errorf("RETELL_API_KEY is required")
	}

	return cfg, nil
}

// Helpers

func mustGet(key string) string {
	v := os.Getenv(key)
	if v == "" {
		//panic(fmt.Sprintf("missing required env var: %s", key))
	}
	return v
}

func getEnv(key, def string) string {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	return v
}

func mustGetInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		panic(fmt.Sprintf("invalid int for %s: %v", key, err))
	}
	return i
}

func mustGetDuration(key, def string) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		d, err := time.ParseDuration(def)
		if err != nil {
			panic(err)
		}
		return d
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		panic(fmt.Sprintf("invalid duration for %s: %v", key, err))
	}
	return d
}
