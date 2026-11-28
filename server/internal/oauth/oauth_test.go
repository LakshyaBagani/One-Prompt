package oauth

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/outbound"
	"github.com/LakshyaBagani/One-Prompt/server/internal/testutil"
)

func testConfig() *config.Config {
	return &config.Config{
		LinkedIn:        config.OAuthApp{ClientID: "li-id", ClientSecret: "li-secret", RedirectURI: "http://app.test/dashboard"},
		X:               config.OAuthApp{ClientID: "x-id", ClientSecret: "x-secret", RedirectURI: "http://app.test/dashboard"},
		Threads:         config.OAuthApp{ClientID: "th-id", ClientSecret: "th-secret", RedirectURI: "http://app.test/dashboard"},
		Instagram:       config.OAuthApp{ClientID: "ig-id", ClientSecret: "ig-secret", RedirectURI: "http://app.test/dashboard"},
		Reddit:          config.OAuthApp{ClientID: "rd-id", ClientSecret: "rd-secret", RedirectURI: "http://app.test/dashboard"},
		RedditUserAgent: "web:oneprompt-test:v1 (by /u/test)",
	}
}

func newClient(t *testing.T) (*Client, *testutil.Mock, *auth.Tokens) {
	m := testutil.NewMock(t)
	tk := auth.NewTokens("test-secret")
	return NewClient(testConfig(), outbound.NewClient(m.URL, 5*time.Second), tk), m, tk
}

func parse(t *testing.T, raw string) (*url.URL, url.Values) {
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u, u.Query()
}

func TestAuthURLs(t *testing.T) {
	c, _, tk := newClient(t)
	cases := []struct {
		platform, host, path, scope string
		extra                       map[string]string
	}{
		{LinkedIn, "www.linkedin.com", "/oauth/v2/authorization", "openid profile email w_member_social", nil},
		{X, "x.com", "/i/oauth2/authorize", "tweet.read tweet.write users.read media.write offline.access", map[string]string{"code_challenge_method": "S256"}},
		{Threads, "threads.com", "/oauth/authorize", "threads_basic,threads_content_publish", nil},
		{Instagram, "www.instagram.com", "/oauth/authorize", "instagram_business_basic,instagram_business_content_publish", nil},
		{Reddit, "www.reddit.com", "/api/v1/authorize", "identity submit", map[string]string{"duration": "permanent"}},
	}
	for _, cs := range cases {
		raw, err := c.AuthURL(cs.platform)
		if err != nil {
			t.Fatal(err)
		}
		u, q := parse(t, raw)
		if u.Host != cs.host || u.Path != cs.path {
			t.Errorf("%s: authorize URL %s%s, want %s%s", cs.platform, u.Host, u.Path, cs.host, cs.path)
		}
		if q.Get("response_type") != "code" || q.Get("redirect_uri") != "http://app.test/dashboard" || q.Get("scope") != cs.scope || q.Get("client_id") == "" {
			t.Errorf("%s: params %v", cs.platform, q)
		}
		if err := tk.CheckState(cs.platform, q.Get("state")); err != nil || !strings.HasPrefix(q.Get("state"), cs.platform+":") {
			t.Errorf("%s: state %q invalid: %v", cs.platform, q.Get("state"), err)
		}
		for k, v := range cs.extra {
			if q.Get(k) != v {
				t.Errorf("%s: %s=%q want %q", cs.platform, k, q.Get(k), v)
			}
		}
		if cs.platform == X {
			want := oauth2.S256ChallengeFromVerifier(tk.PKCEVerifier(q.Get("state")))
			if q.Get("code_challenge") != want {
				t.Errorf("X code_challenge does not match the verifier derived from the state")
			}
		}
	}
}

func basicCreds(r *testutil.Request) string {
	h := r.Header.Get("Authorization")
	b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(h, "Basic "))
	return string(b)
}

