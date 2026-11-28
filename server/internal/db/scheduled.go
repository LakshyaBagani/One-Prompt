package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const scheduledCols = `sp."id",sp."userId",sp."platform",sp."text",sp."title",sp."subreddit",sp."scheduledAt",sp."status",
	sp."attempts",sp."nextAttemptAt",sp."lockedAt",sp."lastError",sp."publishedAt",sp."postId",sp."shareId",sp."createdAt",sp."updatedAt",
	(SELECT count(*) FROM "ScheduledPostMedia" m WHERE m."scheduledPostId" = sp."id")::int`

func scanScheduled(row pgx.Row) (*ScheduledPost, error) {
	var p ScheduledPost
	err := row.Scan(&p.ID, &p.UserID, &p.Platform, &p.Text, &p.Title, &p.Subreddit, &p.ScheduledAt, &p.Status,
		&p.Attempts, &p.NextAttemptAt, &p.LockedAt, &p.LastError, &p.PublishedAt, &p.PostID, &p.ShareID, &p.CreatedAt, &p.UpdatedAt,
		&p.MediaCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func collectScheduled(rows pgx.Rows) ([]ScheduledPost, error) {
	defer rows.Close()
	out := []ScheduledPost{}
	for rows.Next() {
		p, err := scanScheduled(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// NewScheduledPost is the input for CreateScheduledPost.
type NewScheduledPost struct {
	UserID      int
	Platform    string
	Text        string
	Title       *string
	Subreddit   *string
	ScheduledAt time.Time
	Media       []Media
	Status      string // empty = StatusScheduled; StatusDraft keeps it out of the queue
}

// CreateScheduledPost stores the post and its media in one transaction.
func (s *Store) CreateScheduledPost(ctx context.Context, in NewScheduledPost) (*ScheduledPost, error) {
	var out *ScheduledPost
	err := s.InTx(ctx, func(tx *Store) error {
		now := utc(time.Now())
		at := utc(in.ScheduledAt)
		status := in.Status
		if status == "" {
			status = StatusScheduled
		}
		var id int
		if err := tx.q.QueryRow(ctx, `INSERT INTO "ScheduledPost"
			("userId","platform","text","title","subreddit","scheduledAt","nextAttemptAt","createdAt","updatedAt","status")
			VALUES ($1,$2,$3,$4,$5,$6,$6,$7,$7,$8) RETURNING "id"`,
			in.UserID, in.Platform, in.Text, in.Title, in.Subreddit, at, now, status).Scan(&id); err != nil {
			return err
		}
		for i, m := range in.Media {
			if _, err := tx.q.Exec(ctx, `INSERT INTO "ScheduledPostMedia" ("scheduledPostId","position","filename","mimeType","data")
				VALUES ($1,$2,$3,$4,$5)`, id, i, m.Filename, m.MimeType, m.Data); err != nil {
				return err
			}
		}
		p, err := tx.ScheduledPost(ctx, in.UserID, id)
		out = p
		return err
	})
	return out, err
}

func (s *Store) ScheduledPost(ctx context.Context, userID, id int) (*ScheduledPost, error) {
	return scanScheduled(s.q.QueryRow(ctx, `SELECT `+scheduledCols+` FROM "ScheduledPost" sp WHERE sp."id" = $1 AND sp."userId" = $2`, id, userID))
}

func (s *Store) ListScheduledPosts(ctx context.Context, userID int) ([]ScheduledPost, error) {
	rows, err := s.q.Query(ctx, `SELECT `+scheduledCols+` FROM "ScheduledPost" sp WHERE sp."userId" = $1
		ORDER BY sp."scheduledAt" DESC, sp."id" DESC`, userID)
	if err != nil {
		return nil, err
	}
	return collectScheduled(rows)
}

// ScheduledPostEdit holds the fields a user may change; nil = unchanged.
type ScheduledPostEdit struct {
	Text        *string
	Title       *string
	Subreddit   *string
	ScheduledAt *time.Time
}

// UpdateScheduledPost edits a post that has not started publishing. Editing
// a failed post puts it back in the queue with a fresh attempt count. The
// status guard makes the edit lose cleanly against a scheduler that has
// already claimed the row: it returns nil, nil in that case.
func (s *Store) UpdateScheduledPost(ctx context.Context, userID, id int, e ScheduledPostEdit) (*ScheduledPost, error) {
	var at *time.Time
	if e.ScheduledAt != nil {
		t := utc(*e.ScheduledAt)
		at = &t
	}
	var gotID int
	err := s.q.QueryRow(ctx, `UPDATE "ScheduledPost" SET
			"text" = COALESCE($3, "text"),
			"title" = COALESCE($4, "title"),
			"subreddit" = COALESCE($5, "subreddit"),
			"scheduledAt" = COALESCE($6, "scheduledAt"),
			"nextAttemptAt" = COALESCE($6, "scheduledAt"),
			"status" = 'scheduled', "attempts" = 0, "lastError" = NULL, "updatedAt" = $7
		WHERE "id" = $1 AND "userId" = $2 AND "status" IN ('scheduled','failed') RETURNING "id"`,
		id, userID, e.Text, e.Title, e.Subreddit, at, utc(time.Now())).Scan(&gotID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.ScheduledPost(ctx, userID, id)
}

// DeleteScheduledPost removes a post that is queued, failed or a draft. It
// returns false when the row is missing or already publishing/published.
func (s *Store) DeleteScheduledPost(ctx context.Context, userID, id int) (bool, error) {
	tag, err := s.q.Exec(ctx, `DELETE FROM "ScheduledPost" WHERE "id" = $1 AND "userId" = $2 AND "status" IN ('scheduled','failed','draft')`, id, userID)
	return tag.RowsAffected() > 0, err
}

// CountDrafts returns how many drafts the user has saved.
func (s *Store) CountDrafts(ctx context.Context, userID int) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*)::int FROM "ScheduledPost" WHERE "userId" = $1 AND "status" = 'draft'`, userID).Scan(&n)
	return n, err
}

// ClaimDuePosts atomically moves up to `limit` due posts from scheduled to
// publishing and returns them. FOR UPDATE SKIP LOCKED means concurrent
// schedulers (other instances) never claim the same row; the status change
// is committed before any publishing starts.
func (s *Store) ClaimDuePosts(ctx context.Context, now time.Time, limit int) ([]ScheduledPost, error) {
	now = utc(now)
	rows, err := s.q.Query(ctx, `WITH due AS (
			SELECT "id" FROM "ScheduledPost"
			WHERE "status" = 'scheduled' AND "nextAttemptAt" <= $1
			ORDER BY "nextAttemptAt", "id"
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE "ScheduledPost" sp SET "status" = 'publishing', "lockedAt" = $1, "attempts" = sp."attempts" + 1, "updatedAt" = $1
		FROM due WHERE sp."id" = due."id"
		RETURNING `+scheduledCols, now, limit)
	if err != nil {
		return nil, err
	}
	return collectScheduled(rows)
}

func (s *Store) ScheduledMedia(ctx context.Context, postID int) ([]Media, error) {
	rows, err := s.q.Query(ctx, `SELECT "filename","mimeType","data" FROM "ScheduledPostMedia"
		WHERE "scheduledPostId" = $1 ORDER BY "position"`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Media
	for rows.Next() {
		var m Media
		if err := rows.Scan(&m.Filename, &m.MimeType, &m.Data); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkScheduledPublished records the history row and closes the scheduled
// post in one transaction.
func (s *Store) MarkScheduledPublished(ctx context.Context, p ScheduledPost, shareText, platformLabel, postID string, now time.Time) error {
	return s.InTx(ctx, func(tx *Store) error {
		shareID, err := tx.CreateShare(ctx, p.UserID, shareText, platformLabel, postID)
		if err != nil {
			return err
		}
		var pid *string
		if postID != "" {
			pid = &postID
		}
		_, err = tx.q.Exec(ctx, `UPDATE "ScheduledPost" SET "status" = 'published', "publishedAt" = $2, "postId" = $3,
			"shareId" = $4, "lastError" = NULL, "lockedAt" = NULL, "updatedAt" = $2
			WHERE "id" = $1 AND "status" = 'publishing'`, p.ID, utc(now), pid, shareID)
		return err
	})
}

// RetryScheduledPost puts a failed attempt back in the queue.
func (s *Store) RetryScheduledPost(ctx context.Context, id int, lastError string, next time.Time) error {
	_, err := s.q.Exec(ctx, `UPDATE "ScheduledPost" SET "status" = 'scheduled', "nextAttemptAt" = $2, "lastError" = $3,
		"lockedAt" = NULL, "updatedAt" = $4 WHERE "id" = $1 AND "status" = 'publishing'`, id, utc(next), lastError, utc(time.Now()))
	return err
}

// FailScheduledPost gives up on a post.
func (s *Store) FailScheduledPost(ctx context.Context, id int, lastError string) error {
	_, err := s.q.Exec(ctx, `UPDATE "ScheduledPost" SET "status" = 'failed', "lastError" = $2, "lockedAt" = NULL, "updatedAt" = $3
		WHERE "id" = $1 AND "status" = 'publishing'`, id, lastError, utc(time.Now()))
	return err
}

// FailStalePublishing handles rows left in "publishing" by an instance that
// died mid-publish. They are failed, not retried: the platform may already
// have the post, and retrying could publish it twice.
func (s *Store) FailStalePublishing(ctx context.Context, lockedBefore time.Time, message string) (int64, error) {
	tag, err := s.q.Exec(ctx, `UPDATE "ScheduledPost" SET "status" = 'failed', "lastError" = $2, "lockedAt" = NULL, "updatedAt" = $3
		WHERE "status" = 'publishing' AND "lockedAt" < $1`, utc(lockedBefore), message, utc(time.Now()))
	return tag.RowsAffected(), err
}
