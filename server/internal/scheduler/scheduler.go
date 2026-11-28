// Package scheduler publishes scheduled posts when they fall due and runs
// the periodic maintenance job (token expiry and refresh, upload cleanup).
//
// Exactly-once: every tick claims due rows with
//
//	SELECT ... FOR UPDATE SKIP LOCKED  +  UPDATE status = 'publishing'
//
// in one statement that commits before anything is posted, so two
// instances can never claim the same row. A row is only put back in the
// queue after the platform call returned an error; a row stuck in
// "publishing" (the instance died mid-call) is marked failed instead of
// retried, because the post may already be live.
package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
)

// Publisher is the subset of publish.Service the scheduler needs.
type Publisher interface {
	Publish(ctx context.Context, platform string, req publish.Request) (*publish.Result, error)
}

// Scheduler runs the publish loop.
type Scheduler struct {
	Store       *db.Store
	Publisher   Publisher
	Log         *slog.Logger
	Interval    time.Duration
	Batch       int
	MaxAttempts int
	// StaleAfter: a row in "publishing" for longer than this is considered
	// abandoned by a crashed instance.
	StaleAfter time.Duration
	Now        func() time.Time
	// Backoff returns the delay before attempt n+1 after attempt n failed.
	Backoff func(attempt int) time.Duration

	wg sync.WaitGroup
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// DefaultBackoff waits 1, 5, 15, 30 minutes, then an hour.
func DefaultBackoff(attempt int) time.Duration {
	steps := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}
	if attempt-1 < len(steps) && attempt >= 1 {
		return steps[attempt-1]
	}
	return time.Hour
}

// Run ticks until ctx is cancelled, then waits for in-flight publishes.
func (s *Scheduler) Run(ctx context.Context) {
	interval := s.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	s.Log.Info("scheduler started", "interval", interval.String())
	for {
		if _, err := s.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.Log.Error("scheduler tick failed", "err", err)
		}
		select {
		case <-ctx.Done():
			s.wg.Wait()
			s.Log.Info("scheduler stopped")
			return
		case <-t.C:
		}
	}
}

// RunOnce recovers stale rows, claims a batch of due posts and publishes
// them. It returns how many posts it processed.
func (s *Scheduler) RunOnce(ctx context.Context) (int, error) {
	stale := s.StaleAfter
	if stale <= 0 {
		stale = 10 * time.Minute
	}
	if n, err := s.Store.FailStalePublishing(ctx, s.now().Add(-stale),
		"Publishing was interrupted before the result was recorded. It was not retried automatically, to avoid posting twice: check the platform, then edit the post to reschedule it if needed."); err != nil {
		return 0, err
	} else if n > 0 {
		s.Log.Warn("scheduled posts abandoned mid-publish marked failed", "count", n)
	}

	batch := s.Batch
	if batch <= 0 {
		batch = 10
	}
	posts, err := s.Store.ClaimDuePosts(ctx, s.now(), batch)
	if err != nil {
		return 0, err
	}
	for _, p := range posts {
		s.wg.Add(1)
		s.process(context.WithoutCancel(ctx), p)
		s.wg.Done()
	}
	return len(posts), nil
}

func (s *Scheduler) process(ctx context.Context, p db.ScheduledPost) {
	log := s.Log.With("scheduled_post_id", p.ID, "platform", p.Platform, "attempt", p.Attempts)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	files, err := s.Store.ScheduledMedia(ctx, p.ID)
	if err != nil {
		s.retryOrFail(ctx, log, p, "Could not load attached media", true)
		return
	}
	req := publish.Request{UserID: p.UserID, Text: p.Text}
	if p.Title != nil {
		req.Title = *p.Title
	}
	if p.Subreddit != nil {
		req.Subreddit = *p.Subreddit
	}
	for _, m := range files {
		req.Files = append(req.Files, media.File{Filename: m.Filename, MimeType: m.MimeType, Data: m.Data})
	}

	res, err := s.Publisher.Publish(ctx, p.Platform, req)
	if err != nil {
		var pe *publish.Error
		retryable := true
		msg := err.Error()
		if errors.As(err, &pe) {
			retryable, msg = pe.Retryable, pe.Message
		}
		s.retryOrFail(ctx, log, p, msg, retryable)
		return
	}
	if err := s.Store.MarkScheduledPublished(ctx, p, res.ShareText, res.Label, res.PostID, s.now()); err != nil {
		// The post is live but we could not record it. Leave the row in
		// "publishing": the stale sweep fails it without re-posting.
		log.Error("published but could not record the result", "post_id", res.PostID, "err", err)
		return
	}
	log.Info("scheduled post published", "post_id", res.PostID)
}

func (s *Scheduler) retryOrFail(ctx context.Context, log *slog.Logger, p db.ScheduledPost, msg string, retryable bool) {
	max := s.MaxAttempts
	if max <= 0 {
		max = 3
	}
	if retryable && p.Attempts < max {
		backoff := s.Backoff
		if backoff == nil {
			backoff = DefaultBackoff
		}
		next := s.now().Add(backoff(p.Attempts))
		if err := s.Store.RetryScheduledPost(ctx, p.ID, msg, next); err != nil {
			log.Error("could not requeue scheduled post", "err", err)
		}
		log.Warn("scheduled post failed, will retry", "error", msg, "next_attempt", next)
		return
	}
	if err := s.Store.FailScheduledPost(ctx, p.ID, msg); err != nil {
		log.Error("could not mark scheduled post failed", "err", err)
	}
	log.Warn("scheduled post failed", "error", msg, "retryable", retryable)
}

// ---------------------------------------------------------- maintenance

// Maintenance is the periodic housekeeping job. It replaces the daily
// node-cron job of the Node server (expired tokens marked invalid) and also
// refreshes Threads/Instagram tokens before they expire.
type Maintenance struct {
	Store    *db.Store
	Service  *publish.Service
	Media    *media.Store
	Log      *slog.Logger
	Interval time.Duration
}

func (m *Maintenance) Run(ctx context.Context) {
	interval := m.Interval
	if interval <= 0 {
		interval = time.Hour
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		m.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Maintenance) RunOnce(ctx context.Context) {
	now := time.Now()
	if ctx.Err() != nil {
		return
	}
	if n, err := m.Store.InvalidateExpiredTokens(ctx, now); err != nil {
		m.Log.Error("token expiry sweep failed", "err", err)
	} else if n > 0 {
		m.Log.Info("expired tokens marked invalid", "count", n)
	}
	accts, err := m.Store.SocialAccountsNeedingRefresh(ctx, []string{oauth.Threads, oauth.Instagram}, now, now.Add(7*24*time.Hour))
	if err != nil {
		m.Log.Error("token refresh query failed", "err", err)
	}
	for i := range accts {
		if _, err := m.Service.RefreshMetaAccount(ctx, &accts[i]); err != nil {
			m.Log.Warn("token refresh failed", "platform", accts[i].Platform, "user_id", accts[i].UserID, "err", err)
		}
	}
	if m.Media != nil {
		if n, err := m.Media.Cleanup(7 * 24 * time.Hour); err == nil && n > 0 {
			m.Log.Info("old uploads removed", "count", n)
		}
	}
}