func TestExchangeXUsesPKCEAndBasicAuth(t *testing.T) {
	c, m, tk := newClient(t)
	raw, _ := c.AuthURL(X)
	_, q := parse(t, raw)
	state := q.Get("state")
	m.JSON("POST api.x.com/2/oauth2/token", 200, map[string]any{"access_token": "at1", "refresh_token": "rt1", "expires_in": 7200, "token_type": "bearer"})

	tok, err := c.ExchangeX(context.Background(), "the-code", state)
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "at1" || tok.RefreshToken != "rt1" || time.Until(tok.ExpiresAt) < time.Hour {
		t.Fatalf("token = %+v", tok)
	}
	r := m.Find("POST api.x.com/2/oauth2/token")[0]
	if basicCreds(&r) != "x-id:x-secret" {
		t.Errorf("confidential client must send Basic client_id:client_secret, got %q", basicCreds(&r))
	}
	if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "the-code" || r.Form.Get("redirect_uri") != "http://app.test/dashboard" {
		t.Errorf("form = %v", r.Form)
	}
	if r.Form.Get("code_verifier") != tk.PKCEVerifier(state) {
		t.Error("code_verifier does not match the one derived from state")
	}
	if r.Form.Get("client_secret") != "" {
		t.Error("client secret must not be sent in the body")
	}
}

func TestRefreshXRotatesRefreshToken(t *testing.T) {
	c, m, _ := newClient(t)
	m.JSON("POST api.x.com/2/oauth2/token", 200, map[string]any{"access_token": "at2", "refresh_token": "rt2", "expires_in": 7200})
	tok, err := c.RefreshX(context.Background(), "rt1")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "at2" || tok.RefreshToken != "rt2" {
		t.Fatalf("refresh = %+v", tok)
	}
	r := m.Find("POST api.x.com/2/oauth2/token")[0]
	if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "rt1" {
		t.Errorf("form = %v", r.Form)
	}
}

func TestExchangeErrorsAreReadable(t *testing.T) {
	c, m, _ := newClient(t)
	m.JSON("POST api.x.com/2/oauth2/token", 400, map[string]any{"error": "invalid_request", "error_description": "Value passed for the authorization code was invalid."})
	_, err := c.ExchangeX(context.Background(), "bad", c.tokens.NewState(X))
	if err == nil || !strings.Contains(err.Error(), "authorization code was invalid") {
		t.Fatalf("err = %v", err)
	}
	m.JSON("POST graph.threads.com/oauth/access_token", 400, map[string]any{"error": map[string]any{"message": "Invalid verification code format.", "type": "OAuthException", "code": 100}})
	_, err = c.ExchangeThreads(context.Background(), "bad")
	if err == nil || err.Error() != "Invalid verification code format." {
		t.Fatalf("meta err = %v", err)
	}
}

