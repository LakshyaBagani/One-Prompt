package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
)

// Upload caps per request (multer allowed more, but buffered it all in memory).
const (
	linkedinUploadMax = 200 << 20
	xUploadMax        = 25 << 20
	threadsUploadMax  = 170 << 20
	igUploadMax       = 90 << 20
)

// GET /access/<platform>/login: redirect to the provider's consent page.
// The state ("<platform>:...") tells the frontend which provider called back.
func (s *Server) oauthLogin(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.appFor(platform).Configured() {
			// Back to the dashboard, which shows error_description as a toast.
			q := url.Values{"error": {"not_configured"}, "error_description": {publish.Names[platform] + " is not set up on this server yet (missing OAuth app credentials)."}}
			http.Redirect(w, r, s.Cfg.ClientURL+"/dashboard?"+q.Encode(), http.StatusFound)
			return
		}
		u, err := s.OAuth.AuthURL(platform)
		if err != nil {
			fail(w, http.StatusInternalServerError, publish.Names[platform]+" Auth Failed")
			return
		}
		http.Redirect(w, r, u, http.StatusFound)
	}
}

func (s *Server) appFor(platform string) config.OAuthApp {
	switch platform {
	case oauth.LinkedIn:
		return s.Cfg.LinkedIn
	case oauth.X:
		return s.Cfg.X
	case oauth.Threads:
		return s.Cfg.Threads
	case oauth.Instagram:
		return s.Cfg.Instagram
	default:
		return s.Cfg.Reddit
	}
}

// checkState validates the OAuth state when the frontend sends it back.
// It is required for X, whose PKCE verifier is derived from it.
func (s *Server) checkState(w http.ResponseWriter, r *http.Request, platform string, required bool) (string, bool) {
	state := r.URL.Query().Get("state")
	if state == "" {
		if required {
			fail(w, http.StatusBadRequest, "Missing OAuth state")
			return "", false
		}
		return "", true
	}
	if err := s.OAuth.CheckState(platform, state); err != nil {
		fail(w, http.StatusBadRequest, "Invalid or expired OAuth state. Please try connecting again.")
		return "", false
	}
	return state, true
}

// providerFail answers a failed provider call with 500 and a readable message.
func (s *Server) providerFail(w http.ResponseWriter, platform string, err error, fallback string) {
	s.Log.Warn("provider call failed", "platform", platform, "err", err)
	fail(w, http.StatusInternalServerError, oauth.Describe(err, fallback))
}

// writePublishError maps a publish error to the Node response.
func (s *Server) writePublishError(w http.ResponseWriter, r *http.Request, err error) {
	var pe *publish.Error
	if errors.As(err, &pe) {
		fail(w, pe.Status, pe.Message)
		return
	}
	s.internal(w, r, err)
}

// ------------------------------------------------------------- LinkedIn

// GET /access/linkedin/token?code=
func (s *Server) linkedinToken(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	code := r.URL.Query().Get("code")
	if code == "" {
		fail(w, http.StatusBadRequest, "Missing authorization code")
		return
	}
	if _, ok := s.checkState(w, r, oauth.LinkedIn, false); !ok {
		return
	}
	tok, err := s.OAuth.ExchangeLinkedIn(r.Context(), code)
	if err != nil {
		s.providerFail(w, oauth.LinkedIn, err, "LinkedIn authorization failed")
		return
	}
	if err := s.Store.UpsertLinkedinToken(r.Context(), uid, tok.AccessToken, tok.ExpiresAt); err != nil {
		s.internal(w, r, err)
		return
	}
	// A reconnect may be a different LinkedIn member: drop the stored
	// profile so /linkedin/info (called next by the frontend) fetches it again.
	if old, err := s.Store.LinkedinData(r.Context(), uid); err == nil && old != nil {
		if _, err := s.Store.DeleteLinkedinDataOnly(r.Context(), uid); err != nil {
			s.internal(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "response": tok.Raw})
}

// POST /access/linkedin/info {accessToken}: resolve and store the member URN.
func (s *Server) linkedinInfo(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	accessToken := str(b, "accessToken")
	if accessToken == "" {
		failErr(w, http.StatusBadRequest, "Missing access token")
		return
	}
	uid := userID(r)
	existing, err := s.Store.LinkedinData(r.Context(), uid)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if existing != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "existingUser": existing})
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, publish.LinkedInMeURL, nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("X-Restli-Protocol-Version", "2.0.0")
	info, _, err := oauth.Do(s.OAuth.HTTP(), req, "LinkedIn profile lookup failed")
	if err != nil {
		s.Log.Warn("linkedin userinfo failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": oauth.Describe(err, "LinkedIn profile lookup failed"), "msg": "Not found"})
		return
	}
	d := db.LinkedinData{URN: "urn:li:person:" + oauth.Str(info, "sub"), Email: oauth.Str(info, "email"), UserID: uid}
	if p := oauth.Str(info, "picture"); p != "" {
		d.Picture = &p
	}
	if n := oauth.Str(info, "name"); n != "" {
		d.Name = &n
	}
	created, err := s.Store.CreateLinkedinData(r.Context(), d)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "linkedinData": created})
}

