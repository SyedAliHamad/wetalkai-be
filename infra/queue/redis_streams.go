package queue

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// RedisStreams implements a Redis Streams async queue using consumer groups.
type RedisStreams struct {
	Client      *redis.Client
	Logger      *zap.Logger
	Stream      string
	Consumer    string
	ConsumerGrp string
}

// -----------------------------------------------------------------------------
// Constructors
// -----------------------------------------------------------------------------

// Default constructor (kept for backward compatibility)
func NewRedisStreams(client *redis.Client, logger *zap.Logger) *RedisStreams {
	return &RedisStreams{
		Client:      client,
		Logger:      logger,
		Stream:      "ai_jobs",
		Consumer:    "worker-1",
		ConsumerGrp: "workers",
	}
}

// New constructor that supports stream name, consumer group and consumer name.
// THIS is what main.go expects.
func NewRedisStreamsWithGroup(
	client *redis.Client,
	logger *zap.Logger,
	stream string,
	group string,
	consumer string,
) *RedisStreams {

	return &RedisStreams{
		Client:      client,
		Logger:      logger,
		Stream:      stream,
		ConsumerGrp: group,
		Consumer:    consumer,
	}
}

// -----------------------------------------------------------------------------
// Enqueue Job
// -----------------------------------------------------------------------------

func (q *RedisStreams) Enqueue(ctx context.Context, eventName string, payload map[string]interface{}) error {
	b, _ := json.Marshal(payload)

	_, err := q.Client.XAdd(ctx, &redis.XAddArgs{
		Stream: q.Stream,
		Values: map[string]interface{}{
			"event":   eventName,
			"payload": string(b),
			"time":    time.Now().UTC().String(),
		},
	}).Result()

	return err
}

// -----------------------------------------------------------------------------
// Worker Poller
// -----------------------------------------------------------------------------

func (q *RedisStreams) Consume(
	ctx context.Context,
	handler func(event string, payload map[string]interface{}) error,
) error {

	// Ensure consumer group exists
	_ = q.Client.XGroupCreateMkStream(ctx, q.Stream, q.ConsumerGrp, "$")

	for {
		resp, err := q.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    q.ConsumerGrp,
			Consumer: q.Consumer,
			Streams:  []string{q.Stream, ">"},
			Count:    10,
			Block:    2 * time.Second,
		}).Result()

		if err != nil && err != redis.Nil {
			q.Logger.Error("redis stream read error", zap.Error(err))
			continue
		}

		if len(resp) == 0 {
			continue
		}

		for _, msg := range resp[0].Messages {
			event, _ := msg.Values["event"].(string)
			raw, _ := msg.Values["payload"].(string)

			var payload map[string]interface{}
			_ = json.Unmarshal([]byte(raw), &payload)

			if handlerErr := handler(event, payload); handlerErr != nil {
				q.Logger.Error("job handler failed", zap.Error(handlerErr))
			}

			_ = q.Client.XAck(ctx, q.Stream, q.ConsumerGrp, msg.ID)
		}
	}
}
