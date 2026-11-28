package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier is satisfied by both the pool and a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store runs queries against the pool, or against a transaction inside InTx.
type Store struct {
	pool *pgxpool.Pool
	q    Querier
}

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool, q: pool} }

// Pool exposes the pool (health checks, tests).
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// InTx runs fn inside a transaction; the Store passed to fn uses it.
func (s *Store) InTx(ctx context.Context, fn func(tx *Store) error) error {
	if _, nested := s.q.(pgx.Tx); nested {
		return fn(s)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck
	if err := fn(&Store{pool: s.pool, q: tx}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ErrUniqueViolation is returned when an insert hits a unique index.
var ErrUniqueViolation = errors.New("unique violation")

func mapErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %s", ErrUniqueViolation, pgErr.ConstraintName)
	}
	return err
}

func utc(t time.Time) time.Time { return t.UTC() }

// ---------------------------------------------------------------- users

const userCols = `"id","email","password","name","isVerified","OTPCode","Subscription","FreeCount"`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Password, &u.Name, &u.IsVerified, &u.OTPCode, &u.Subscription, &u.FreeCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.q.QueryRow(ctx, `SELECT `+userCols+` FROM "User" WHERE "email" = $1`, email))
}

func (s *Store) UserByID(ctx context.Context, id int) (*User, error) {
	return scanUser(s.q.QueryRow(ctx, `SELECT `+userCols+` FROM "User" WHERE "id" = $1`, id))
}

// CreateUser inserts a user with the Prisma defaults (OTPCode "", FREE plan).
func (s *Store) CreateUser(ctx context.Context, name, email, passwordHash string) (*User, error) {
	u, err := scanUser(s.q.QueryRow(ctx, `INSERT INTO "User" ("email","password","name","OTPCode")
		VALUES ($1,$2,$3,'') RETURNING `+userCols, email, passwordHash, name))
	return u, mapErr(err)
}

// SetOTP stores a verification code; false when no user has that email.
func (s *Store) SetOTP(ctx context.Context, email, code string) (bool, error) {
	tag, err := s.q.Exec(ctx, `UPDATE "User" SET "OTPCode" = $2 WHERE "email" = $1`, email, code)
	return tag.RowsAffected() > 0, err
}

func (s *Store) MarkVerified(ctx context.Context, email string) error {
	_, err := s.q.Exec(ctx, `UPDATE "User" SET "isVerified" = true, "OTPCode" = '' WHERE "email" = $1`, email)
	return err
}

func (s *Store) SetPassword(ctx context.Context, userID int, hash string) error {
	_, err := s.q.Exec(ctx, `UPDATE "User" SET "password" = $2 WHERE "id" = $1`, userID, hash)
	return err
}

// IncrementFreeCount bumps the plan usage counter atomically.
func (s *Store) IncrementFreeCount(ctx context.Context, userID int) (bool, error) {
	tag, err := s.q.Exec(ctx, `UPDATE "User" SET "FreeCount" = "FreeCount" + 1 WHERE "id" = $1`, userID)
	return tag.RowsAffected() > 0, err
}

// --------------------------------------------------------------- shares