// linkedinUserQuota is the user + plan check of linkdinController.ts, which
// answers with {error} bodies.
func (s *Server) linkedinUserQuota(w http.ResponseWriter, r *http.Request) bool {
	user, err := s.Store.UserByID(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return false
	}
	if user == nil {
		failErr(w, http.StatusBadRequest, "User not found")
		return false
	}
	if qe := publish.QuotaError(user); qe != nil {
		failErr(w, qe.Status, qe.Message)
		return false
	}
	return true
}

// POST /access/linkedin/textShare {text}
func (s *Server) linkedinTextShare(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok || !s.linkedinUserQuota(w, r) {
		return
	}
	res, err := s.Publisher.Publish(r.Context(), oauth.LinkedIn, publish.Request{UserID: userID(r), Text: str(b, "text")})
	if err != nil {
		s.writePublishError(w, r, err)
		return
	}
	if !s.recordShare(w, r, res) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res.Data})
}

// POST /access/linkedin/imgVideoShare multipart {caption, files[]}
func (s *Server) linkedinMediaShare(w http.ResponseWriter, r *http.Request) {
	f, ok := readForm(w, r, linkedinUploadMax)
	if !ok || !s.linkedinUserQuota(w, r) {
		return
	}
	if len(f.files) == 0 {
		fail(w, http.StatusBadRequest, "No files found")
		return
	}
	res, err := s.Publisher.Publish(r.Context(), oauth.LinkedIn, publish.Request{UserID: userID(r), Text: f.get("caption"), Files: f.files})
	if err != nil {
		s.writePublishError(w, r, err)
		return
	}
	if !s.recordShare(w, r, res) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Post share successfully", "post": res.Data})
}

// GET /access/linkedin/status
func (s *Server) linkedinStatus(w http.ResponseWriter, r *http.Request) {
	tok, err := s.Store.LinkedinToken(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if tok == nil {
		fail(w, http.StatusNotFound, "User not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "status": !tok.ExpiresAt.Before(s.now())})
}

// recordShare stores the history row for a post-now publish.
func (s *Server) recordShare(w http.ResponseWriter, r *http.Request, res *publish.Result) bool {
	if _, err := s.Store.CreateShare(r.Context(), userID(r), res.ShareText, res.Label, res.PostID); err != nil {
		s.internal(w, r, err)
		return false
	}
	return true
}

// -------------------------------------------------------------------- X

// GET|POST /access/twitter/token?code=&state=
func (s *Server) twitterToken(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if code == "" {
		fail(w, http.StatusBadRequest, "Missing authorization code")
		return
	}
	state, ok := s.checkState(w, r, oauth.X, true)
	if !ok {
		return
	}
	tok, err := s.OAuth.ExchangeX(r.Context(), code, state)
	if err != nil {
		s.providerFail(w, oauth.X, err, "X authorization failed")
		return
	}
	exp := tok.ExpiresAt
	if exp.IsZero() {
		exp = s.now().Add(2 * time.Hour)
	}
	if err := s.Store.UpsertTwitterToken(r.Context(), userID(r), tok.AccessToken, tok.RefreshToken, exp); err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Access token generated successfully"})
}

// POST /access/twitter/shareTweet {text} and
// POST /access/twitter/shareImgWithTweet multipart {text, files[]}
func (s *Server) twitterShare(withMedia bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req publish.Request
		if withMedia {
			f, ok := readForm(w, r, xUploadMax)
			if !ok {
				return
			}
			req = publish.Request{Text: f.get("text"), Files: f.files}
		} else {
			b, ok := readJSON(w, r)
			if !ok {
				return
			}
			req = publish.Request{Text: str(b, "text")}
		}
		uid := userID(r)
		req.UserID = uid
		tok, err := s.Store.TwitterToken(r.Context(), uid)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		user, err := s.Store.UserByID(r.Context(), uid)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if user == nil || tok == nil {
			fail(w, http.StatusNotFound, "User not found")
			return
		}
		if qe := publish.QuotaError(user); qe != nil {
			fail(w, qe.Status, qe.Message)
			return
		}
		if withMedia && len(req.Files) == 0 {
			fail(w, http.StatusBadRequest, "No files provided")
			return
		}
		res, err := s.Publisher.Publish(r.Context(), oauth.X, req)
		if err != nil {
			s.writePublishError(w, r, err)
			return
		}
		if !s.recordShare(w, r, res) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res.Data})
	}
}

