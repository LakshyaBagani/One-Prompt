// Package publish posts content to each platform. The HTTP handlers (post
// now) and the scheduler (post later) both go through Service.Publish, so
// validation, token refresh and the platform calls are identical.
package publish

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
)

// Request is one post for one platform.
type Request struct {
	UserID    int
	Text      string // body / caption / tweet
	Title     string // Reddit
	Subreddit string // Reddit
	URL       string // Reddit link post
	Files     []media.File
}

// Result is a successful publish.
type Result struct {
	PostID    string // the platform's id for the post
	Data      any    // provider response, returned to the frontend
	ShareText string // text stored in UserShare
	Label     string // UserShare.platform value
}

// Error is a failed publish, carrying the HTTP status and message the API
// returns (the same ones the Node server used).
type Error struct {
	Status    int
	Message   string
	Retryable bool // the scheduler may try again later
}

func (e *Error) Error() string { return e.Message }

func fail(status int, msg string) *Error { return &Error{Status: status, Message: msg} }

// Labels stored in UserShare.platform (frontend platforms.ts historyLabel).
var Labels = map[string]string{
	oauth.LinkedIn:  "Linkedin",
	oauth.X:         "Twitter",
	oauth.Threads:   "Threads",
	oauth.Instagram: "Instagram",
	oauth.Reddit:    "Reddit",
}

// Names are the display names used in messages.
var Names = map[string]string{
	oauth.LinkedIn:  "LinkedIn",
	oauth.X:         "X",
	oauth.Threads:   "Threads",
	oauth.Instagram: "Instagram",
	oauth.Reddit:    "Reddit",
}

// Platforms lists every supported platform id.
var Platforms = []string{oauth.LinkedIn, oauth.X, oauth.Threads, oauth.Instagram, oauth.Reddit}

// Known reports whether p is a supported platform id.
func Known(p string) bool { _, ok := Labels[p]; return ok }

