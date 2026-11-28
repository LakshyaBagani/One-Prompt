package httpapi

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
)

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// GET /access/general/allPosts: the post history.
func (s *Server) allPosts(w http.ResponseWriter, r *http.Request) {
	shares, err := s.Store.ListShares(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	msg := "User share response fetched successfully."
	if len(shares) == 0 {
		msg = "No user share found"
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "userShare": shares, "message": msg})
}

// POST /access/general/updatePostCount: one more post against the plan.
func (s *Server) updatePostCount(w http.ResponseWriter, r *http.Request) {
	ok, err := s.Store.IncrementFreeCount(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if !ok {
		failErr(w, http.StatusBadRequest, "User not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Post count updated successfully"})
}

// connectionState is utils/socialAccount.ts connectionStatus().
func (s *Server) connectionState(valid bool, expiresAt *time.Time, username *string) map[string]any {
	connected := valid && (expiresAt == nil || s.now().Before(*expiresAt))
	var exp any
	if expiresAt != nil {
		exp = db.Time{Time: *expiresAt}
	}
	return map[string]any{"connected": connected, "username": username, "expiresAt": exp}
}

var disconnected = map[string]any{"connected": false, "username": nil, "expiresAt": nil}

// GET /access/general/connections: every platform's state in one call.
func (s *Server) connections(w http.ResponseWriter, r *http.Request) {
	ctx, uid := r.Context(), userID(r)
	li, err := s.Store.LinkedinToken(ctx, uid)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	liData, err := s.Store.LinkedinData(ctx, uid)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	tw, err := s.Store.TwitterToken(ctx, uid)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	social, err := s.Store.SocialAccounts(ctx, uid)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := map[string]any{
		"linkedin": disconnected, "twitter": disconnected,
		"threads": disconnected, "instagram": disconnected, "reddit": disconnected,
	}
	if li != nil {
		var name *string
		if liData != nil {
			name = liData.Name
		}
		exp := li.ExpiresAt
		out["linkedin"] = s.connectionState(li.Valid, &exp, name)
	}
	if tw != nil {
		out["twitter"] = s.connectionState(tw.Valid, nil, nil) // X tokens refresh automatically
	}
	for _, a := range social {
		exp := a.ExpiresAt
		if a.Platform == oauth.Reddit {
			exp = nil
		}
		out[a.Platform] = s.connectionState(a.Valid, exp, a.Username)
	}
	// configured=false: this server has no OAuth app for the platform, so
	// the client shows it as not available yet instead of a connect button.
	for p, v := range out {
		state := maps.Clone(v.(map[string]any))
		state["configured"] = s.appFor(p).Configured()
		out[p] = state
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connections": out})
}

// ------------------------------------------------------------ scheduling

const scheduleUploadMax = 200 << 20

// hasConnection reports whether the user has connected platform.
func (s *Server) hasConnection(ctx context.Context, uid int, platform string) (bool, error) {
	switch platform {
	case oauth.LinkedIn:
		t, err := s.Store.LinkedinToken(ctx, uid)
		return t != nil, err
	case oauth.X:
		t, err := s.Store.TwitterToken(ctx, uid)
		return t != nil, err
	default:
		a, err := s.Store.SocialAccount(ctx, uid, platform)
		return a != nil, err
	}
}

// POST /access/general/schedule
// multipart or JSON: platform, text (or caption), scheduledAt (ISO 8601),
// subreddit and title (Reddit), files[].
func (s *Server) createScheduled(w http.ResponseWriter, r *http.Request) {
	f, ok := readForm(w, r, scheduleUploadMax)
	if !ok {
		return
	}
	platform := f.get("platform")
	if !publish.Known(platform) {
		fail(w, http.StatusBadRequest, "Unsupported platform: "+platform)
		return
	}
	at, err := time.Parse(time.RFC3339, f.get("scheduledAt"))
	if err != nil {
		fail(w, http.StatusBadRequest, "scheduledAt must be an ISO 8601 date-time, e.g. 2026-01-31T09:30:00.000Z")
		return
	}
	now := s.now()
	if !at.After(now) {
		fail(w, http.StatusBadRequest, "Cannot schedule posts for past dates or times. Please select a future date and time.")
		return
	}
	if at.After(now.AddDate(1, 0, 0)) {
		fail(w, http.StatusBadRequest, "Posts can be scheduled up to one year ahead")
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
	text := f.get("text")
	if text == "" {
		text = f.get("caption")
	}
	req := publish.Request{UserID: uid, Text: text, Title: f.get("title"), Subreddit: f.get("subreddit"), Files: f.files}
	if verr := publish.Validate(platform, req); verr != nil {
		fail(w, verr.Status, verr.Message)
		return
	}
	connected, err := s.hasConnection(r.Context(), uid, platform)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if !connected {
		fail(w, http.StatusBadRequest, "Connect your "+publish.Names[platform]+" account before scheduling a post")
		return
	}
	in := db.NewScheduledPost{UserID: uid, Platform: platform, Text: text, ScheduledAt: at}
	if platform == oauth.Reddit {
		in.Title, in.Subreddit = optional(req.Title), optional(publish.CleanSubreddit(req.Subreddit))
	}
	for _, file := range f.files {
		in.Media = append(in.Media, db.Media{Filename: file.Filename, MimeType: file.MimeType, Data: file.Data})
	}
	post, err := s.Store.CreateScheduledPost(r.Context(), in)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"success": true, "message": "Post scheduled", "scheduledPost": post.View()})
}

// maxDrafts caps the drafts one user keeps.
const maxDrafts = 100

// POST /access/general/drafts JSON {platform, text (or caption), title?, subreddit?}
// A draft is stored with the scheduled posts (status "draft"), so it shows
// in the history and can be deleted there, but the scheduler never claims
// it. It needs no connected account, and attachments are not kept.
func (s *Server) createDraft(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	platform := str(b, "platform")
	lim, known := publish.Limits[platform]
	if !known {
		fail(w, http.StatusBadRequest, "Unsupported platform: "+platform)
		return
	}
	text := str(b, "text")
	if text == "" {
		text = str(b, "caption")
	}
	title := str(b, "title")
	if auth.IsBlank(text) && (platform != oauth.Reddit || auth.IsBlank(title)) {
		fail(w, http.StatusBadRequest, "A draft needs some text")
		return
	}
	if auth.Len(text) > lim.Text {
		fail(w, http.StatusBadRequest, fmt.Sprintf("%s posts are limited to %d characters", publish.Names[platform], lim.Text))
		return
	}
	if lim.Title > 0 && auth.Len(title) > lim.Title {
		fail(w, http.StatusBadRequest, fmt.Sprintf("%s titles are limited to %d characters", publish.Names[platform], lim.Title))
		return
	}
	uid := userID(r)
	n, err := s.Store.CountDrafts(r.Context(), uid)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if n >= maxDrafts {
		fail(w, http.StatusBadRequest, fmt.Sprintf("You can keep up to %d drafts. Delete some in Post History first.", maxDrafts))
		return
	}
	in := db.NewScheduledPost{UserID: uid, Platform: platform, Text: text, ScheduledAt: s.now(), Status: db.StatusDraft}
	if platform == oauth.Reddit {
		in.Title, in.Subreddit = optional(title), optional(publish.CleanSubreddit(str(b, "subreddit")))
	}
	post, err := s.Store.CreateScheduledPost(r.Context(), in)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"success": true, "message": "Draft saved", "scheduledPost": post.View()})
}