func (s *Store) ListShares(ctx context.Context, userID int) ([]UserShare, error) {
	rows, err := s.q.Query(ctx, `SELECT "id","userId","text","platform","createdAt","postId"
		FROM "UserShare" WHERE "userId" = $1 ORDER BY "createdAt" DESC, "id" DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserShare{}
	for rows.Next() {
		var sh UserShare
		if err := rows.Scan(&sh.ID, &sh.UserID, &sh.Text, &sh.Platform, &sh.CreatedAt.Time, &sh.PostID); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// CreateShare records a published post. An empty postID is stored as NULL.
func (s *Store) CreateShare(ctx context.Context, userID int, text, platform, postID string) (int, error) {
	var pid *string
	if postID != "" {
		pid = &postID
	}
	var id int
	err := s.q.QueryRow(ctx, `INSERT INTO "UserShare" ("userId","text","platform","postId","createdAt")
		VALUES ($1,$2,$3,$4,$5) RETURNING "id"`, userID, text, platform, pid, utc(time.Now())).Scan(&id)
	return id, err
}

// ------------------------------------------------------------- linkedin

func (s *Store) LinkedinToken(ctx context.Context, userID int) (*LinkedinToken, error) {
	var t LinkedinToken
	err := s.q.QueryRow(ctx, `SELECT "id","userId","accessToken","valid","generatedAt","expiresAt"
		FROM "LinkedinAccessToken" WHERE "userId" = $1`, userID).
		Scan(&t.ID, &t.UserID, &t.AccessToken, &t.Valid, &t.GeneratedAt, &t.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

// UpsertLinkedinToken stores a fresh token and marks the connection valid.
func (s *Store) UpsertLinkedinToken(ctx context.Context, userID int, accessToken string, expiresAt time.Time) error {
	now := utc(time.Now())
	_, err := s.q.Exec(ctx, `INSERT INTO "LinkedinAccessToken" ("userId","accessToken","valid","generatedAt","expiresAt")
		VALUES ($1,$2,true,$3,$4)
		ON CONFLICT ("userId") DO UPDATE SET "accessToken" = EXCLUDED."accessToken", "valid" = true,
			"generatedAt" = EXCLUDED."generatedAt", "expiresAt" = EXCLUDED."expiresAt"`,
		userID, accessToken, now, utc(expiresAt))
	return mapErr(err)
}

func (s *Store) InvalidateLinkedinToken(ctx context.Context, userID int) error {
	_, err := s.q.Exec(ctx, `UPDATE "LinkedinAccessToken" SET "valid" = false WHERE "userId" = $1`, userID)
	return err
}

func (s *Store) LinkedinData(ctx context.Context, userID int) (*LinkedinData, error) {
	var d LinkedinData
	err := s.q.QueryRow(ctx, `SELECT "id","urn","email","picture","name","userId" FROM "linkedinData" WHERE "userId" = $1`, userID).
		Scan(&d.ID, &d.URN, &d.Email, &d.Picture, &d.Name, &d.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

func (s *Store) CreateLinkedinData(ctx context.Context, d LinkedinData) (*LinkedinData, error) {
	err := s.q.QueryRow(ctx, `INSERT INTO "linkedinData" ("urn","email","picture","name","userId")
		VALUES ($1,$2,$3,$4,$5) RETURNING "id"`, d.URN, d.Email, d.Picture, d.Name, d.UserID).Scan(&d.ID)
	return &d, mapErr(err)
}

// DeleteLinkedin removes the token and the stored profile.
func (s *Store) DeleteLinkedin(ctx context.Context, userID int) (bool, error) {
	t1, err := s.q.Exec(ctx, `DELETE FROM "LinkedinAccessToken" WHERE "userId" = $1`, userID)
	if err != nil {
		return false, err
	}
	t2, err := s.q.Exec(ctx, `DELETE FROM "linkedinData" WHERE "userId" = $1`, userID)
	return t1.RowsAffected()+t2.RowsAffected() > 0, err
}

// DeleteLinkedinDataOnly drops the stored profile (kept token).
func (s *Store) DeleteLinkedinDataOnly(ctx context.Context, userID int) (bool, error) {
	t, err := s.q.Exec(ctx, `DELETE FROM "linkedinData" WHERE "userId" = $1`, userID)
	return t.RowsAffected() > 0, err
}

// -------------------------------------------------------------- twitter

const twitterCols = `"id","userId","accessToken","refreshToken","valid","generatedAt","expiresAt"`

func scanTwitter(row pgx.Row) (*TwitterToken, error) {
	var t TwitterToken
	err := row.Scan(&t.ID, &t.UserID, &t.AccessToken, &t.RefreshToken, &t.Valid, &t.GeneratedAt, &t.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (s *Store) TwitterToken(ctx context.Context, userID int) (*TwitterToken, error) {
	return scanTwitter(s.q.QueryRow(ctx, `SELECT `+twitterCols+` FROM "TwitterAccessToken" WHERE "userId" = $1`, userID))
}

// TwitterTokenForUpdate locks the row until the transaction ends, so two
// publishes cannot spend the same (single-use) refresh token.
func (s *Store) TwitterTokenForUpdate(ctx context.Context, userID int) (*TwitterToken, error) {
	return scanTwitter(s.q.QueryRow(ctx, `SELECT `+twitterCols+` FROM "TwitterAccessToken" WHERE "userId" = $1 FOR UPDATE`, userID))
}

func (s *Store) UpsertTwitterToken(ctx context.Context, userID int, access, refresh string, expiresAt time.Time) error {
	now := utc(time.Now())
	_, err := s.q.Exec(ctx, `INSERT INTO "TwitterAccessToken" ("userId","accessToken","refreshToken","valid","generatedAt","expiresAt")
		VALUES ($1,$2,$3,true,$4,$5)
		ON CONFLICT ("userId") DO UPDATE SET "accessToken" = EXCLUDED."accessToken", "refreshToken" = EXCLUDED."refreshToken",
			"valid" = true, "generatedAt" = EXCLUDED."generatedAt", "expiresAt" = EXCLUDED."expiresAt"`,
		userID, access, refresh, now, utc(expiresAt))
	return mapErr(err)
}

func (s *Store) InvalidateTwitterToken(ctx context.Context, userID int) error {
	_, err := s.q.Exec(ctx, `UPDATE "TwitterAccessToken" SET "valid" = false WHERE "userId" = $1`, userID)
	return err
}

func (s *Store) DeleteTwitter(ctx context.Context, userID int) (*TwitterToken, error) {
	return scanTwitter(s.q.QueryRow(ctx, `DELETE FROM "TwitterAccessToken" WHERE "userId" = $1 RETURNING `+twitterCols, userID))
}

// ------------------------------------------------------ social accounts

const socialCols = `"id","userId","platform","externalId","username","accessToken","refreshToken","valid","generatedAt","expiresAt"`

func scanSocial(row pgx.Row) (*SocialAccount, error) {
	var a SocialAccount
	err := row.Scan(&a.ID, &a.UserID, &a.Platform, &a.ExternalID, &a.Username, &a.AccessToken, &a.RefreshToken, &a.Valid, &a.GeneratedAt, &a.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (s *Store) SocialAccount(ctx context.Context, userID int, platform string) (*SocialAccount, error) {
	return scanSocial(s.q.QueryRow(ctx, `SELECT `+socialCols+` FROM "SocialAccount" WHERE "userId" = $1 AND "platform" = $2`, userID, platform))
}

// SocialAccountForUpdate locks the row until the transaction ends.
func (s *Store) SocialAccountForUpdate(ctx context.Context, userID int, platform string) (*SocialAccount, error) {
	return scanSocial(s.q.QueryRow(ctx, `SELECT `+socialCols+` FROM "SocialAccount" WHERE "userId" = $1 AND "platform" = $2 FOR UPDATE`, userID, platform))
}

func (s *Store) SocialAccounts(ctx context.Context, userID int) ([]SocialAccount, error) {
	rows, err := s.q.Query(ctx, `SELECT `+socialCols+` FROM "SocialAccount" WHERE "userId" = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SocialAccount
	for rows.Next() {
		a, err := scanSocial(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// UpsertSocialAccount mirrors the Prisma upsert in utils/socialAccount.ts.
func (s *Store) UpsertSocialAccount(ctx context.Context, a SocialAccount) error {
	now := utc(time.Now())
	var exp *time.Time
	if a.ExpiresAt != nil {
		e := utc(*a.ExpiresAt)
		exp = &e
	}
	_, err := s.q.Exec(ctx, `INSERT INTO "SocialAccount" ("userId","platform","externalId","username","accessToken","refreshToken","valid","generatedAt","expiresAt")
		VALUES ($1,$2,$3,$4,$5,$6,true,$7,$8)
		ON CONFLICT ("userId","platform") DO UPDATE SET "externalId" = EXCLUDED."externalId", "username" = EXCLUDED."username",
			"accessToken" = EXCLUDED."accessToken", "refreshToken" = EXCLUDED."refreshToken", "valid" = true,
			"generatedAt" = EXCLUDED."generatedAt", "expiresAt" = EXCLUDED."expiresAt"`,
		a.UserID, a.Platform, a.ExternalID, a.Username, a.AccessToken, a.RefreshToken, now, exp)
	return err
}

// UpdateSocialTokens stores refreshed tokens. A nil refresh token keeps the
// current one (Reddit does not always return a new refresh token).
func (s *Store) UpdateSocialTokens(ctx context.Context, id int, access string, refresh *string, expiresAt *time.Time) error {
	var exp *time.Time
	if expiresAt != nil {
		e := utc(*expiresAt)
		exp = &e
	}
	_, err := s.q.Exec(ctx, `UPDATE "SocialAccount" SET "accessToken" = $2, "refreshToken" = COALESCE($3, "refreshToken"),
		"expiresAt" = $4, "generatedAt" = $5, "valid" = true WHERE "id" = $1`, id, access, refresh, exp, utc(time.Now()))
	return err
}

func (s *Store) InvalidateSocialAccount(ctx context.Context, id int) error {
	_, err := s.q.Exec(ctx, `UPDATE "SocialAccount" SET "valid" = false WHERE "id" = $1`, id)
	return err
}

func (s *Store) DeleteSocialAccount(ctx context.Context, userID int, platform string) (*SocialAccount, error) {
	return scanSocial(s.q.QueryRow(ctx, `DELETE FROM "SocialAccount" WHERE "userId" = $1 AND "platform" = $2 RETURNING `+socialCols, userID, platform))
}

// SocialAccountsNeedingRefresh lists Threads/Instagram tokens that expire
// before `before`, are still valid and are at least a day old (the Meta
// rule for refreshing long-lived tokens).
func (s *Store) SocialAccountsNeedingRefresh(ctx context.Context, platforms []string, now, before time.Time) ([]SocialAccount, error) {
	rows, err := s.q.Query(ctx, `SELECT `+socialCols+` FROM "SocialAccount"
		WHERE "platform" = ANY($1) AND "valid" AND "expiresAt" IS NOT NULL
		AND "expiresAt" > $2 AND "expiresAt" < $3 AND "generatedAt" < $4`,
		platforms, utc(now), utc(before), utc(now.Add(-24*time.Hour)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SocialAccount
	for rows.Next() {
		a, err := scanSocial(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// InvalidateExpiredTokens is the daily job of the Node server
// (utils/CronJob.ts): expired LinkedIn tokens and expired non-Reddit social
// tokens are marked invalid. Reddit tokens refresh, so expiry is ignored.
func (s *Store) InvalidateExpiredTokens(ctx context.Context, now time.Time) (int64, error) {
	t1, err := s.q.Exec(ctx, `UPDATE "LinkedinAccessToken" SET "valid" = false WHERE "expiresAt" < $1 AND "valid" = true`, utc(now))
	if err != nil {
		return 0, err
	}
	t2, err := s.q.Exec(ctx, `UPDATE "SocialAccount" SET "valid" = false
		WHERE "expiresAt" < $1 AND "valid" = true AND "platform" <> 'reddit'`, utc(now))
	if err != nil {
		return 0, err
	}
	return t1.RowsAffected() + t2.RowsAffected(), nil
}
