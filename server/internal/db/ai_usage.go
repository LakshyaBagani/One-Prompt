package db

import (
	"context"
	"errors"
	"time"
)

// ErrAIQuota means the plan's AI allowance for the window is used up.
var ErrAIQuota = errors.New("AI quota exceeded")

// staleReservation is how long an unfinished reservation still counts (a
// crashed request should not hold the allowance forever).
const staleReservation = 10 * time.Minute

// AIUsageResult is what a finished reservation records.
type AIUsageResult struct {
	OK               bool
	Provider, Model  string
	PromptVersion    string
	Calls            int
	PromptTokens     int
	CompletionTokens int
}

// ReserveAIUsage reserves one AI draft per platform. With a limit, the
// user's row is locked while counting so two concurrent requests cannot
// both pass the check. It returns the reservation ids and the usage
// counted before this request.
func (s *Store) ReserveAIUsage(ctx context.Context, userID int, kind string, platforms []string, limit *int, now time.Time) (ids []int, used int, err error) {
	err = s.InTx(ctx, func(tx *Store) error {
		var one int
		if err := tx.q.QueryRow(ctx, `SELECT 1 FROM "User" WHERE "id" = $1 FOR UPDATE`, userID).Scan(&one); err != nil {
			return err
		}
		if used, err = tx.AIUsageCount(ctx, userID, now); err != nil {
			return err
		}
		if limit != nil && used+len(platforms) > *limit {
			return ErrAIQuota
		}
		for _, p := range platforms {
			var id int
			if err := tx.q.QueryRow(ctx, `INSERT INTO "AIUsage" ("userId","kind","platform","status","createdAt")
				VALUES ($1,$2,$3,'reserved',$4) RETURNING "id"`, userID, kind, p, utc(now)).Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	return ids, used, err
}

// FinishAIUsage records the outcome. Failed rows stop counting.
func (s *Store) FinishAIUsage(ctx context.Context, id int, r AIUsageResult) error {
	status := "failed"
	if r.OK {
		status = "done"
	}
	_, err := s.q.Exec(ctx, `UPDATE "AIUsage" SET "status" = $2, "provider" = NULLIF($3,''), "model" = NULLIF($4,''),
		"promptVersion" = NULLIF($5,''), "calls" = $6, "promptTokens" = $7, "completionTokens" = $8, "finishedAt" = $9
		WHERE "id" = $1`, id, status, r.Provider, r.Model, r.PromptVersion, r.Calls, r.PromptTokens, r.CompletionTokens, utc(time.Now()))
	return err
}

// AIUsageCount counts the drafts in the 24 hours before now: finished
// ones, plus reservations still in flight.
func (s *Store) AIUsageCount(ctx context.Context, userID int, now time.Time) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*) FROM "AIUsage" WHERE "userId" = $1 AND "createdAt" > $2
		AND ("status" = 'done' OR ("status" = 'reserved' AND "createdAt" > $3))`,
		userID, utc(now.Add(-24*time.Hour)), utc(now.Add(-staleReservation))).Scan(&n)
	return n, err
}
