package publish

import (
	"context"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
)

// refreshMargin: refresh short-lived tokens a minute before they expire.
const refreshMargin = time.Minute

// linkedinAccount loads the LinkedIn connection and enforces the Node checks.
func (s *Service) linkedinAccount(ctx context.Context, userID int) (*db.LinkedinToken, *db.LinkedinData, error) {
	tok, err := s.Store.LinkedinToken(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	data, err := s.Store.LinkedinData(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	if tok == nil || data == nil {
		return nil, nil, fail(404, "No LinkedIn record found")
	}
	if !tok.Valid {
		return nil, nil, fail(401, "LinkedIn access token is invalid. Please reconnect your account.")
	}
	if !s.now().Before(tok.ExpiresAt) {
		if err := s.Store.InvalidateLinkedinToken(ctx, userID); err != nil {
			return nil, nil, err
		}
		return nil, nil, fail(401, "LinkedIn access token has expired. Please reconnect your account.")
	}
	return tok, data, nil
}

// xAccessToken returns a usable X token, refreshing it under a row lock
// when it is about to expire. X refresh tokens are single-use, so the lock
// stops two concurrent publishes from spending the same one.
func (s *Service) xAccessToken(ctx context.Context, userID int) (string, error) {
	tok, err := s.Store.TwitterToken(ctx, userID)
	if err != nil {
		return "", err
	}
	if tok == nil {
		return "", fail(404, "User not found")
	}
	if s.now().Add(refreshMargin).Before(tok.ExpiresAt) {
		return tok.AccessToken, nil
	}
	var access string
	err = s.Store.InTx(ctx, func(tx *db.Store) error {
		locked, err := tx.TwitterTokenForUpdate(ctx, userID)
		if err != nil {
			return err
		}
		if locked == nil {
			return fail(404, "User not found")
		}
		if s.now().Add(refreshMargin).Before(locked.ExpiresAt) { // refreshed by someone else meanwhile
			access = locked.AccessToken
			return nil
		}
		fresh, err := s.OAuth.RefreshX(ctx, locked.RefreshToken)
		if err != nil {
			return &refreshFailed{err}
		}
		refresh := fresh.RefreshToken
		if refresh == "" {
			refresh = locked.RefreshToken
		}
		exp := fresh.ExpiresAt
		if exp.IsZero() {
			exp = s.now().Add(2 * time.Hour)
		}
		if err := tx.UpsertTwitterToken(ctx, userID, fresh.AccessToken, refresh, exp); err != nil {
			return err
		}
		access = fresh.AccessToken
		return nil
	})
	if rf, ok := err.(*refreshFailed); ok {
		s.Log.Warn("x token refresh failed", "user_id", userID, "err", rf.err)
		_ = s.Store.InvalidateTwitterToken(ctx, userID)
		return "", fail(401, "X access token could not be refreshed ("+oauth.Describe(rf.err, "refresh failed")+"). Please reconnect your account.")
	}
	return access, err
}

type refreshFailed struct{ err error }

func (r *refreshFailed) Error() string { return r.err.Error() }

// metaAccount loads a Threads/Instagram connection. Long-lived tokens last
// 60 days; they are refreshed when they expire within a week and are at
// least a day old (Meta refuses younger tokens).
func (s *Service) metaAccount(ctx context.Context, userID int, platform string) (*db.SocialAccount, error) {
	acct, err := s.Store.SocialAccount(ctx, userID, platform)
	if err != nil {
		return nil, err
	}
	name := Names[platform]
	if acct == nil {
		return nil, fail(404, "No "+name+" record found")
	}
	if !acct.Valid || (acct.ExpiresAt != nil && !s.now().Before(*acct.ExpiresAt)) {
		if err := s.Store.InvalidateSocialAccount(ctx, acct.ID); err != nil {
			return nil, err
		}
		return nil, fail(401, name+" access token has expired. Please reconnect your account.")
	}
	if NeedsMetaRefresh(acct, s.now()) {
		if fresh, err := s.RefreshMetaAccount(ctx, acct); err != nil {
			// The current token still works; keep going and try again later.
			s.Log.Warn("meta token refresh failed", "platform", platform, "user_id", userID, "err", err)
		} else {
			acct = fresh
		}
	}
	return acct, nil
}

// NeedsMetaRefresh reports whether a Threads/Instagram token should be
// refreshed now.
func NeedsMetaRefresh(a *db.SocialAccount, now time.Time) bool {
	if a.ExpiresAt == nil {
		return false
	}
	return a.ExpiresAt.Before(now.Add(7*24*time.Hour)) && now.Sub(a.GeneratedAt) > 24*time.Hour
}

// RefreshMetaAccount refreshes a Threads/Instagram token under a row lock
// and stores it. The maintenance job calls it too, so idle accounts do not
// silently expire.
func (s *Service) RefreshMetaAccount(ctx context.Context, a *db.SocialAccount) (*db.SocialAccount, error) {
	var out *db.SocialAccount
	err := s.Store.InTx(ctx, func(tx *db.Store) error {
		locked, err := tx.SocialAccountForUpdate(ctx, a.UserID, a.Platform)
		if err != nil || locked == nil {
			return err
		}
		if !NeedsMetaRefresh(locked, s.now()) {
			out = locked
			return nil
		}
		var fresh *oauth.Token
		if a.Platform == oauth.Threads {
			fresh, err = s.OAuth.RefreshThreads(ctx, locked.AccessToken)
		} else {
			fresh, err = s.OAuth.RefreshInstagram(ctx, locked.AccessToken)
		}
		if err != nil {
			return err
		}
		if fresh.AccessToken == "" {
			return &oauth.ProviderError{Status: 502, Message: "refresh returned no token"}
		}
		exp := fresh.ExpiresAt
		if err := tx.UpdateSocialTokens(ctx, locked.ID, fresh.AccessToken, nil, &exp); err != nil {
			return err
		}
		out, err = tx.SocialAccount(ctx, a.UserID, a.Platform)
		return err
	})
	return out, err
}

// redditAccessToken returns a usable Reddit token (they last one hour),
// refreshing it under a row lock when needed.
func (s *Service) redditAccessToken(ctx context.Context, userID int) (*db.SocialAccount, string, error) {
	acct, err := s.Store.SocialAccount(ctx, userID, oauth.Reddit)
	if err != nil {
		return nil, "", err
	}
	if acct == nil {
		return nil, "", fail(404, "No Reddit record found")
	}
	if !acct.Valid {
		return nil, "", fail(401, "Reddit access token is invalid. Please reconnect your account.")
	}
	if acct.ExpiresAt != nil && s.now().Add(refreshMargin).Before(*acct.ExpiresAt) {
		return acct, acct.AccessToken, nil
	}
	var access string
	err = s.Store.InTx(ctx, func(tx *db.Store) error {
		locked, err := tx.SocialAccountForUpdate(ctx, userID, oauth.Reddit)
		if err != nil {
			return err
		}
		if locked == nil {
			return fail(404, "No Reddit record found")
		}
		if locked.ExpiresAt != nil && s.now().Add(refreshMargin).Before(*locked.ExpiresAt) {
			access = locked.AccessToken
			return nil
		}
		if locked.RefreshToken == nil || *locked.RefreshToken == "" {
			return fail(401, "Reddit refresh token missing. Please reconnect your account.")
		}
		fresh, err := s.OAuth.RefreshReddit(ctx, *locked.RefreshToken)
		if err != nil {
			return &refreshFailed{err}
		}
		exp := fresh.ExpiresAt
		if exp.IsZero() {
			exp = s.now().Add(time.Hour)
		}
		var refresh *string
		if fresh.RefreshToken != "" && fresh.RefreshToken != *locked.RefreshToken {
			refresh = &fresh.RefreshToken
		}
		if err := tx.UpdateSocialTokens(ctx, locked.ID, fresh.AccessToken, refresh, &exp); err != nil {
			return err
		}
		access = fresh.AccessToken
		return nil
	})
	if rf, ok := err.(*refreshFailed); ok {
		s.Log.Warn("reddit token refresh failed", "user_id", userID, "err", rf.err)
		_ = s.Store.InvalidateSocialAccount(ctx, acct.ID)
		return nil, "", fail(401, "Reddit access token could not be refreshed ("+oauth.Describe(rf.err, "refresh failed")+"). Please reconnect your account.")
	}
	return acct, access, err
}
