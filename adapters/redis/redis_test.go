package redis_test

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	redisadapter "github.com/ishubhamsingh2e/bourbon/adapters/redis"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
)

func newTestClient(t *testing.T) *redisadapter.Client {
	t.Helper()
	mr := miniredis.RunT(t)
	c, err := redisadapter.Open(redisadapter.Config{
		Addr:      mr.Addr(),
		KeyPrefix: "test",
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() {
		_ = c.Close()
	})
	return c
}

func TestRedisCacheContract(t *testing.T) {
	c := newTestClient(t)
	contracts.VerifyCacheContract(t, redisadapter.NewCache(c))
}

func TestRedisSessionStoreContract(t *testing.T) {
	c := newTestClient(t)
	contracts.VerifySessionStoreContract(t, redisadapter.NewSessionStore(c))
}

func TestRedisJobQueueContract(t *testing.T) {
	c := newTestClient(t)
	contracts.VerifyJobQueueContract(t, redisadapter.NewQueue(c, nil))
}
