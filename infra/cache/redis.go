package cache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

type RedisCache struct {
	Client *redis.Client
	Logger *zap.Logger
}

func NewRedis(addr, password string, logger *zap.Logger) *RedisCache {
	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           0,
		PoolSize:     20,
		MinIdleConns: 5,
	})

	return &RedisCache{
		Client: rdb,
		Logger: logger,
	}
}

// --------------------------------------------------------------
// Generic JSON Cache Helpers
// --------------------------------------------------------------

func (r *RedisCache) SetJSON(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return r.Client.Set(ctx, key, b, ttl).Err()
}

func (r *RedisCache) GetJSON(ctx context.Context, key string, dest interface{}) error {
	b, err := r.Client.Get(ctx, key).Bytes()
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dest)
}

// --------------------------------------------------------------
// Rate Limiter (implements RedisClient interface)
// --------------------------------------------------------------

func (r *RedisCache) IncrWithExpiry(ctx context.Context, key string, expiry time.Duration) (int64, error) {
	lua := `
local current = redis.call("INCR", KEYS[1])
if current == 1 then
    redis.call("EXPIRE", KEYS[1], ARGV[1])
end
return current
`
	cmd := r.Client.Eval(ctx, lua, []string{key}, int64(expiry.Seconds()))
	return cmd.Int64()
}
