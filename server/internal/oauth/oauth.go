// Package oauth builds the authorize URLs and performs the code exchange,
// refresh and revoke calls for LinkedIn, X, Threads, Instagram and Reddit.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
)

// Platform identifiers (the frontend's PlatformId values).
const (
	LinkedIn  = "linkedin"
	X         = "twitter"
	Threads   = "threads"
	Instagram = "instagram"
	Reddit    = "reddit"
)

// Provider endpoints, from each platform's current documentation.
const (
	LinkedInAuthURL  = "https://www.linkedin.com/oauth/v2/authorization"
	LinkedInTokenURL = "https://www.linkedin.com/oauth/v2/accessToken"

	XAuthURL   = "https://x.com/i/oauth2/authorize"
	XTokenURL  = "https://api.x.com/2/oauth2/token"
	XRevokeURL = "https://api.x.com/2/oauth2/revoke"

	ThreadsAuthURL  = "https://threads.com/oauth/authorize"
	ThreadsGraphURL = "https://graph.threads.com"

	InstagramAuthURL  = "https://www.instagram.com/oauth/authorize"
	InstagramTokenURL = "https://api.instagram.com/oauth/access_token"
	InstagramGraphURL = "https://graph.instagram.com"

	RedditAuthURL   = "https://www.reddit.com/api/v1/authorize"
	RedditTokenURL  = "https://www.reddit.com/api/v1/access_token"
	RedditRevokeURL = "https://www.reddit.com/api/v1/revoke_token"
	RedditAPIURL    = "https://oauth.reddit.com"
)

// Scopes requested per platform.
var (
	LinkedInScopes  = []string{"openid", "profile", "email", "w_member_social"}
	XScopes         = []string{"tweet.read", "tweet.write", "users.read", "media.write", "offline.access"}
	ThreadsScopes   = "threads_basic,threads_content_publish"
	InstagramScopes = "instagram_business_basic,instagram_business_content_publish"
	RedditScopes    = []string{"identity", "submit"}
)

// Token is the result of an exchange or refresh.
type Token struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time // zero when the provider did not say
	UserID       string    // Threads/Instagram short-lived exchanges return the user id
	Raw          map[string]any
}

// Client talks to the providers.
type Client struct {
	cfg    *config.Config
	http   *http.Client
	tokens *auth.Tokens
	now    func() time.Time
}

func NewClient(cfg *config.Config, httpClient *http.Client, tokens *auth.Tokens) *Client {
	return &Client{cfg: cfg, http: httpClient, tokens: tokens, now: time.Now}
}

// HTTP returns the outbound client (publishers reuse it).
func (c *Client) HTTP() *http.Client { return c.http }

// ErrNotConfigured means the platform's OAuth app settings are missing.
var ErrNotConfigured = errors.New("oauth app not configured")

// AuthURL returns the provider's authorize URL with a fresh signed state.
func (c *Client) AuthURL(platform string) (string, error) {
	state := c.tokens.NewState(platform)
	switch platform {
	case LinkedIn:
		return c.linkedinConf().AuthCodeURL(state), nil
	case X:
		verifier := c.tokens.PKCEVerifier(state)
		return c.xConf().AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), nil
	case Threads:
		return metaAuthURL(ThreadsAuthURL, c.cfg.Threads, ThreadsScopes, state), nil
	case Instagram:
		return metaAuthURL(InstagramAuthURL, c.cfg.Instagram, InstagramScopes, state), nil
	case Reddit:
		return c.redditConf().AuthCodeURL(state, oauth2.SetAuthURLParam("duration", "permanent")), nil
	}
	return "", fmt.Errorf("unknown platform %q", platform)
}

// CheckState verifies a state returned by the frontend.
func (c *Client) CheckState(platform, state string) error { return c.tokens.CheckState(platform, state) }

func metaAuthURL(base string, app config.OAuthApp, scope, state string) string {
	v := url.Values{
		"client_id":     {app.ClientID},
		"redirect_uri":  {app.RedirectURI},
		"scope":         {scope},
		"response_type": {"code"},
		"state":         {state},
	}
	return base + "?" + v.Encode()
}

func (c *Client) ctx(ctx context.Context, hc *http.Client) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, hc)
}

// --------------------------------------------------------------- errors

// ProviderError is a failed call to a platform API.
type ProviderError struct {
	Status  int
	Message string
}

func (e *ProviderError) Error() string { return e.Message }