// GET /access/twitter/status (new; X tokens refresh, so only validity matters)
func (s *Server) twitterStatus(w http.ResponseWriter, r *http.Request) {
	tok, err := s.Store.TwitterToken(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if tok == nil {
		fail(w, http.StatusNotFound, "User not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connected": tok.Valid, "username": nil, "expiresAt": nil})
}

// --------------------------------------------- Threads, Instagram, Reddit

// GET /access/<platform>/token?code=&state=
func (s *Server) socialToken(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code == "" {
			fail(w, http.StatusBadRequest, "Missing authorization code")
			return
		}
		if _, ok := s.checkState(w, r, platform, false); !ok {
			return
		}
		name := publish.Names[platform]
		acct, err := s.connectSocial(r, platform, code)
		if err != nil {
			s.providerFail(w, platform, err, name+" authorization failed")
			return
		}
		if err := s.Store.UpsertSocialAccount(r.Context(), *acct); err != nil {
			s.internal(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": name + " connected successfully", "username": acct.Username})
	}
}

// connectSocial exchanges the code and looks up the account id and name.
func (s *Server) connectSocial(r *http.Request, platform, code string) (*db.SocialAccount, error) {
	ctx := r.Context()
	acct := &db.SocialAccount{UserID: userID(r), Platform: platform}
	switch platform {
	case oauth.Threads:
		tok, err := s.OAuth.ExchangeThreads(ctx, code)
		if err != nil {
			return nil, err
		}
		me, err := s.graphGet(r, oauth.ThreadsGraphURL+"/"+s.Cfg.ThreadsGraphVersion+"/me", tok.AccessToken, "id,username", "Threads authorization failed")
		if err != nil {
			return nil, err
		}
		acct.ExternalID = firstNonEmpty(oauth.Str(me, "id"), tok.UserID)
		acct.Username = optional(oauth.Str(me, "username"))
		acct.AccessToken, acct.ExpiresAt = tok.AccessToken, timePtr(tok.ExpiresAt)
	case oauth.Instagram:
		tok, err := s.OAuth.ExchangeInstagram(ctx, code)
		if err != nil {
			return nil, err
		}
		// user_id is the professional account id that /media and
		// /media_publish need; id is only app-scoped.
		me, err := s.graphGet(r, oauth.InstagramGraphURL+"/"+s.Cfg.InstagramGraphVersion+"/me", tok.AccessToken, "user_id,username,account_type", "Instagram authorization failed")
		if err != nil {
			return nil, err
		}
		acct.ExternalID = firstNonEmpty(oauth.Str(me, "user_id"), tok.UserID, oauth.Str(me, "id"))
		acct.Username = optional(oauth.Str(me, "username"))
		acct.AccessToken, acct.ExpiresAt = tok.AccessToken, timePtr(tok.ExpiresAt)
	case oauth.Reddit:
		tok, err := s.OAuth.ExchangeReddit(ctx, code)
		if err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, publish.RedditMeURL, nil)
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		me, _, err := oauth.Do(s.OAuth.RedditHTTP(), req, "Reddit authorization failed")
		if err != nil {
			return nil, err
		}
		acct.ExternalID = oauth.Str(me, "id")
		acct.Username = optional(oauth.Str(me, "name"))
		acct.AccessToken = tok.AccessToken
		acct.RefreshToken = optional(tok.RefreshToken)
		exp := tok.ExpiresAt
		if exp.IsZero() {
			exp = s.now().Add(time.Hour)
		}
		acct.ExpiresAt = &exp
	}
	if acct.ExternalID == "" {
		return nil, &oauth.ProviderError{Status: 502, Message: publish.Names[platform] + " did not return an account id"}
	}
	return acct, nil
}

func (s *Server) graphGet(r *http.Request, endpoint, token, fields, fallback string) (map[string]any, error) {
	q := url.Values{"fields": {fields}, "access_token": {token}}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint+"?"+q.Encode(), nil)
	out, _, err := oauth.Do(s.OAuth.HTTP(), req, fallback)
	return out, err
}

