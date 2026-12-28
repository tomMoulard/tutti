package store

import (
	"context"
	"testing"
	"time"
)

func TestOpenTellsAProblem(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, url := range []string{"nothing", "postgres://a:b@127.0.0.1:1/x"} {
		if pool, err := Open(ctx, url); err == nil {
			pool.Close()
			t.Errorf("%s works", url)
		}
	}
}