// Describe pulls a readable message out of a provider failure, like
// utils/apiError.ts describeError: Meta's {error:{message}}, OAuth's
// error_description, Reddit's {json:{errors:[[code,msg]]}}, X's detail.
func Describe(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		return pe.Message
	}
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		if re.ErrorDescription != "" {
			return re.ErrorDescription
		}
		if re.ErrorCode != "" {
			return re.ErrorCode
		}
		status := 0
		if re.Response != nil {
			status = re.Response.StatusCode
		}
		return messageFromBody(re.Body, status, fallback)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fallback + " (timeout)"
	}
	return err.Error()
}

func messageFromBody(body []byte, status int, fallback string) string {
	var data map[string]any
	if json.Unmarshal(body, &data) == nil {
		if e, ok := data["error"].(map[string]any); ok {
			if m, ok := e["message"].(string); ok && m != "" {
				return m
			}
		}
		if m, ok := data["error_description"].(string); ok && m != "" {
			return m
		}
		if m, ok := data["message"].(string); ok && m != "" {
			return m
		}
		if m, ok := data["detail"].(string); ok && m != "" {
			return m
		}
		if j, ok := data["json"].(map[string]any); ok {
			if msg := RedditErrors(j["errors"]); msg != "" {
				return msg
			}
		}
		if errs, ok := data["errors"].([]any); ok && len(errs) > 0 {
			if e0, ok := errs[0].(map[string]any); ok {
				if m, ok := e0["message"].(string); ok && m != "" {
					return m
				}
			}
		}
		if m, ok := data["error"].(string); ok && m != "" {
			return m
		}
	} else if s := strings.TrimSpace(string(body)); s != "" && len(s) < 300 && !strings.HasPrefix(s, "<") {
		return s
	}
	if status == 0 {
		return fallback + " (network)"
	}
	return fmt.Sprintf("%s (%d)", fallback, status)
}

// RedditErrors joins Reddit's [[code, message, field], ...] list.
func RedditErrors(v any) string {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return ""
	}
	var parts []string
	for _, e := range list {
		arr, ok := e.([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		if len(arr) > 1 {
			if s, ok := arr[1].(string); ok && s != "" {
				parts = append(parts, s)
				continue
			}
		}
		parts = append(parts, fmt.Sprint(arr[0]))
	}
	return strings.Join(parts, "; ")
}

// ------------------------------------------------------------ transport

// Do sends req and decodes a JSON object response. Non-2xx statuses become
// a *ProviderError with a readable message.
func Do(hc *http.Client, req *http.Request, fallback string) (map[string]any, http.Header, error) {
	resp, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			return nil, nil, &ProviderError{Status: 0, Message: fallback + " (timeout)"}
		}
		return nil, nil, &ProviderError{Status: 0, Message: fallback + " (network)"}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, resp.Header, &ProviderError{Status: resp.StatusCode, Message: messageFromBody(body, resp.StatusCode, fallback)}
	}
	out := map[string]any{}
	if len(strings.TrimSpace(string(body))) > 0 {
		// UseNumber: Instagram/Threads ids exceed 2^53 and must not go
		// through float64.
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.UseNumber()
		if err := dec.Decode(&out); err != nil {
			return nil, resp.Header, &ProviderError{Status: resp.StatusCode, Message: fallback + " (invalid JSON response)"}
		}
	}
	return out, resp.Header, nil
}

func (c *Client) postForm(ctx context.Context, endpoint string, form url.Values, hdr http.Header, fallback string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	for k, v := range hdr {
		req.Header[k] = v
	}
	out, _, err := Do(c.http, req, fallback)
	return out, err
}

func (c *Client) getJSON(ctx context.Context, endpoint string, q url.Values, fallback string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	out, _, err := Do(c.http, req, fallback)
	return out, err
}

// Str reads a string (or number) field from a decoded JSON object.
func Str(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%.0f", v)
	case json.Number:
		return v.String()
	}
	return ""
}

// Num reads a numeric field.
func Num(m map[string]any, key string) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case json.Number:
		f, _ := v.Float64()
		return f
	case string:
		var f float64
		fmt.Sscan(v, &f) //nolint:errcheck
		return f
	}
	return 0
}

func (c *Client) expiry(m map[string]any, def time.Duration) time.Time {
	if s := Num(m, "expires_in"); s > 0 {
		return c.now().Add(time.Duration(s) * time.Second)
	}
	if def == 0 {
		return time.Time{}
	}
	return c.now().Add(def)
}