// POST /access/<platform>/share
//
//	threads:   multipart {text, files[]} (images optional)
//	instagram: multipart {caption, files[]} (at least one JPEG)
//	reddit:    JSON {subreddit, title, text?, url?}
func (s *Server) socialShare(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		max := int64(threadsUploadMax)
		if platform == oauth.Instagram {
			max = igUploadMax
		}
		f, ok := readForm(w, r, max)
		if !ok {
			return
		}
		uid := userID(r)
		user, err := s.Store.UserByID(r.Context(), uid)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if user == nil {
			fail(w, http.StatusNotFound, "User not found")
			return
		}
		if qe := publish.QuotaError(user); qe != nil {
			fail(w, qe.Status, qe.Message)
			return
		}
		req := publish.Request{UserID: uid, Files: f.files}
		switch platform {
		case oauth.Threads:
			req.Text = f.get("text")
		case oauth.Instagram:
			req.Text = f.get("caption")
		case oauth.Reddit:
			req.Text, req.Title, req.Subreddit, req.URL = f.get("text"), f.get("title"), f.get("subreddit"), f.get("url")
		}
		res, err := s.Publisher.Publish(r.Context(), platform, req)
		if err != nil {
			s.writePublishError(w, r, err)
			return
		}
		if !s.recordShare(w, r, res) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Posted to " + publish.Names[platform], "data": res.Data})
	}
}

// GET /access/<platform>/status
func (s *Server) socialStatus(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		acct, err := s.Store.SocialAccount(r.Context(), userID(r), platform)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if acct == nil {
			fail(w, http.StatusNotFound, "User not found")
			return
		}
		out := map[string]any{"success": true}
		exp := acct.ExpiresAt
		if platform == oauth.Reddit {
			exp = nil // Reddit tokens refresh; validity is what matters
		}
		for k, v := range s.connectionState(acct.Valid, exp, acct.Username) {
			out[k] = v
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// DELETE /access/<platform>/disconnect
func (s *Server) disconnect(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := userID(r)
		name := publish.Names[platform]
		removed := false
		var err error
		switch platform {
		case oauth.LinkedIn:
			removed, err = s.Store.DeleteLinkedin(r.Context(), uid)
		case oauth.X:
			var tok *db.TwitterToken
			if tok, err = s.Store.DeleteTwitter(r.Context(), uid); err == nil && tok != nil {
				removed = true
				go s.revoke(platform, tok.RefreshToken, "refresh_token")
			}
		default:
			var acct *db.SocialAccount
			if acct, err = s.Store.DeleteSocialAccount(r.Context(), uid, platform); err == nil && acct != nil {
				removed = true
				if platform == oauth.Reddit && acct.RefreshToken != nil {
					go s.revoke(platform, *acct.RefreshToken, "refresh_token")
				}
			}
		}
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if !removed {
			fail(w, http.StatusNotFound, "No "+name+" connection found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": name + " disconnected"})
	}
}

// revoke tells the provider to drop a token (best effort, after disconnect).
func (s *Server) revoke(platform, token, hint string) {
	ctx, cancel := contextWithTimeout(15 * time.Second)
	defer cancel()
	var err error
	if platform == oauth.X {
		err = s.OAuth.RevokeX(ctx, token, hint)
	} else {
		err = s.OAuth.RevokeReddit(ctx, token, hint)
	}
	if err != nil {
		s.Log.Warn("token revoke failed", "platform", platform, "err", err)
	}
}

// ---------------------------------------------------------------- helpers

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