// Service publishes posts.
type Service struct {
	Store  *db.Store
	OAuth  *oauth.Client
	HTTP   *http.Client
	Media  *media.Store
	Cfg    *config.Config
	Log    *slog.Logger
	Now    func() time.Time
	// Threads/Instagram media containers are polled until FINISHED.
	PollInterval time.Duration
	PollTimeout  time.Duration
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Publish validates the request, checks the connection (refreshing tokens
// when needed) and posts. Errors are *Error values.
func (s *Service) Publish(ctx context.Context, platform string, req Request) (*Result, error) {
	if verr := Validate(platform, req); verr != nil {
		return nil, verr
	}
	var (
		res *Result
		err error
	)
	switch platform {
	case oauth.LinkedIn:
		res, err = s.publishLinkedIn(ctx, req)
	case oauth.X:
		res, err = s.publishX(ctx, req)
	case oauth.Threads:
		res, err = s.publishThreads(ctx, req)
	case oauth.Instagram:
		res, err = s.publishInstagram(ctx, req)
	case oauth.Reddit:
		res, err = s.publishReddit(ctx, req)
	default:
		return nil, fail(400, fmt.Sprintf("Unsupported platform: %s", platform))
	}
	if err != nil {
		return nil, s.wrap(platform, err)
	}
	res.Label = Labels[platform]
	return res, nil
}

// wrap turns provider failures into a 500 with a readable message (the Node
// server answered 500 for every platform error), marking which ones are
// worth retrying: network errors, timeouts, 429 and 5xx.
func (s *Service) wrap(platform string, err error) error {
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	var prov *oauth.ProviderError
	if errors.As(err, &prov) {
		retry := prov.Status == 0 || prov.Status == 429 || prov.Status >= 500
		return &Error{Status: 500, Message: prov.Message, Retryable: retry}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Status: 500, Message: Names[platform] + " request timed out", Retryable: true}
	}
	s.Log.Error("publish failed", "platform", platform, "err", err)
	return &Error{Status: 500, Message: Names[platform] + " share failed", Retryable: true}
}

// ---------------------------------------------------------------- quota

// QuotaError applies the plan limits of the Node server (utils/quota.ts):
// FREE users are blocked once FreeCount > 3, PROFESSIONAL once > 30.
func QuotaError(u *db.User) *Error {
	switch {
	case u.Subscription == "FREE" && u.FreeCount > 3:
		return fail(400, "Free post limit reached")
	case u.Subscription == "PROFESSIONAL" && u.FreeCount > 30:
		return fail(400, "Premium post limit reached")
	}
	return nil
}

// Quota describes plan usage for the profile endpoint. Limit is nil for
// plans without a cap.
type Quota struct {
	Plan      string `json:"plan"`
	Used      int    `json:"used"`
	Limit     *int   `json:"limit"`
	Remaining *int   `json:"remaining"`
}

func QuotaFor(u *db.User) Quota {
	q := Quota{Plan: u.Subscription, Used: u.FreeCount}
	limit := 0
	switch u.Subscription {
	case "FREE":
		limit = 4 // posting is allowed while FreeCount <= 3
	case "PROFESSIONAL":
		limit = 31 // allowed while FreeCount <= 30
	default:
		return q
	}
	rem := limit - u.FreeCount
	if rem < 0 {
		rem = 0
	}
	q.Limit, q.Remaining = &limit, &rem
	return q
}

// ----------------------------------------------------------- validation

// Limit holds the documented per-platform limits (UTF-16 lengths, as the
// frontend counts them).
type Limit struct {
	Text      int
	Title     int
	MaxFiles  int
	MaxBytes  int64
	Mimes     []string
	NeedMedia bool
}

const mb = 1 << 20

var linkedinMimes = []string{"image/jpeg", "image/png", "image/gif", "image/webp",
	"video/mp4", "video/avi", "video/mov", "video/quicktime", "video/wmv", "video/flv", "video/webm"}

var Limits = map[string]Limit{
	oauth.LinkedIn:  {Text: 3000, MaxFiles: 10, MaxBytes: 100 * mb, Mimes: linkedinMimes},
	oauth.X:         {Text: 280, MaxFiles: 4, MaxBytes: 5 * mb, Mimes: []string{"image/jpeg", "image/png", "image/gif", "image/webp"}},
	oauth.Threads:   {Text: 500, MaxFiles: 20, MaxBytes: 8 * mb, Mimes: []string{"image/jpeg", "image/png"}},
	oauth.Instagram: {Text: 2200, MaxFiles: 10, MaxBytes: 8 * mb, Mimes: []string{"image/jpeg"}, NeedMedia: true},
	oauth.Reddit:    {Text: 40000, Title: 300},
}

func allowed(mime string, list []string) bool {
	for _, m := range list {
		if m == mime {
			return true
		}
	}
	return false
}

// Validate checks a request against the platform's limits. Messages match
// the Node server where it had the same check.
func Validate(platform string, r Request) *Error {
	lim, ok := Limits[platform]
	if !ok {
		return fail(400, fmt.Sprintf("Unsupported platform: %s", platform))
	}
	n := auth.Len(r.Text)
	switch platform {
	case oauth.LinkedIn:
		if len(r.Files) == 0 {
			if auth.IsBlank(r.Text) {
				return fail(400, "Post text cannot be empty")
			}
		} else {
			if len(r.Files) > lim.MaxFiles {
				return fail(400, "Maximum 10 files allowed")
			}
			videos := 0
			for _, f := range r.Files {
				if !allowed(f.MimeType, lim.Mimes) {
					return fail(400, "Only images (JPEG, PNG, GIF, WebP) and videos (MP4, AVI, MOV, WMV, FLV, WebM) are allowed")
				}
				if strings.HasPrefix(f.MimeType, "video/") {
					videos++
				}
			}
			if videos > 0 && (videos > 1 || len(r.Files) > 1) {
				return fail(400, "A LinkedIn post can have up to 10 images or one video, not both")
			}
		}
		if n > lim.Text {
			return fail(400, "LinkedIn posts are limited to 3000 characters")
		}
	case oauth.X:
		if r.Text == "" || n > lim.Text {
			return fail(400, "Text must be 1-280 characters")
		}
		if len(r.Files) > lim.MaxFiles {
			return fail(400, "You can upload a maximum of 4 images")
		}
		for _, f := range r.Files {
			if !allowed(f.MimeType, lim.Mimes) {
				return fail(400, "Only JPEG, PNG, GIF, and WebP images are allowed")
			}
			if int64(len(f.Data)) > lim.MaxBytes {
				return fail(400, "X images must be 5 MB or smaller")
			}
		}
	case oauth.Threads:
		if auth.IsBlank(r.Text) && len(r.Files) == 0 {
			return fail(400, "Post text cannot be empty")
		}
		if n > lim.Text {
			return fail(400, "Threads posts are limited to 500 characters")
		}
		if len(r.Files) > lim.MaxFiles {
			return fail(400, "Maximum 20 images allowed")
		}
		for _, f := range r.Files {
			if !allowed(f.MimeType, lim.Mimes) {
				return fail(400, "Threads only accepts JPEG and PNG images")
			}
			if int64(len(f.Data)) > lim.MaxBytes {
				return fail(400, "Threads images must be 8 MB or smaller")
			}
		}
	case oauth.Instagram:
		if len(r.Files) == 0 {
			return fail(400, "Instagram posts require at least one image")
		}
		if len(r.Files) > lim.MaxFiles {
			return fail(400, "Maximum 10 images allowed")
		}
		if n > lim.Text {
			return fail(400, "Instagram captions are limited to 2200 characters")
		}
		if countHashtags(r.Text) > 30 {
			return fail(400, "Instagram captions can include at most 30 hashtags")
		}
		for _, f := range r.Files {
			if f.MimeType != "image/jpeg" {
				return fail(400, fmt.Sprintf("Instagram only accepts JPEG images (%s)", f.Filename))
			}
			if int64(len(f.Data)) > lim.MaxBytes {
				return fail(400, "Instagram images must be 8 MB or smaller")
			}
		}
	case oauth.Reddit:
		if strings.TrimSpace(CleanSubreddit(r.Subreddit)) == "" {
			return fail(400, "Subreddit is required")
		}
		if auth.IsBlank(r.Title) {
			return fail(400, "Title is required")
		}
		if auth.Len(r.Title) > lim.Title {
			return fail(400, "Reddit titles are limited to 300 characters")
		}
		if n > lim.Text {
			return fail(400, "Reddit posts are limited to 40000 characters")
		}
		if len(r.Files) > 0 {
			return fail(400, "Reddit posts cannot include attachments")
		}
	}
	return nil
}

func countHashtags(s string) int {
	n := 0
	for _, w := range strings.Fields(s) {
		if strings.HasPrefix(w, "#") && len(w) > 1 {
			n++
		}
	}
	return n
}

// CleanSubreddit strips a leading "r/" or "/r/" like the Node code did.
func CleanSubreddit(s string) string {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	switch {
	case strings.HasPrefix(low, "/r/"):
		s = s[3:]
	case strings.HasPrefix(low, "r/"):
		s = s[2:]
	}
	return strings.TrimSpace(s)
}

func (s *Service) sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
