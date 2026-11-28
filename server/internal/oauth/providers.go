package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// ------------------------------------------------------------- LinkedIn

func (c *Client) linkedinConf() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     c.cfg.LinkedIn.ClientID,
		ClientSecret: c.cfg.LinkedIn.ClientSecret,
		RedirectURL:  c.cfg.LinkedIn.RedirectURI,
		Scopes:       LinkedInScopes,
		Endpoint:     oauth2.Endpoint{AuthURL: LinkedInAuthURL, TokenURL: LinkedInTokenURL, AuthStyle: oauth2.AuthStyleInParams},
	}
}

// ExchangeLinkedIn trades a code for a member access token. LinkedIn only
// issues refresh tokens to approved Marketing partners; self-serve apps get
// a 60-day token and the member reconnects when it expires. Raw is the
// provider response, which the frontend reads (response.access_token).
func (c *Client) ExchangeLinkedIn(ctx context.Context, code string) (*Token, error) {
	raw, err := c.postForm(ctx, LinkedInTokenURL, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {c.cfg.LinkedIn.RedirectURI},
		"client_id":     {c.cfg.LinkedIn.ClientID},
		"client_secret": {c.cfg.LinkedIn.ClientSecret},
	}, nil, "LinkedIn authorization failed")
	if err != nil {
		return nil, err
	}
	access := Str(raw, "access_token")
	if access == "" {
		return nil, &ProviderError{Status: 502, Message: "LinkedIn did not return an access token"}
	}
	return &Token{AccessToken: access, ExpiresAt: c.expiry(raw, 60*24*time.Hour), Raw: raw}, nil
}

// -------------------------------------------------------------------- X

func (c *Client) xConf() *oauth2.Config {
	style := oauth2.AuthStyleInHeader // confidential client: Basic client_id:client_secret
	if c.cfg.X.ClientSecret == "" {
		style = oauth2.AuthStyleInParams // public client: client_id in the body
	}
	return &oauth2.Config{
		ClientID:     c.cfg.X.ClientID,
		ClientSecret: c.cfg.X.ClientSecret,
		RedirectURL:  c.cfg.X.RedirectURI,
		Scopes:       XScopes,
		Endpoint:     oauth2.Endpoint{AuthURL: XAuthURL, TokenURL: XTokenURL, AuthStyle: style},
	}
}

func fromOAuth2(t *oauth2.Token) *Token {
	return &Token{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, ExpiresAt: t.Expiry}
}

// ExchangeX completes Authorization Code with PKCE. The code_verifier is
// re-derived from the state that started the flow.
func (c *Client) ExchangeX(ctx context.Context, code, state string) (*Token, error) {
	t, err := c.xConf().Exchange(c.ctx(ctx, c.http), code, oauth2.VerifierOption(c.tokens.PKCEVerifier(state)))
	if err != nil {
		return nil, &ProviderError{Status: statusOf(err), Message: Describe(err, "X authorization failed")}
	}
	return fromOAuth2(t), nil
}

// RefreshX spends the refresh token. X refresh tokens are single-use: the
// response carries a new one, which must be stored straight away.
func (c *Client) RefreshX(ctx context.Context, refreshToken string) (*Token, error) {
	t, err := c.xConf().TokenSource(c.ctx(ctx, c.http), &oauth2.Token{RefreshToken: refreshToken}).Token()
	if err != nil {
		return nil, &ProviderError{Status: statusOf(err), Message: Describe(err, "X token refresh failed")}
	}
	return fromOAuth2(t), nil
}

// RevokeX revokes a token (best effort, used on disconnect).
func (c *Client) RevokeX(ctx context.Context, token, hint string) error {
	hdr := http.Header{}
	form := url.Values{"token": {token}, "token_type_hint": {hint}}
	if c.cfg.X.ClientSecret != "" {
		req, _ := http.NewRequest(http.MethodPost, XRevokeURL, nil)
		req.SetBasicAuth(url.QueryEscape(c.cfg.X.ClientID), url.QueryEscape(c.cfg.X.ClientSecret))
		hdr.Set("Authorization", req.Header.Get("Authorization"))
	} else {
		form.Set("client_id", c.cfg.X.ClientID)
	}
	_, err := c.postForm(ctx, XRevokeURL, form, hdr, "X token revoke failed")
	return err
}

// --------------------------------------------------------------- Threads

// ExchangeThreads trades the code for a short-lived token, then for a
// long-lived (60 day) token, as the Threads API documents.
func (c *Client) ExchangeThreads(ctx context.Context, code string) (*Token, error) {
	short, err := c.postForm(ctx, ThreadsGraphURL+"/oauth/access_token", url.Values{
		"client_id":     {c.cfg.Threads.ClientID},
		"client_secret": {c.cfg.Threads.ClientSecret},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {c.cfg.Threads.RedirectURI},
		"code":          {code},
	}, nil, "Threads authorization failed")
	if err != nil {
		return nil, err
	}
	shortToken := Str(short, "access_token")
	if shortToken == "" {
		return nil, &ProviderError{Status: 502, Message: "Threads did not return an access token"}
	}
	long, err := c.getJSON(ctx, ThreadsGraphURL+"/access_token", url.Values{
		"grant_type":    {"th_exchange_token"},
		"client_secret": {c.cfg.Threads.ClientSecret},
		"access_token":  {shortToken},
	}, "Threads authorization failed")
	if err != nil {
		return nil, err
	}
	return &Token{
		AccessToken: Str(long, "access_token"),
		ExpiresAt:   c.expiry(long, 60*24*time.Hour),
		UserID:      Str(short, "user_id"),
	}, nil
}

