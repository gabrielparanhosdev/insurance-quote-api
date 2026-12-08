package catalog

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisCachedSkipsValuesThatCannotBeEncoded(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	var logs bytes.Buffer
	cached := NewRedisCached(nil, client, time.Minute, slog.New(slog.NewTextHandler(&logs, nil)))

	cached.write(context.Background(), "catalog:v2:broken", make(chan int))

	if keys := server.Keys(); len(keys) != 0 {
		t.Fatalf("expected nothing cached, got %v", keys)
	}
	if !strings.Contains(logs.String(), "catalog cache entry not encoded") || !strings.Contains(logs.String(), "msgid=catalog.cache.encode_failed") {
		t.Fatalf("expected warning in logs, got %q", logs.String())
	}
}