func TestExchangeThreadsShortThenLong(t *testing.T) {
	c, m, _ := newClient(t)
	m.JSON("POST graph.threads.com/oauth/access_token", 200, map[string]any{"access_token": "short", "user_id": "777"})
	m.JSON("GET graph.threads.com/access_token", 200, map[string]any{"access_token": "long", "token_type": "bearer", "expires_in": 5183944})
	tok, err := c.ExchangeThreads(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "long" || tok.UserID != "777" || time.Until(tok.ExpiresAt) < 59*24*time.Hour {
		t.Fatalf("token = %+v", tok)
	}
	long := m.Find("GET graph.threads.com/access_token")[0]
	if long.Query.Get("grant_type") != "th_exchange_token" || long.Query.Get("access_token") != "short" || long.Query.Get("client_secret") != "th-secret" {
		t.Errorf("long-lived exchange query = %v", long.Query)
	}
	m.JSON("GET graph.threads.com/refresh_access_token", 200, map[string]any{"access_token": "refreshed", "expires_in": 5183944})
	ref, err := c.RefreshThreads(context.Background(), "long")
	if err != nil || ref.AccessToken != "refreshed" {
		t.Fatalf("refresh = %+v %v", ref, err)
	}
	if q := m.Find("GET graph.threads.com/refresh_access_token")[0].Query; q.Get("grant_type") != "th_refresh_token" {
		t.Errorf("refresh grant_type = %q", q.Get("grant_type"))
	}
}

func TestExchangeInstagramAcceptsBothResponseShapes(t *testing.T) {
	for name, short := range map[string]any{
		"flat":    map[string]any{"access_token": "short", "user_id": 17841400000000001, "permissions": []string{"instagram_business_basic"}},
		"wrapped": map[string]any{"data": []any{map[string]any{"access_token": "short", "user_id": "17841400000000001"}}},
	} {
		t.Run(name, func(t *testing.T) {
			c, m, _ := newClient(t)
			m.JSON("POST api.instagram.com/oauth/access_token", 200, short)
			m.JSON("GET graph.instagram.com/access_token", 200, map[string]any{"access_token": "long", "expires_in": 5183944})
			tok, err := c.ExchangeInstagram(context.Background(), "code#_")
			if err != nil {
				t.Fatal(err)
			}
			if tok.AccessToken != "long" || tok.UserID != "17841400000000001" {
				t.Fatalf("token = %+v", tok)
			}
			if code := m.Find("POST api.instagram.com/oauth/access_token")[0].Form.Get("code"); code != "code" {
				t.Errorf("the trailing #_ must be stripped, sent %q", code)
			}
			if q := m.Find("GET graph.instagram.com/access_token")[0].Query; q.Get("grant_type") != "ig_exchange_token" {
				t.Errorf("grant_type = %q", q.Get("grant_type"))
			}
		})
	}
}

func TestRedditExchangeAndRefresh(t *testing.T) {
	c, m, _ := newClient(t)
	m.Handle("POST www.reddit.com/api/v1/access_token", func(w http.ResponseWriter, r *testutil.Request) {
		if r.Form.Get("grant_type") == "refresh_token" {
			testutil.WriteJSON(w, 200, map[string]any{"access_token": "rd-2", "expires_in": 3600, "token_type": "bearer"})
			return
		}
		testutil.WriteJSON(w, 200, map[string]any{"access_token": "rd-1", "refresh_token": "rd-refresh", "expires_in": 3600, "token_type": "bearer"})
	})
	tok, err := c.ExchangeReddit(context.Background(), "code")
	if err != nil || tok.AccessToken != "rd-1" || tok.RefreshToken != "rd-refresh" {
		t.Fatalf("exchange = %+v %v", tok, err)
	}
	r := m.Find("POST www.reddit.com/api/v1/access_token")[0]
	if basicCreds(&r) != "rd-id:rd-secret" {
		t.Errorf("Reddit needs Basic auth, got %q", basicCreds(&r))
	}
	if r.Header.Get("User-Agent") != "web:oneprompt-test:v1 (by /u/test)" {
		t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
	}
	ref, err := c.RefreshReddit(context.Background(), "rd-refresh")
	if err != nil {
		t.Fatal(err)
	}
	if ref.AccessToken != "rd-2" || ref.RefreshToken != "rd-refresh" {
		t.Fatalf("refresh must keep the old refresh token when none is returned: %+v", ref)
	}
}

func TestExchangeLinkedInKeepsRawResponse(t *testing.T) {
	c, m, _ := newClient(t)
	m.JSON("POST www.linkedin.com/oauth/v2/accessToken", 200, map[string]any{"access_token": "li-at", "expires_in": 5184000, "scope": "openid,profile"})
	tok, err := c.ExchangeLinkedIn(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if tok.Raw["access_token"] != "li-at" || time.Until(tok.ExpiresAt) < 59*24*time.Hour {
		t.Fatalf("token = %+v", tok)
	}
	f := m.Find("POST www.linkedin.com/oauth/v2/accessToken")[0].Form
	if f.Get("client_id") != "li-id" || f.Get("client_secret") != "li-secret" || f.Get("grant_type") != "authorization_code" {
		t.Errorf("form = %v", f)
	}
}

func TestRedditErrors(t *testing.T) {
	got := RedditErrors([]any{[]any{"SUBREDDIT_NOEXIST", "that subreddit doesn't exist", "sr"}, []any{"RATELIMIT"}})
	if got != "that subreddit doesn't exist; RATELIMIT" {
		t.Fatalf("RedditErrors = %q", got)
	}
}