// RefreshThreads extends a long-lived token (allowed once it is 24h old and
// not yet expired).
func (c *Client) RefreshThreads(ctx context.Context, accessToken string) (*Token, error) {
	r, err := c.getJSON(ctx, ThreadsGraphURL+"/refresh_access_token", url.Values{
		"grant_type":   {"th_refresh_token"},
		"access_token": {accessToken},
	}, "Threads token refresh failed")
	if err != nil {
		return nil, err
	}
	return &Token{AccessToken: Str(r, "access_token"), ExpiresAt: c.expiry(r, 60*24*time.Hour)}, nil
}

// ------------------------------------------------------------- Instagram

// ExchangeInstagram follows "Instagram API with Instagram Login": code ->
// short-lived token (api.instagram.com) -> long-lived token (60 days).
func (c *Client) ExchangeInstagram(ctx context.Context, code string) (*Token, error) {
	code = strings.TrimSuffix(code, "#_") // Instagram appends #_ to the redirect
	short, err := c.postForm(ctx, InstagramTokenURL, url.Values{
		"client_id":     {c.cfg.Instagram.ClientID},
		"client_secret": {c.cfg.Instagram.ClientSecret},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {c.cfg.Instagram.RedirectURI},
		"code":          {code},
	}, nil, "Instagram authorization failed")
	if err != nil {
		return nil, err
	}
	// The docs show {"data":[{access_token,user_id,permissions}]}; the live
	// API has returned the flat object. Accept both.
	if data, ok := short["data"].([]any); ok && len(data) > 0 {
		if first, ok := data[0].(map[string]any); ok {
			short = first
		}
	}
	shortToken := Str(short, "access_token")
	if shortToken == "" {
		return nil, &ProviderError{Status: 502, Message: "Instagram did not return an access token"}
	}
	long, err := c.getJSON(ctx, InstagramGraphURL+"/access_token", url.Values{
		"grant_type":    {"ig_exchange_token"},
		"client_secret": {c.cfg.Instagram.ClientSecret},
		"access_token":  {shortToken},
	}, "Instagram authorization failed")
	if err != nil {
		return nil, err
	}
	return &Token{
		AccessToken: Str(long, "access_token"),
		ExpiresAt:   c.expiry(long, 60*24*time.Hour),
		UserID:      Str(short, "user_id"),
	}, nil
}

// RefreshInstagram extends a long-lived Instagram token.
func (c *Client) RefreshInstagram(ctx context.Context, accessToken string) (*Token, error) {
	r, err := c.getJSON(ctx, InstagramGraphURL+"/refresh_access_token", url.Values{
		"grant_type":   {"ig_refresh_token"},
		"access_token": {accessToken},
	}, "Instagram token refresh failed")
	if err != nil {
		return nil, err
	}
	return &Token{AccessToken: Str(r, "access_token"), ExpiresAt: c.expiry(r, 60*24*time.Hour)}, nil
}

// ---------------------------------------------------------------- Reddit

func (c *Client) redditConf() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     c.cfg.Reddit.ClientID,
		ClientSecret: c.cfg.Reddit.ClientSecret,
		RedirectURL:  c.cfg.Reddit.RedirectURI,
		Scopes:       RedditScopes,
		Endpoint:     oauth2.Endpoint{AuthURL: RedditAuthURL, TokenURL: RedditTokenURL, AuthStyle: oauth2.AuthStyleInHeader},
	}
}

// RedditHTTP is the outbound client with Reddit's required User-Agent.
func (c *Client) RedditHTTP() *http.Client {
	next := c.http.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	return &http.Client{Timeout: c.http.Timeout, Transport: uaTransport{ua: c.cfg.RedditUserAgent, next: next}}
}

type uaTransport struct {
	ua   string
	next http.RoundTripper
}

func (t uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", t.ua)
	return t.next.RoundTrip(r)
}

// ExchangeReddit trades a code for a 1-hour access token plus a permanent
// refresh token (duration=permanent).
func (c *Client) ExchangeReddit(ctx context.Context, code string) (*Token, error) {
	t, err := c.redditConf().Exchange(c.ctx(ctx, c.RedditHTTP()), code)
	if err != nil {
		return nil, &ProviderError{Status: statusOf(err), Message: Describe(err, "Reddit authorization failed")}
	}
	return fromOAuth2(t), nil
}

// RefreshReddit gets a new access token. Reddit usually keeps the same
// refresh token; x/oauth2 carries the old one over when none is returned.
func (c *Client) RefreshReddit(ctx context.Context, refreshToken string) (*Token, error) {
	t, err := c.redditConf().TokenSource(c.ctx(ctx, c.RedditHTTP()), &oauth2.Token{RefreshToken: refreshToken}).Token()
	if err != nil {
		return nil, &ProviderError{Status: statusOf(err), Message: Describe(err, "Reddit token refresh failed")}
	}
	return fromOAuth2(t), nil
}

// RevokeReddit revokes a token (best effort, used on disconnect).
func (c *Client) RevokeReddit(ctx context.Context, token, hint string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, RedditRevokeURL,
		strings.NewReader(url.Values{"token": {token}, "token_type_hint": {hint}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.cfg.Reddit.ClientID, c.cfg.Reddit.ClientSecret)
	resp, err := c.RedditHTTP().Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func statusOf(err error) int {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) && re.Response != nil {
		return re.Response.StatusCode
	}
	return 502
}
