package db

import (
	"time"
)

// Time marshals like Prisma serialises a DateTime: ISO 8601 in UTC with
// millisecond precision, e.g. "2025-09-06T17:37:20.123Z".
type Time struct{ time.Time }

const jsTimeLayout = "2006-01-02T15:04:05.000Z"

func (t Time) MarshalJSON() ([]byte, error) {
	return []byte(`"` + t.UTC().Format(jsTimeLayout) + `"`), nil
}

// NewTime wraps t, or returns nil for a nil pointer.
func NewTime(t *time.Time) *Time {
	if t == nil {
		return nil
	}
	return &Time{*t}
}

// FormatTime renders t the same way MarshalJSON does.
func FormatTime(t time.Time) string { return t.UTC().Format(jsTimeLayout) }

// User is a row of "User". Password and OTPCode never leave the server.
type User struct {
	ID           int    `json:"id"`
	Email        string `json:"email"`
	Password     string `json:"-"`
	Name         string `json:"name"`
	IsVerified   bool   `json:"isVerified"`
	OTPCode      string `json:"-"`
	Subscription string `json:"Subscription"`
	FreeCount    int    `json:"FreeCount"`
}

// UserShare is a published post in the history ("UserShare").
type UserShare struct {
	ID        int     `json:"id"`
	UserID    int     `json:"userId"`
	Text      string  `json:"text"`
	Platform  string  `json:"platform"`
	CreatedAt Time    `json:"createdAt"`
	PostID    *string `json:"postId"`
}

// LinkedinData is the member profile stored after connecting ("linkedinData").
type LinkedinData struct {
	ID      int     `json:"id"`
	URN     string  `json:"urn"`
	Email   string  `json:"email"`
	Picture *string `json:"picture"`
	Name    *string `json:"name"`
	UserID  int     `json:"userId"`
}

// LinkedinToken is a row of "LinkedinAccessToken".
type LinkedinToken struct {
	ID          int
	UserID      int
	AccessToken string
	Valid       bool
	GeneratedAt time.Time
	ExpiresAt   time.Time
}

// TwitterToken is a row of "TwitterAccessToken".
type TwitterToken struct {
	ID           int
	UserID       int
	AccessToken  string
	RefreshToken string
	Valid        bool
	GeneratedAt  time.Time
	ExpiresAt    time.Time
}

// SocialAccount is the shared connection row for Threads, Instagram and
// Reddit ("SocialAccount"), one per (user, platform).
type SocialAccount struct {
	ID           int
	UserID       int
	Platform     string
	ExternalID   string
	Username     *string
	AccessToken  string
	RefreshToken *string
	Valid        bool
	GeneratedAt  time.Time
	ExpiresAt    *time.Time
}

// Scheduled post statuses.
const (
	StatusScheduled  = "scheduled"
	StatusPublishing = "publishing"
	StatusPublished  = "published"
	StatusFailed     = "failed"
	// StatusDraft is a post the user saved without a time. The scheduler
	// only claims "scheduled" rows, so a draft is never published.
	StatusDraft = "draft"
)

// ScheduledPost is a row of "ScheduledPost".
type ScheduledPost struct {
	ID            int        `json:"id"`
	UserID        int        `json:"userId"`
	Platform      string     `json:"platform"`
	Text          string     `json:"text"`
	Title         *string    `json:"title"`
	Subreddit     *string    `json:"subreddit"`
	ScheduledAt   time.Time  `json:"-"`
	Status        string     `json:"status"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"-"`
	LockedAt      *time.Time `json:"-"`
	LastError     *string    `json:"lastError"`
	PublishedAt   *time.Time `json:"-"`
	PostID        *string    `json:"postId"`
	ShareID       *int       `json:"shareId"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
	MediaCount    int        `json:"mediaCount"`
}

// MarshalView is the JSON shape the API returns for a scheduled post.
func (p ScheduledPost) View() map[string]any {
	return map[string]any{
		"id":            p.ID,
		"platform":      p.Platform,
		"text":          p.Text,
		"title":         p.Title,
		"subreddit":     p.Subreddit,
		"scheduledAt":   Time{p.ScheduledAt},
		"status":        p.Status,
		"attempts":      p.Attempts,
		"nextAttemptAt": Time{p.NextAttemptAt},
		"lastError":     p.LastError,
		"publishedAt":   NewTime(p.PublishedAt),
		"postId":        p.PostID,
		"shareId":       p.ShareID,
		"mediaCount":    p.MediaCount,
		"createdAt":     Time{p.CreatedAt},
		"updatedAt":     Time{p.UpdatedAt},
	}
}

// Media is an attached file kept in the database until a scheduled post
// is published, so any instance can publish it.
type Media struct {
	Filename string
	MimeType string
	Data     []byte
}
