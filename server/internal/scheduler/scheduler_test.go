package scheduler

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
	"github.com/LakshyaBagani/One-Prompt/server/internal/testutil"
)

// fakePublisher counts publishes per post text and can fail on demand.
type fakePublisher struct {
	mu     sync.Mutex
	counts map[string]int
	fail   func(text string, attempt int) error
	delay  time.Duration
}

func (f *fakePublisher) Publish(_ context.Context, platform string, r publish.Request) (*publish.Result, error) {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	f.counts[r.Text]++
	n := f.counts[r.Text]
	f.mu.Unlock()
	if f.fail != nil {
		if err := f.fail(r.Text, n); err != nil {
			return nil, err
		}
	}
	return &publish.Result{PostID: "post-" + r.Text, ShareText: r.Text, Label: publish.Labels[platform]}, nil
}

func newUser(t *testing.T, store *db.Store) int {
	u, err := store.CreateUser(context.Background(), "Sched", fmt.Sprintf("s%d@example.com", time.Now().UnixNano()), "h")
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func schedule(t *testing.T, store *db.Store, user int, text string, at time.Time) *db.ScheduledPost {
	p, err := store.CreateScheduledPost(context.Background(), db.NewScheduledPost{UserID: user, Platform: "twitter", Text: text, ScheduledAt: at,
		Media: []db.Media{{Filename: "a.png", MimeType: "image/png", Data: []byte("png")}}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExactlyOnceAcrossInstances(t *testing.T) {
	url := testutil.DatabaseURL(t)
	ctx := context.Background()
	first, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := db.Migrate(ctx, first, migrationsFS(), testutil.Logger()); err != nil {
		t.Fatal(err)
	}
	store := db.NewStore(first)
	user := newUser(t, store)
	const posts = 40
	for i := 0; i < posts; i++ {
		schedule(t, store, user, fmt.Sprintf("p%02d", i), time.Now().Add(-time.Second))
	}

	pub := &fakePublisher{counts: map[string]int{}, delay: 3 * time.Millisecond}
	// Six "instances", each with its own connection pool, ticking at once.
	var wg sync.WaitGroup
	var processed int64
	for i := 0; i < 6; i++ {
		pool, err := db.Connect(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		s := &Scheduler{Store: db.NewStore(pool), Publisher: pub, Log: testutil.Logger(), Batch: 3}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				n, err := s.RunOnce(ctx)
				if err != nil {
					t.Error(err)
					return
				}
				if n == 0 {
					return
				}
				atomic.AddInt64(&processed, int64(n))
			}
		}()
	}
	wg.Wait()

	if processed != posts {
		t.Errorf("claimed %d posts in total, want %d", processed, posts)
	}
	for i := 0; i < posts; i++ {
		if c := pub.counts[fmt.Sprintf("p%02d", i)]; c != 1 {
			t.Errorf("post p%02d published %d times", i, c)
		}
	}
	var published, shares int
	first.QueryRow(ctx, `SELECT count(*) FROM "ScheduledPost" WHERE status = 'published' AND "shareId" IS NOT NULL AND "postId" IS NOT NULL`).Scan(&published) //nolint:errcheck
	first.QueryRow(ctx, `SELECT count(*) FROM "UserShare"`).Scan(&shares)                                                                                  //nolint:errcheck
	if published != posts || shares != posts {
		t.Errorf("published rows %d, history rows %d, want %d each", published, shares, posts)
	}
}

func TestFutureAndCancelledPostsAreNotPublished(t *testing.T) {
	store := db.NewStore(testutil.NewDB(t))
	user := newUser(t, store)
	future := schedule(t, store, user, "later", time.Now().Add(time.Hour))
	cancelled := schedule(t, store, user, "cancelled", time.Now().Add(-time.Second))
	if ok, err := store.DeleteScheduledPost(context.Background(), user, cancelled.ID); !ok || err != nil {
		t.Fatalf("cancel: %v %v", ok, err)
	}
	pub := &fakePublisher{counts: map[string]int{}}
	s := &Scheduler{Store: store, Publisher: pub, Log: testutil.Logger()}
	if n, err := s.RunOnce(context.Background()); n != 0 || err != nil {
		t.Fatalf("RunOnce = %d, %v", n, err)
	}
	p, _ := store.ScheduledPost(context.Background(), user, future.ID)
	if p.Status != db.StatusScheduled || len(pub.counts) != 0 {
		t.Fatalf("future post touched: %+v %v", p, pub.counts)
	}
}

func TestRetryableFailureIsRetriedWithBackoff(t *testing.T) {
	store := db.NewStore(testutil.NewDB(t))
	user := newUser(t, store)
	p := schedule(t, store, user, "flaky", time.Now().Add(-time.Second))
	pub := &fakePublisher{counts: map[string]int{}, fail: func(_ string, attempt int) error {
		if attempt == 1 {
			return &publish.Error{Status: 500, Message: "X is over capacity", Retryable: true}
		}
		return nil
	}}
	now := time.Now()
	s := &Scheduler{Store: store, Publisher: pub, Log: testutil.Logger(), Now: func() time.Time { return now }}
	if _, err := s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := store.ScheduledPost(context.Background(), user, p.ID)
	if got.Status != db.StatusScheduled || got.Attempts != 1 || got.LastError == nil || *got.LastError != "X is over capacity" {
		t.Fatalf("after failure: %+v", got)
	}
	if d := got.NextAttemptAt.Sub(now); d < 59*time.Second || d > 61*time.Second {
		t.Errorf("next attempt in %v, want ~1m backoff", d)
	}
	// Not due yet: nothing happens.
	if n, _ := s.RunOnce(context.Background()); n != 0 {
		t.Fatal("retried before the backoff elapsed")
	}
	now = now.Add(2 * time.Minute)
	if _, err := s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ = store.ScheduledPost(context.Background(), user, p.ID)
	if got.Status != db.StatusPublished || got.Attempts != 2 || got.LastError != nil || got.PostID == nil || *got.PostID != "post-flaky" {
		t.Fatalf("after retry: %+v", got)
	}
}

func TestNonRetryableFailureFailsImmediately(t *testing.T) {
	store := db.NewStore(testutil.NewDB(t))
	user := newUser(t, store)
	p := schedule(t, store, user, "bad", time.Now().Add(-time.Second))
	pub := &fakePublisher{counts: map[string]int{}, fail: func(string, int) error {
		return &publish.Error{Status: 401, Message: "X access token could not be refreshed. Please reconnect your account."}
	}}
	s := &Scheduler{Store: store, Publisher: pub, Log: testutil.Logger()}
	s.RunOnce(context.Background()) //nolint:errcheck
	got, _ := store.ScheduledPost(context.Background(), user, p.ID)
	if got.Status != db.StatusFailed || got.Attempts != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestGivesUpAfterMaxAttempts(t *testing.T) {
	store := db.NewStore(testutil.NewDB(t))
	user := newUser(t, store)
	p := schedule(t, store, user, "down", time.Now().Add(-time.Second))
	pub := &fakePublisher{counts: map[string]int{}, fail: func(string, int) error {
		return &publish.Error{Status: 500, Message: "network", Retryable: true}
	}}
	now := time.Now()
	s := &Scheduler{Store: store, Publisher: pub, Log: testutil.Logger(), MaxAttempts: 3, Now: func() time.Time { return now }}
	for i := 0; i < 5; i++ {
		s.RunOnce(context.Background()) //nolint:errcheck
		now = now.Add(time.Hour)
	}
	got, _ := store.ScheduledPost(context.Background(), user, p.ID)
	if got.Status != db.StatusFailed || got.Attempts != 3 || pub.counts["down"] != 3 {
		t.Fatalf("got %+v, publishes %d", got, pub.counts["down"])
	}
}

func TestStalePublishingIsFailedNotRepublished(t *testing.T) {
	pool := testutil.NewDB(t)
	store := db.NewStore(pool)
	user := newUser(t, store)
	p := schedule(t, store, user, "crashed", time.Now().Add(-time.Hour))
	// Simulate an instance that claimed the post and died mid-publish.
	if _, err := store.ClaimDuePosts(context.Background(), time.Now(), 10); err != nil {
		t.Fatal(err)
	}
	pool.Exec(context.Background(), `UPDATE "ScheduledPost" SET "lockedAt" = "lockedAt" - interval '1 hour'`) //nolint:errcheck
	pub := &fakePublisher{counts: map[string]int{}}
	s := &Scheduler{Store: store, Publisher: pub, Log: testutil.Logger(), StaleAfter: 10 * time.Minute}
	s.RunOnce(context.Background()) //nolint:errcheck
	got, _ := store.ScheduledPost(context.Background(), user, p.ID)
	if got.Status != db.StatusFailed || pub.counts["crashed"] != 0 {
		t.Fatalf("stale post: %+v, publishes %d", got, pub.counts["crashed"])
	}
}

func TestEditLosesAgainstClaim(t *testing.T) {
	store := db.NewStore(testutil.NewDB(t))
	user := newUser(t, store)
	p := schedule(t, store, user, "racing", time.Now().Add(-time.Second))
	if _, err := store.ClaimDuePosts(context.Background(), time.Now(), 10); err != nil {
		t.Fatal(err)
	}
	text := "edited"
	got, err := store.UpdateScheduledPost(context.Background(), user, p.ID, db.ScheduledPostEdit{Text: &text})
	if err != nil || got != nil {
		t.Fatalf("editing a publishing post must be refused, got %+v %v", got, err)
	}
	if ok, _ := store.DeleteScheduledPost(context.Background(), user, p.ID); ok {
		t.Fatal("cancelling a publishing post must be refused")
	}
}

func TestEditingFailedPostRequeuesIt(t *testing.T) {
	store := db.NewStore(testutil.NewDB(t))
	user := newUser(t, store)
	p := schedule(t, store, user, "will fail", time.Now().Add(-time.Second))
	pub := &fakePublisher{counts: map[string]int{}, fail: func(string, int) error { return &publish.Error{Status: 400, Message: "bad"} }}
	s := &Scheduler{Store: store, Publisher: pub, Log: testutil.Logger()}
	s.RunOnce(context.Background()) //nolint:errcheck
	text := "fixed"
	got, err := store.UpdateScheduledPost(context.Background(), user, p.ID, db.ScheduledPostEdit{Text: &text})
	if err != nil || got == nil || got.Status != db.StatusScheduled || got.Attempts != 0 || got.LastError != nil {
		t.Fatalf("requeue = %+v %v", got, err)
	}
	pub.fail = nil
	s.RunOnce(context.Background()) //nolint:errcheck
	got, _ = store.ScheduledPost(context.Background(), user, p.ID)
	if got.Status != db.StatusPublished {
		t.Fatalf("after requeue: %+v", got)
	}
}
