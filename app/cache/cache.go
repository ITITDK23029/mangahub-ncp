package cache

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

var client *redis.Client
var ctx = context.Background()

func init() {
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		client = redis.NewClient(&redis.Options{Addr: addr})
	}
}

// Get fills dest from the cache. It returns false on a miss or if Redis is down.
func Get(key string, dest any) bool {
	if client == nil {
		return false
	}
	raw, err := client.Get(ctx, key).Bytes()
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, dest) == nil
}

func Set(key string, v any, ttl time.Duration) {
	if client == nil {
		return
	}
	if raw, err := json.Marshal(v); err == nil {
		client.Set(ctx, key, raw, ttl)
	}
}

func Delete(key string) {
	if client != nil {
		client.Del(ctx, key)
	}
}
