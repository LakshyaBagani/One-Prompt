// Package httpapi is the REST API. Routes, request fields, status codes and
// JSON bodies follow the Node/Express server the frontend was written for.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/mail"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
)

// Server holds the dependencies of every handler.
type Server struct {
	Cfg       *config.Config
	Store     *db.Store
	Tokens    *auth.Tokens
	Mail      mail.Sender
	OAuth     *oauth.Client
	Publisher *publish.Service
	AI        *ai.Client // provider client (configuration checks)
	Engine    *ai.Engine // platform generators, gates and fix pass
	Media     *media.Store
	Log       *slog.Logger
	Now       func() time.Time

	authLimiter *rateLimiter
	aiLimiter   *rateLimiter
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Handler returns the full HTTP handler with middleware.
func (s *Server) Handler() http.Handler {
	s.authLimiter = newRateLimiter(s.Cfg.AuthRateLimitPerMinute, time.Minute)
	s.aiLimiter = newRateLimiter(s.Cfg.AIRateLimitPerMinute, time.Minute)

	mux := http.NewServeMux()
	limitedAuth := func(h http.HandlerFunc) http.Handler { return s.rateLimit(s.authLimiter, ipKey(s.Cfg.TrustProxy), h) }

	// Auth (routes/authRoute.ts)
	mux.HandleFunc("GET /auth/options", s.authOptions)
	mux.Handle("POST /auth/signup", limitedAuth(s.signup))
	mux.Handle("POST /auth/login", limitedAuth(s.login))
	mux.HandleFunc("POST /auth/logout", s.logout)
	mux.Handle("POST /auth/otp", limitedAuth(s.sendOTP))
	mux.Handle("POST /auth/verifyOTP", limitedAuth(s.verifyOTP))
	mux.Handle("POST /auth/resetPassword", limitedAuth(s.resetPassword))
	mux.Handle("GET /auth/me", s.protect(s.me))

	// LinkedIn (routes/linkedinRoute.ts)
	mux.HandleFunc("GET /access/linkedin/login", s.oauthLogin(oauth.LinkedIn))
	mux.Handle("GET /access/linkedin/token", s.protect(s.linkedinToken))
	mux.Handle("POST /access/linkedin/info", s.protect(s.linkedinInfo))
	mux.Handle("POST /access/linkedin/textShare", s.protect(s.linkedinTextShare))
	mux.Handle("POST /access/linkedin/imgVideoShare", s.protect(s.linkedinMediaShare))
	mux.Handle("GET /access/linkedin/status", s.protect(s.linkedinStatus))

	// General (routes/linkedinRoute.ts) plus scheduling
	mux.Handle("GET /access/general/allPosts", s.protect(s.allPosts))
	mux.Handle("POST /access/general/updatePostCount", s.protect(s.updatePostCount))
	mux.Handle("GET /access/general/connections", s.protect(s.connections))
	mux.Handle("POST /access/general/schedule", s.protect(s.createScheduled))
	mux.Handle("POST /access/general/drafts", s.protect(s.createDraft))
	mux.Handle("GET /access/general/scheduled", s.protect(s.listScheduled))
	mux.Handle("GET /access/general/scheduled/{id}", s.protect(s.getScheduled))
	mux.Handle("PATCH /access/general/scheduled/{id}", s.protect(s.updateScheduled))
	mux.Handle("DELETE /access/general/scheduled/{id}", s.protect(s.deleteScheduled))

	// X (routes/twitterRoute.ts). The token route was POST in Node while the
	// frontend calls GET, so both are accepted.
	mux.HandleFunc("GET /access/twitter/login", s.oauthLogin(oauth.X))
	mux.Handle("POST /access/twitter/token", s.protect(s.twitterToken))
	mux.Handle("GET /access/twitter/token", s.protect(s.twitterToken))
	mux.Handle("POST /access/twitter/shareTweet", s.protect(s.twitterShare(false)))
	mux.Handle("POST /access/twitter/shareImgWithTweet", s.protect(s.twitterShare(true)))
	mux.Handle("GET /access/twitter/status", s.protect(s.twitterStatus))

	// Threads, Instagram, Reddit (WIP routes, completed)
	for _, p := range []string{oauth.Threads, oauth.Instagram, oauth.Reddit} {
		mux.HandleFunc("GET /access/"+p+"/login", s.oauthLogin(p))
		mux.Handle("GET /access/"+p+"/token", s.protect(s.socialToken(p)))
		mux.Handle("POST /access/"+p+"/share", s.protect(s.socialShare(p)))
		mux.Handle("GET /access/"+p+"/status", s.protect(s.socialStatus(p)))
	}

	// Disconnect, for every platform
	for _, p := range publish.Platforms {
		mux.Handle("DELETE /access/"+p+"/disconnect", s.protect(s.disconnect(p)))
	}

	// Content creation. Everything AI runs here; the browser sends the
	// idea and options only.
	mux.Handle("POST /ai/generate", s.protect(s.aiGenerate))
	mux.Handle("POST /ai/generate/stream", s.protect(s.aiGenerateStream))
	mux.Handle("POST /ai/regenerate", s.protect(s.aiRegenerate))
	mux.Handle("POST /ai/rewrite", s.protect(s.aiRewrite))
	mux.Handle("POST /ai/draft", s.protect(s.aiDraft)) // original single-draft contract

	// Media that Threads/Instagram fetch by URL
	mux.Handle("GET /uploads/", s.Media.Handler())

	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "Cannot " + r.Method + " " + r.URL.Path})
	})

	var h http.Handler = mux
	h = s.cors(h)
	h = s.recoverer(h)
	h = s.logRequests(h)
	return h
}
