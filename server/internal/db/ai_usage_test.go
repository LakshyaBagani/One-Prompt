package db_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/testutil"
)

// Concurrent requests must never reserve more AI drafts than the plan allows.
func TestReserveAIUsageIsAtomic(t *testing.T) {
	ctx := context.Background()
	store := db.NewStore(testutil.NewDB(t))
	u, err := store.CreateUser(ctx, "Q", "q@example.com", "h")
	if err != nil {
		t.Fatal(err)
	}
	limit := 5
	now := time.Now()
	var ok, refused int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := store.ReserveAIUsage(ctx, u.ID, "generate", []string{"linkedin"}, &limit, now)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, db.ErrAIQuota):
				refused++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok != limit || refused != 12-limit {
		t.Fatalf("reserved %d, refused %d; want %d and %d", ok, refused, limit, 12-limit)
	}

	// A failed draft gives its allowance back; a stale reservation stops counting.
	ids, used, err := store.ReserveAIUsage(ctx, u.ID, "rewrite", []string{"x"}, nil, now)
	if err != nil || used != limit {
		t.Fatalf("used %d, %v", used, err)
	}
	if err := store.FinishAIUsage(ctx, ids[0], db.AIUsageResult{OK: false}); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.AIUsageCount(ctx, u.ID, now); n != limit {
		t.Fatalf("a failed draft still counts: %d", n)
	}
	if n, _ := store.AIUsageCount(ctx, u.ID, now.Add(11*time.Minute)); n != 0 {
		t.Fatalf("unfinished reservations older than 10 minutes must not count: %d", n)
	}
}