// GET /access/general/scheduled
func (s *Server) listScheduled(w http.ResponseWriter, r *http.Request) {
	posts, err := s.Store.ListScheduledPosts(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	views := make([]map[string]any, 0, len(posts))
	for _, p := range posts {
		views = append(views, p.View())
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "scheduledPosts": views})
}

func pathID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	return id, err == nil && id > 0
}

// GET /access/general/scheduled/{id}
func (s *Server) getScheduled(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		fail(w, http.StatusNotFound, "Scheduled post not found")
		return
	}
	p, err := s.Store.ScheduledPost(r.Context(), userID(r), id)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if p == nil {
		fail(w, http.StatusNotFound, "Scheduled post not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "scheduledPost": p.View()})
}

// PATCH /access/general/scheduled/{id} JSON {text?, title?, subreddit?, scheduledAt?}
// Editing a failed post puts it back in the queue.
func (s *Server) updateScheduled(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		fail(w, http.StatusNotFound, "Scheduled post not found")
		return
	}
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	uid := userID(r)
	cur, err := s.Store.ScheduledPost(r.Context(), uid, id)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if cur == nil {
		fail(w, http.StatusNotFound, "Scheduled post not found")
		return
	}
	if cur.Status == db.StatusDraft {
		fail(w, http.StatusConflict, "Drafts cannot be changed here. Copy the text into a new post to publish it.")
		return
	}
	if cur.Status != db.StatusScheduled && cur.Status != db.StatusFailed {
		fail(w, http.StatusConflict, "This post is already "+cur.Status+" and can no longer be changed")
		return
	}
	var e db.ScheduledPostEdit
	req := publish.Request{UserID: uid, Text: cur.Text}
	if cur.Title != nil {
		req.Title = *cur.Title
	}
	if cur.Subreddit != nil {
		req.Subreddit = *cur.Subreddit
	}
	if _, has := b["text"]; has {
		t := str(b, "text")
		e.Text, req.Text = &t, t
	}
	if _, has := b["title"]; has && cur.Platform == oauth.Reddit {
		t := str(b, "title")
		e.Title, req.Title = &t, t
	}
	if _, has := b["subreddit"]; has && cur.Platform == oauth.Reddit {
		t := publish.CleanSubreddit(str(b, "subreddit"))
		e.Subreddit, req.Subreddit = &t, t
	}
	if v := str(b, "scheduledAt"); v != "" {
		at, err := time.Parse(time.RFC3339, v)
		if err != nil {
			fail(w, http.StatusBadRequest, "scheduledAt must be an ISO 8601 date-time")
			return
		}
		if !at.After(s.now()) {
			fail(w, http.StatusBadRequest, "Cannot schedule posts for past dates or times. Please select a future date and time.")
			return
		}
		e.ScheduledAt = &at
	} else if cur.Status == db.StatusFailed && !cur.ScheduledAt.After(s.now()) {
		// Retrying a failed post with no new time: publish it right away.
		at := s.now()
		e.ScheduledAt = &at
	}
	media, err := s.Store.ScheduledMedia(r.Context(), id)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	for _, m := range media {
		req.Files = append(req.Files, mediaFile(m))
	}
	if verr := publish.Validate(cur.Platform, req); verr != nil {
		fail(w, verr.Status, verr.Message)
		return
	}
	p, err := s.Store.UpdateScheduledPost(r.Context(), uid, id, e)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if p == nil { // claimed by the scheduler in the meantime
		fail(w, http.StatusConflict, "This post is being published and can no longer be changed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Scheduled post updated", "scheduledPost": p.View()})
}

// DELETE /access/general/scheduled/{id}
func (s *Server) deleteScheduled(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		fail(w, http.StatusNotFound, "Scheduled post not found")
		return
	}
	uid := userID(r)
	deleted, err := s.Store.DeleteScheduledPost(r.Context(), uid, id)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if !deleted {
		p, err := s.Store.ScheduledPost(r.Context(), uid, id)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if p == nil {
			fail(w, http.StatusNotFound, "Scheduled post not found")
			return
		}
		fail(w, http.StatusConflict, "This post is already "+p.Status+" and cannot be cancelled")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Scheduled post cancelled"})
}

// ---------------------------------------------------------------- health

// GET /health
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Pool().Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "degraded", "database": "unreachable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "database": "ok"})
}

func mediaFile(m db.Media) media.File {
	return media.File{Filename: m.Filename, MimeType: m.MimeType, Data: m.Data}
}
