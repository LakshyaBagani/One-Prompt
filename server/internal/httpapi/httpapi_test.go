package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/mail"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/outbound"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
	"github.com/LakshyaBagani/One-Prompt/server/internal/testutil"
)

type captureMail struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (c *captureMail) Send(_ context.Context, m mail.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, m)
	return nil
}

func (c *captureMail) last(t *testing.T) mail.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.sent) == 0 {
		t.Fatal("no email sent")
	}
	return c.sent[len(c.sent)-1]
}

type harness struct {
	t     *testing.T
	ts    *httptest.Server
	store *db.Store
	mock  *testutil.Mock
	mail  *captureMail
	cfg   *config.Config
	srv   *Server
}

func newHarness(t *testing.T, tweak ...func(*config.Config)) *harness {
	t.Helper()
	return newHarnessWithMail(t, nil, tweak...)
}

// newHarnessWithMail uses sender for email instead of the capturing fake.
func newHarnessWithMail(t *testing.T, sender mail.Sender, tweak ...func(*config.Config)) *harness {
	t.Helper()
	pool := testutil.NewDB(t)
	store := db.NewStore(pool)
	m := testutil.NewMock(t)
	app := func(id string) config.OAuthApp {
		return config.OAuthApp{ClientID: id, ClientSecret: id + "-secret", RedirectURI: "http://app.test/dashboard"}
	}
	cfg := &config.Config{
		Env: "development", JWTSecret: "test-secret", ClientURL: "http://app.test",
		LinkedIn: app("li"), X: app("x"), Threads: app("th"), Instagram: app("ig"), Reddit: app("rd"),
		RedditUserAgent: "web:test:v1 (by /u/test)", InstagramGraphVersion: "v27.0", ThreadsGraphVersion: "v1.0",
		OpenRouterAPIKey: "or-key", OpenRouterModel: "openai/gpt-oss-20b:free", OpenAIAPIKey: "oa-key", OpenAIModel: "gpt-6-luna",
		AIDailyLimitFree: 30, AIDailyLimitPro: 300,
	}
	for _, f := range tweak {
		f(cfg)
	}
	hc := outbound.NewClient(m.URL, 5*time.Second)
	tokens := auth.NewTokens(cfg.JWTSecret)
	oc := oauth.NewClient(cfg, hc, tokens)
	h := &harness{t: t, store: store, mock: m, mail: &captureMail{}, cfg: cfg}
	mediaStore := &media.Store{Dir: t.TempDir()}
	srv := &Server{
		Cfg: cfg, Store: store, Tokens: tokens, Mail: h.mail, OAuth: oc, Media: mediaStore, Log: testutil.Logger(),
		Publisher: &publish.Service{Store: store, OAuth: oc, HTTP: hc, Media: mediaStore, Cfg: cfg, Log: testutil.Logger(), PollInterval: time.Millisecond, PollTimeout: time.Second},
	}
	srv.AI = ai.NewClient(ai.Config{OpenRouterKey: cfg.OpenRouterAPIKey, OpenRouterModel: cfg.OpenRouterModel, OpenAIKey: cfg.OpenAIAPIKey, OpenAIModel: cfg.OpenAIModel, Backoff: time.Millisecond}, hc)
	srv.Engine = &ai.Engine{Model: srv.AI, Log: testutil.Logger()}
	if sender != nil {
		srv.Mail = sender
	}
	h.srv = srv
	h.ts = httptest.NewServer(srv.Handler())
	t.Cleanup(h.ts.Close)
	mediaStore.BaseURL = h.ts.URL
	return h
}

type resp struct {
	status int
	body   map[string]any
	raw    *http.Response
}

func (h *harness) do(method, path string, body any, token string, hdr ...string) resp {
	h.t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case *multipartBody:
		rd, ct = &b.buf, b.ct
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req, _ := http.NewRequest(method, h.ts.URL+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer r.Body.Close()
	out := map[string]any{}
	raw, _ := io.ReadAll(r.Body)
	json.Unmarshal(raw, &out) //nolint:errcheck
	return resp{r.StatusCode, out, r}
}

type multipartBody struct {
	buf bytes.Buffer
	ct  string
}

func mpForm(fields map[string]string, files ...media.File) *multipartBody {
	mb := &multipartBody{}
	w := multipart.NewWriter(&mb.buf)
	for k, v := range fields {
		w.WriteField(k, v) //nolint:errcheck
	}
	for _, f := range files {
		h := make(map[string][]string)
		h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="files"; filename=%q`, f.Filename)}
		h["Content-Type"] = []string{f.MimeType}
		p, _ := w.CreatePart(h)
		p.Write(f.Data) //nolint:errcheck
	}
	w.Close()
	mb.ct = w.FormDataContentType()
	return mb
}

func (r resp) msg() string { s, _ := r.body["message"].(string); return s }

func (h *harness) expect(r resp, status int, msg string) {
	h.t.Helper()
	if r.status != status || (msg != "" && r.msg() != msg && r.body["error"] != msg) {
		h.t.Fatalf("got %d %v, want %d %q", r.status, r.body, status, msg)
	}
}

var codeRe = regexp.MustCompile(`verification code (\d{6})`)

// signup creates and verifies a user and returns a session token.
func (h *harness) signup(email string) string {
	h.t.Helper()
	r := h.do("POST", "/auth/signup", map[string]any{"name": "Test User", "email": email, "password": "Str0ng#Pass"}, "")
	h.expect(r, 201, "User signup successfully")
	code := codeRe.FindStringSubmatch(h.mail.last(h.t).DevSummary)[1]
	r = h.do("POST", "/auth/verifyOTP", map[string]any{"email": email, "verificationCode": code}, "")
	h.expect(r, 200, "Email verified successfully")
	return r.body["token"].(string)
}

var (
	png  = media.File{Filename: "a.png", MimeType: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfake")}
	jpeg = media.File{Filename: "a.jpg", MimeType: "image/jpeg", Data: []byte("\xff\xd8\xff\xe0fake-jpeg")}
)

// --------------------------------------------------------------- auth

func TestSignupVerifyLoginLogout(t *testing.T) {
	h := newHarness(t)
	r := h.do("POST", "/auth/signup", map[string]any{"name": "Ada Lovelace", "email": " ADA@Example.com", "password": "Str0ng#Pass"}, "")
	h.expect(r, 201, "User signup successfully")
	user := r.body["user"].(map[string]any)
	if user["email"] != "ada@example.com" || user["password"] != nil || user["OTPCode"] != nil || user["Subscription"] != "FREE" || r.body["token"] == "" {
		t.Fatalf("signup body = %v", r.body)
	}
	if c := r.raw.Cookies(); len(c) != 1 || c[0].Name != "jwt" || !c[0].HttpOnly || c[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %v", c)
	}
	sent := h.mail.last(t)
	if sent.To != "ada@example.com" || !strings.Contains(sent.HTML, codeRe.FindStringSubmatch(sent.DevSummary)[1]) {
		t.Fatalf("verification email = %+v", sent)
	}
	h.expect(h.do("POST", "/auth/signup", map[string]any{"name": "Ada", "email": "ada@example.com", "password": "Str0ng#Pass"}, ""), 400, "User already exists")
	h.expect(h.do("POST", "/auth/signup", map[string]any{"name": "Ada", "email": "x@example.com", "password": "weak"}, ""), 400, "Validation failed")

	h.expect(h.do("POST", "/auth/verifyOTP", map[string]any{"email": "ada@example.com"}, ""), 400, "OTP not received")
	h.expect(h.do("POST", "/auth/verifyOTP", map[string]any{"email": "ada@example.com", "verificationCode": "000000"}, ""), 400, "Invalid OTP")
	code := codeRe.FindStringSubmatch(sent.DevSummary)[1]
	var num json.Number = json.Number(code)
	r = h.do("POST", "/auth/verifyOTP", map[string]any{"email": "ada@example.com", "verificationCode": num}, "") // numbers compare loosely, like JS !=
	h.expect(r, 200, "Email verified successfully")
	if r.body["token"] == nil {
		t.Fatal("verifyOTP should return a session token")
	}
	h.expect(h.do("POST", "/auth/verifyOTP", map[string]any{"email": "ada@example.com", "verificationCode": code}, ""), 400, "Invalid OTP")

	h.expect(h.do("POST", "/auth/login", map[string]any{"email": "nobody@example.com", "password": "x"}, ""), 404, "User does not exists")
	h.expect(h.do("POST", "/auth/login", map[string]any{"email": "ada@example.com", "password": "Wrong#Pass1"}, ""), 401, "Password does not match")
	r = h.do("POST", "/auth/login", map[string]any{"email": "ADA@example.com", "password": "Str0ng#Pass"}, "")
	h.expect(r, 200, "User logged in successfully")
	token := r.body["token"].(string)

	me := h.do("GET", "/auth/me", nil, token)
	h.expect(me, 200, "")
	if q := me.body["quota"].(map[string]any); q["plan"] != "FREE" || q["limit"].(float64) != 4 || q["remaining"].(float64) != 4 {
		t.Fatalf("quota = %v", q)
	}
	// The cookie alone authenticates too.
	h.expect(h.do("GET", "/access/general/allPosts", nil, "", "Cookie", "jwt="+token), 200, "No user share found")

	r = h.do("POST", "/auth/logout", nil, token)
	h.expect(r, 200, "User log out successfully")
	if c := r.raw.Cookies(); len(c) != 1 || c[0].Name != "jwt" || c[0].Value != "" {
		t.Fatalf("logout cookie = %v", c)
	}
}

func TestProtectedRoutes(t *testing.T) {
	h := newHarness(t)
	h.expect(h.do("GET", "/access/general/connections", nil, ""), 401, "No token provided")
	h.expect(h.do("GET", "/access/general/connections", nil, "garbage"), 401, "Invalid or expired token")
	other, _ := auth.NewTokens("another-secret").Sign(1)
	h.expect(h.do("GET", "/access/general/connections", nil, other), 401, "Invalid or expired token")
}

func TestOTPResend(t *testing.T) {
	h := newHarness(t)
	h.signup("otp@example.com")
	h.expect(h.do("POST", "/auth/otp", map[string]any{}, ""), 400, "Email is required")
	h.expect(h.do("POST", "/auth/otp", map[string]any{"email": "nobody@example.com"}, ""), 404, "User not found")
	h.expect(h.do("POST", "/auth/otp", map[string]any{"email": "otp@example.com"}, ""), 200, "OTP send successfully!")
}

func TestPasswordChangeAndResetLink(t *testing.T) {
	h := newHarness(t)
	h.signup("reset@example.com")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "reset@example.com", "password": "Str0ng#Pass"}, ""), 400, "Invalid creditentials")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "reset@example.com", "password": "Str0ng#Pass", "newPassword": "Str0ng#Pass"}, ""), 400, "Password cannot be same")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "reset@example.com", "password": "Wrong#1x", "newPassword": "New#Pass1"}, ""), 401, "Invalid credientials")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "reset@example.com", "password": "Str0ng#Pass", "newPassword": "Changed#1"}, ""), 200, "Password reset successfully")

	// Forgot password: unknown emails get the same answer and no email.
	before := len(h.mail.sent)
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "ghost@example.com"}, ""), 200, "If an account exists for that email, a password reset link has been sent.")
	if len(h.mail.sent) != before {
		t.Fatal("no email should go to an unknown address")
	}
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "RESET@example.com"}, ""), 200, "")
	link := strings.TrimPrefix(h.mail.last(t).DevSummary, "password reset link ")
	u, _ := url.Parse(link)
	if !strings.HasPrefix(link, "http://app.test/reset-password?token=") {
		t.Fatalf("link = %q", link)
	}
	tok := u.Query().Get("token")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"token": tok, "password": "weak"}, ""), 400, "Password must be at least 8 characters long")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"token": tok, "password": "FromLink#1"}, ""), 200, "Password reset successfully")
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"token": tok, "password": "Again#Pass1"}, ""), 400, "Invalid or expired reset link")
	h.expect(h.do("POST", "/auth/login", map[string]any{"email": "reset@example.com", "password": "FromLink#1"}, ""), 200, "")
}

// ------------------------------------------------------------- quotas

func TestPlanQuotas(t *testing.T) {
	h := newHarness(t)
	token := h.signup("quota@example.com")
	// Not connected: passes the quota check and fails on the connection.
	h.expect(h.do("POST", "/access/linkedin/textShare", map[string]any{"text": "hi"}, token), 404, "No LinkedIn record found")
	for i := 0; i < 4; i++ {
		r := h.do("POST", "/access/general/updatePostCount", nil, token)
		if r.status != 200 || r.body["message"] != "Post count updated successfully" {
			t.Fatalf("updatePostCount = %v", r.body)
		}
	}
	r := h.do("POST", "/access/linkedin/textShare", map[string]any{"text": "hi"}, token)
	if r.status != 400 || r.body["error"] != "Free post limit reached" {
		t.Fatalf("LinkedIn keeps the {error} shape: %d %v", r.status, r.body)
	}
	h.expect(h.do("POST", "/access/threads/share", mpForm(map[string]string{"text": "hi"}), token), 400, "Free post limit reached")
	h.expect(h.do("POST", "/access/general/schedule", map[string]any{"platform": "reddit", "title": "t", "subreddit": "s", "scheduledAt": time.Now().Add(time.Hour).Format(time.RFC3339)}, token), 400, "Free post limit reached")

	h.store.Pool().Exec(context.Background(), `UPDATE "User" SET "Subscription" = 'PROFESSIONAL'`) //nolint:errcheck
	h.expect(h.do("POST", "/access/linkedin/textShare", map[string]any{"text": "hi"}, token), 404, "No LinkedIn record found")
	h.store.Pool().Exec(context.Background(), `UPDATE "User" SET "FreeCount" = 31`) //nolint:errcheck
	r = h.do("POST", "/access/linkedin/textShare", map[string]any{"text": "hi"}, token)
	if r.status != 400 || r.body["error"] != "Premium post limit reached" {
		t.Fatalf("PROFESSIONAL over quota: %d %v", r.status, r.body)
	}
	// X used to ignore the plan (FreeCount > 3 for everyone); now it follows it.
	h.store.Pool().Exec(context.Background(), `UPDATE "User" SET "FreeCount" = 10`) //nolint:errcheck
	h.store.UpsertTwitterToken(context.Background(), 1, "a", "r", time.Now().Add(time.Hour)) //nolint:errcheck
	h.mock.JSON("POST api.x.com/2/tweets", 201, map[string]any{"data": map[string]any{"id": "1"}})
	h.expect(h.do("POST", "/access/twitter/shareTweet", map[string]any{"text": "pro user"}, token), 200, "")
}

// ------------------------------------------------- connect + publish all

func mockAllProviders(m *testutil.Mock) {
	m.JSON("POST www.linkedin.com/oauth/v2/accessToken", 200, map[string]any{"access_token": "li-at", "expires_in": 5184000, "scope": "openid"})
	m.JSON("GET api.linkedin.com/v2/userinfo", 200, map[string]any{"sub": "m1", "name": "Li Member", "email": "m@example.com"})
	m.JSON("POST api.linkedin.com/v2/ugcPosts", 201, map[string]any{"id": "urn:li:share:1"})
	m.JSON("POST api.x.com/2/oauth2/token", 200, map[string]any{"access_token": "x-at", "refresh_token": "x-rt", "expires_in": 7200})
	m.JSON("POST api.x.com/2/tweets", 201, map[string]any{"data": map[string]any{"id": "1800000000000000001", "text": "t"}})
	m.JSON("POST graph.threads.com/oauth/access_token", 200, map[string]any{"access_token": "th-short", "user_id": "th1"})
	m.JSON("GET graph.threads.com/access_token", 200, map[string]any{"access_token": "th-long", "expires_in": 5183944})
	m.JSON("GET graph.threads.com/v1.0/me", 200, map[string]any{"id": "th1", "username": "threads_user"})
	m.JSON("POST graph.threads.com/v1.0/th1/threads", 200, map[string]any{"id": "thc1"})
	m.JSON("GET graph.threads.com/v1.0/thc1", 200, map[string]any{"status": "FINISHED"})
	m.JSON("POST graph.threads.com/v1.0/th1/threads_publish", 200, map[string]any{"id": "thp1"})
	m.JSON("POST api.instagram.com/oauth/access_token", 200, map[string]any{"access_token": "ig-short", "user_id": json.Number("17841400000000001")})
	m.JSON("GET graph.instagram.com/access_token", 200, map[string]any{"access_token": "ig-long", "expires_in": 5183944})
	m.JSON("GET graph.instagram.com/v27.0/me", 200, map[string]any{"id": "app-scoped", "user_id": "17841400000000001", "username": "ig_user", "account_type": "BUSINESS"})
	m.JSON("POST graph.instagram.com/v27.0/17841400000000001/media", 200, map[string]any{"id": "igc1"})
	m.JSON("GET graph.instagram.com/v27.0/igc1", 200, map[string]any{"status_code": "FINISHED"})
	m.JSON("POST graph.instagram.com/v27.0/17841400000000001/media_publish", 200, map[string]any{"id": "igp1"})
	m.JSON("POST www.reddit.com/api/v1/access_token", 200, map[string]any{"access_token": "rd-at", "refresh_token": "rd-rt", "expires_in": 3600})
	m.JSON("GET oauth.reddit.com/api/v1/me", 200, map[string]any{"id": "rd1", "name": "redditor"})
	m.JSON("POST oauth.reddit.com/api/submit", 200, map[string]any{"json": map[string]any{"errors": []any{}, "data": map[string]any{"name": "t3_1", "id": "1", "url": "u"}}})
	m.JSON("POST www.reddit.com/api/v1/revoke_token", 204, nil)
	m.JSON("POST api.x.com/2/oauth2/revoke", 200, map[string]any{"revoked": true})
}

func (h *harness) connect(token, platform string) resp {
	h.t.Helper()
	r := h.do("GET", "/access/"+platform+"/login", nil, "")
	if r.status != 302 {
		h.t.Fatalf("%s login: %d", platform, r.status)
	}
	loc, _ := url.Parse(r.raw.Header.Get("Location"))
	state := loc.Query().Get("state")
	if !strings.HasPrefix(state, platform+":") {
		h.t.Fatalf("%s state %q", platform, state)
	}
	return h.do("GET", "/access/"+platform+"/token?code=c0de&state="+url.QueryEscape(state), nil, token)
}

func TestConnectAndPublishEveryPlatform(t *testing.T) {
	h := newHarness(t)
	mockAllProviders(h.mock)
	token := h.signup("all@example.com")

	r := h.connect(token, "linkedin")
	h.expect(r, 200, "")
	at := r.body["response"].(map[string]any)["access_token"].(string)
	h.expect(h.do("POST", "/access/linkedin/info", map[string]any{"accessToken": at}, token), 200, "")
	h.expect(h.connect(token, "twitter"), 200, "Access token generated successfully")
	h.expect(h.connect(token, "threads"), 200, "Threads connected successfully")
	h.expect(h.connect(token, "instagram"), 200, "Instagram connected successfully")
	h.expect(h.connect(token, "reddit"), 200, "Reddit connected successfully")

	conns := h.do("GET", "/access/general/connections", nil, token).body["connections"].(map[string]any)
	wantUser := map[string]any{"linkedin": "Li Member", "twitter": nil, "threads": "threads_user", "instagram": "ig_user", "reddit": "redditor"}
	for p, u := range wantUser {
		c := conns[p].(map[string]any)
		if c["connected"] != true || c["username"] != u {
			t.Errorf("%s connection = %v", p, c)
		}
	}
	if conns["reddit"].(map[string]any)["expiresAt"] != nil || conns["threads"].(map[string]any)["expiresAt"] == nil {
		t.Errorf("expiresAt: reddit should be null (auto-refresh), threads set: %v", conns)
	}
	// Instagram stored the professional account id (user_id), not the app-scoped id.
	acct, _ := h.store.SocialAccount(context.Background(), 1, "instagram")
	if acct.ExternalID != "17841400000000001" {
		t.Fatalf("instagram external id = %q", acct.ExternalID)
	}

	h.expect(h.do("POST", "/access/linkedin/textShare", map[string]any{"text": "Hello LinkedIn"}, token), 200, "")
	h.expect(h.do("POST", "/access/twitter/shareTweet", map[string]any{"text": "Hello X"}, token), 200, "")
	h.expect(h.do("POST", "/access/threads/share", mpForm(map[string]string{"text": "Hello Threads"}, png), token), 200, "Posted to Threads")
	h.expect(h.do("POST", "/access/instagram/share", mpForm(map[string]string{"caption": "Hello Instagram"}, jpeg), token), 200, "Posted to Instagram")
	h.expect(h.do("POST", "/access/reddit/share", map[string]any{"subreddit": "r/golang", "title": "Hello", "text": "Reddit"}, token), 200, "Posted to Reddit")

	hist := h.do("GET", "/access/general/allPosts", nil, token)
	shares := hist.body["userShare"].([]any)
	labels := map[string]bool{}
	for _, s := range shares {
		labels[s.(map[string]any)["platform"].(string)] = true
	}
	if len(shares) != 5 || !labels["Linkedin"] || !labels["Twitter"] || !labels["Threads"] || !labels["Instagram"] || !labels["Reddit"] {
		t.Fatalf("history = %v", shares)
	}
	if first := shares[0].(map[string]any); !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`).MatchString(first["createdAt"].(string)) {
		t.Errorf("createdAt %q is not in Prisma's format", first["createdAt"])
	}

	// The Threads image was served from /uploads for Meta to fetch.
	img := h.mock.Find("POST graph.threads.com/v1.0/th1/threads")[0].Param("image_url")
	got, err := http.Get(img)
	if err != nil || got.StatusCode != 200 {
		t.Fatalf("uploaded image %s not served: %v %v", img, err, got)
	}
	b, _ := io.ReadAll(got.Body)
	got.Body.Close()
	if !bytes.Equal(b, png.Data) {
		t.Fatal("served image differs from the upload")
	}

	// Disconnect
	for _, p := range []string{"linkedin", "twitter", "threads", "instagram", "reddit"} {
		h.expect(h.do("DELETE", "/access/"+p+"/disconnect", nil, token), 200, publish.Names[p]+" disconnected")
	}
	h.expect(h.do("DELETE", "/access/reddit/disconnect", nil, token), 404, "No Reddit connection found")
	conns = h.do("GET", "/access/general/connections", nil, token).body["connections"].(map[string]any)
	for p, c := range conns {
		if c.(map[string]any)["connected"] != false {
			t.Errorf("%s still connected after disconnect", p)
		}
	}
}

func TestXTokenNeedsTheSignedState(t *testing.T) {
	h := newHarness(t)
	mockAllProviders(h.mock)
	token := h.signup("x@example.com")
	h.expect(h.do("GET", "/access/twitter/token", nil, token), 400, "Missing authorization code")
	h.expect(h.do("GET", "/access/twitter/token?code=c", nil, token), 400, "Missing OAuth state")
	h.expect(h.do("GET", "/access/twitter/token?code=c&state=twitter:1.x.y", nil, token), 400, "Invalid or expired OAuth state. Please try connecting again.")
	// A LinkedIn state cannot be replayed for X.
	r := h.do("GET", "/access/linkedin/login", nil, "")
	loc, _ := url.Parse(r.raw.Header.Get("Location"))
	h.expect(h.do("GET", "/access/twitter/token?code=c&state="+url.QueryEscape(loc.Query().Get("state")), nil, token), 400, "")
	if h.mock.Count("POST api.x.com/2/oauth2/token") != 0 {
		t.Fatal("no exchange should happen with a bad state")
	}
	h.expect(h.connect(token, "twitter"), 200, "")
	ex := h.mock.Find("POST api.x.com/2/oauth2/token")[0]
	if ex.Form.Get("code_verifier") == "" || !strings.HasPrefix(ex.Header.Get("Authorization"), "Basic ") {
		t.Fatal("X exchange must send the PKCE verifier and Basic auth")
	}
}

// ---------------------------------------------------------- scheduling

func TestScheduledPostsCRUD(t *testing.T) {
	h := newHarness(t)
	mockAllProviders(h.mock)
	token := h.signup("sched@example.com")
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)

	h.expect(h.do("POST", "/access/general/schedule", map[string]any{"platform": "instagram", "caption": "x", "scheduledAt": at}, token), 400, "Instagram posts require at least one image")
	h.expect(h.do("POST", "/access/general/schedule", mpForm(map[string]string{"platform": "instagram", "caption": "x", "scheduledAt": at}, jpeg), token), 400, "Connect your Instagram account before scheduling a post")
	h.expect(h.connect(token, "instagram"), 200, "")
	h.expect(h.do("POST", "/access/general/schedule", mpForm(map[string]string{"platform": "instagram", "caption": "x", "scheduledAt": "tomorrow"}, jpeg), token), 400, "")
	h.expect(h.do("POST", "/access/general/schedule", mpForm(map[string]string{"platform": "instagram", "caption": "x", "scheduledAt": time.Now().Add(-time.Minute).Format(time.RFC3339)}, jpeg), token), 400, "Cannot schedule posts for past dates or times. Please select a future date and time.")

	r := h.do("POST", "/access/general/schedule", mpForm(map[string]string{"platform": "instagram", "caption": "Later on IG", "scheduledAt": at}, jpeg, jpeg), token)
	h.expect(r, 201, "Post scheduled")
	sp := r.body["scheduledPost"].(map[string]any)
	id := int(sp["id"].(float64))
	if sp["status"] != "scheduled" || sp["mediaCount"].(float64) != 2 || sp["text"] != "Later on IG" {
		t.Fatalf("created = %v", sp)
	}
	list := h.do("GET", "/access/general/scheduled", nil, token).body["scheduledPosts"].([]any)
	if len(list) != 1 {
		t.Fatalf("list = %v", list)
	}
	h.expect(h.do("PATCH", fmt.Sprintf("/access/general/scheduled/%d", id), map[string]any{"text": strings.Repeat("c", 2201)}, token), 400, "Instagram captions are limited to 2200 characters")
	r = h.do("PATCH", fmt.Sprintf("/access/general/scheduled/%d", id), map[string]any{"text": "Edited", "scheduledAt": time.Now().Add(3 * time.Hour).Format(time.RFC3339)}, token)
	h.expect(r, 200, "Scheduled post updated")
	if r.body["scheduledPost"].(map[string]any)["text"] != "Edited" {
		t.Fatalf("edit = %v", r.body)
	}
	other := h.signup("other@example.com")
	h.expect(h.do("GET", fmt.Sprintf("/access/general/scheduled/%d", id), nil, other), 404, "Scheduled post not found")
	h.expect(h.do("DELETE", fmt.Sprintf("/access/general/scheduled/%d", id), nil, other), 404, "")
	h.expect(h.do("DELETE", fmt.Sprintf("/access/general/scheduled/%d", id), nil, token), 200, "Scheduled post cancelled")
	h.expect(h.do("DELETE", fmt.Sprintf("/access/general/scheduled/%d", id), nil, token), 404, "")

	// Reddit keeps subreddit + title, cleaned.
	h.expect(h.connect(token, "reddit"), 200, "")
	r = h.do("POST", "/access/general/schedule", map[string]any{"platform": "reddit", "subreddit": "/r/golang", "title": "T", "text": "B", "scheduledAt": at}, token)
	h.expect(r, 201, "")
	if sp := r.body["scheduledPost"].(map[string]any); sp["subreddit"] != "golang" || sp["title"] != "T" {
		t.Fatalf("reddit scheduled = %v", sp)
	}
}

// ------------------------------------------------------------------ AI

// aiReplies answers every chat completion with a valid reply for the
// schema the request asks for, and counts calls per schema.
type aiReplies struct {
	mu     sync.Mutex
	calls  map[string]int
	bodies []map[string]any
}

const liBody = "The switch took three days. Workers claim jobs with SKIP LOCKED, so the queue itself was quick to build.\n\nMost of the time went into retries and making every job safe to run twice. That meant reading each handler and asking what happens if it runs again halfway through.\n\nFor a small team, one less service matters: one fewer thing to back up, watch and get paged about.\n\nRedis did its job well. We just had no need for a second system at our volume.\n\nIf you run a small team, which piece of infrastructure did you remove last?"

func aiReplyFor(schema string) any {
	var v any
	switch schema {
	case "factcheck":
		return map[string]any{"drafts": []any{}}
	case "linkedin_variant":
		v = map[string]any{"angle": "result first", "why": "leads with the outcome", "hook": "Our job queue now runs on Postgres instead of Redis.", "body": liBody, "hashtags": []string{"#PostgreSQL"}, "firstComment": "", "charCount": 0}
	case "twitter_variant":
		v = map[string]any{"angle": "a", "why": "b", "post": "Moved our job queue from Redis to Postgres. Retries took most of the work.", "hashtags": []string{}, "thread": []string{}}
	case "threads_variant":
		v = map[string]any{"angle": "a", "why": "b", "hook": "We moved our job queue off Redis.", "body": "Retries took most of the work. Anyone else running a queue in Postgres?", "topicTag": "", "chain": []string{}}
	case "instagram_variant":
		v = map[string]any{"angle": "a", "why": "b", "hook": "Our job queue lives in Postgres now.", "body": "Retries took most of the work. What would you move next?", "hashtags": []string{"#postgres", "#backend", "#devlife"}, "hashtagPlacement": "caption", "altText": "Diagram of a job queue"}
	case "reddit_variant":
		v = map[string]any{"angle": "a", "why": "b", "title": "Moved our job queue from Redis to Postgres", "body": "We moved our job queue to Postgres with SKIP LOCKED. Retries were the hard part. Has anyone else done this?", "subreddits": []any{map[string]any{"name": "PostgreSQL", "reason": "topic"}}}
	}
	return v
}

func (a *aiReplies) handler(w http.ResponseWriter, r *testutil.Request) {
	rf, _ := r.JSON["response_format"].(map[string]any)
	js, _ := rf["json_schema"].(map[string]any)
	name, _ := js["name"].(string)
	a.mu.Lock()
	if a.calls == nil {
		a.calls = map[string]int{}
	}
	a.calls[name]++
	a.bodies = append(a.bodies, r.JSON)
	a.mu.Unlock()
	content, _ := json.Marshal(aiReplyFor(name))
	if r.JSON["stream"] == true {
		w.Header().Set("Content-Type", "text/event-stream")
		text := string(content)
		for i := 0; i < len(text); i += 40 {
			end := min(i+40, len(text))
			chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": text[i:end]}}}})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":400}}\n\ndata: [DONE]\n\n")
		return
	}
	testutil.WriteJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(content)}}},
		"usage": map[string]any{"prompt_tokens": 1000, "completion_tokens": 400}})
}

func (a *aiReplies) total() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, c := range a.calls {
		n += c
	}
	return n
}

func TestAIDraftKeepsTheOriginalContract(t *testing.T) {
	h := newHarness(t)
	token := h.signup("ai@example.com")
	h.mock.JSON("POST openrouter.ai/api/v1/chat/completions", 401, map[string]any{"error": map[string]any{"message": "No auth credentials found"}})
	replies := &aiReplies{}
	h.mock.Handle("POST api.openai.com/v1/chat/completions", func(w http.ResponseWriter, r *testutil.Request) {
		rf, _ := r.JSON["response_format"].(map[string]any)
		js, _ := rf["json_schema"].(map[string]any)
		if r.JSON["model"] != "gpt-6-luna" || r.JSON["max_completion_tokens"] == nil || r.JSON["temperature"] != nil || js["strict"] != true {
			testutil.WriteJSON(w, 400, map[string]any{"error": map[string]any{"message": "bad request shape"}})
			return
		}
		replies.handler(w, r)
	})
	r := h.do("POST", "/ai/draft", map[string]any{"prompt": "moved our job queue from redis to postgres, retries were the hard part", "platform": "twitter"}, token)
	h.expect(r, 200, "")
	content := r.body["content"].(string)
	if auth.Len(content) > 280 || r.body["provider"] != "openai" || r.body["model"] != "gpt-6-luna" || r.body["platform"] != "twitter" {
		t.Fatalf("draft (%d chars) = %v", auth.Len(content), r.body)
	}
	if vs, _ := r.body["variants"].([]any); len(vs) != 3 {
		t.Fatalf("variants = %v", r.body["variants"])
	}
	// The parallel variant calls each try OpenRouter first (they race the
	// first 401), then fall back to OpenAI.
	tried := h.mock.Count("POST openrouter.ai/api/v1/chat/completions")
	if tried < 1 || tried > 3 {
		t.Fatalf("OpenRouter is tried first, once per parallel call: %d", tried)
	}
	// OpenRouter is skipped for a while after it rejected the key.
	h.do("POST", "/ai/draft", map[string]any{"prompt": "again", "platform": "linkedin"}, token)
	if h.mock.Count("POST openrouter.ai/api/v1/chat/completions") != tried {
		t.Fatal("OpenRouter should be skipped for a while after a 401")
	}
	r = h.do("POST", "/ai/draft", map[string]any{"prompt": "moved our job queue from redis to postgres", "platform": "reddit"}, token)
	if r.body["title"] != "Moved our job queue from Redis to Postgres" || !strings.HasPrefix(r.body["body"].(string), "We moved") || !strings.HasPrefix(r.body["content"].(string), "Moved our job queue from Redis to Postgres\n\n") {
		t.Fatalf("reddit draft = %v", r.body)
	}
	h.expect(h.do("POST", "/ai/draft", map[string]any{"platform": "twitter"}, token), 400, "Prompt is required")
	h.expect(h.do("POST", "/ai/draft", map[string]any{"prompt": "x", "platform": "myspace"}, token), 400, "Unsupported platform: myspace")
	h.expect(h.do("POST", "/ai/draft", map[string]any{"prompt": strings.Repeat("a", 5001), "platform": "twitter"}, token), 400, "Prompt is too long (max 5000 characters)")
	h.mock.JSON("POST api.openai.com/v1/chat/completions", 429, map[string]any{"error": map[string]any{"message": "Rate limit reached"}})
	before := h.mock.Count("POST api.openai.com/v1/chat/completions")
	h.expect(h.do("POST", "/ai/draft", map[string]any{"prompt": "x", "platform": "threads"}, token), 502, "AI provider error: Rate limit reached")
	if n := h.mock.Count("POST api.openai.com/v1/chat/completions") - before; n != 9 {
		t.Fatalf("a 429 is retried twice (3 attempts) for each of the 3 parallel variant calls, got %d", n)
	}
}

func TestAIGenerateAllPlatformsInOneCall(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey = "" })
	token := h.signup("gen@example.com")
	replies := &aiReplies{}
	h.mock.Handle("POST api.openai.com/v1/chat/completions", replies.handler)
	r := h.do("POST", "/ai/generate", map[string]any{
		"idea":      "moved our job queue from redis to postgres using SKIP LOCKED. took three days, retries were the hard part. small team",
		"platforms": []string{"linkedin", "twitter", "threads", "instagram", "reddit"},
		"tone":      "conversational", "goal": "lesson", "length": "standard", "imageCounts": map[string]int{"instagram": 1},
	}, token)
	h.expect(r, 200, "")
	results := r.body["results"].(map[string]any)
	for _, p := range []string{"linkedin", "twitter", "threads", "instagram", "reddit"} {
		res, ok := results[p].(map[string]any)
		if !ok {
			t.Fatalf("no result for %s: %v", p, r.body)
		}
		vs := res["variants"].([]any)
		v := vs[0].(map[string]any)
		if len(vs) != 3 || v["text"] == "" || v["checks"] == nil || res["promptVersion"] == "" {
			t.Fatalf("%s result = %v", p, res)
		}
	}
	li := results["linkedin"].(map[string]any)["variants"].([]any)[0].(map[string]any)
	if !strings.HasSuffix(li["text"].(string), "#PostgreSQL") || li["hook"] == "" {
		t.Fatalf("linkedin variant = %v", li)
	}
	if w := results["instagram"].(map[string]any)["warnings"].([]any); len(w) != 0 {
		t.Fatalf("an image was attached for Instagram, no warning expected: %v", w)
	}
	q := r.body["aiQuota"].(map[string]any)
	if q["used"].(float64) != 5 || q["limit"].(float64) != 30 || q["remaining"].(float64) != 25 {
		t.Fatalf("aiQuota = %v", q)
	}
	var n int
	h.store.Pool().QueryRow(context.Background(), `SELECT count(*) FROM "AIUsage" WHERE "status" = 'done' AND "promptTokens" > 0`).Scan(&n) //nolint:errcheck
	if n != 5 {
		t.Fatalf("usage rows done = %d", n)
	}
	me := h.do("GET", "/auth/me", nil, token)
	if me.body["aiQuota"].(map[string]any)["used"].(float64) != 5 {
		t.Fatalf("/auth/me aiQuota = %v", me.body["aiQuota"])
	}
	// The browser never sees a prompt: no system prompt text in the response.
	raw, _ := json.Marshal(r.body)
	if strings.Contains(string(raw), "Never invent numbers") || strings.Contains(string(raw), "or-key") || strings.Contains(string(raw), "oa-key") {
		t.Fatal("prompts or keys leaked into the response")
	}

	h.expect(h.do("POST", "/ai/generate", map[string]any{"idea": "x", "platforms": []string{}}, token), 400, "Choose at least one platform")
	h.expect(h.do("POST", "/ai/generate", map[string]any{"idea": "x", "platforms": []string{"myspace"}}, token), 400, "Unsupported platform: myspace")
	h.expect(h.do("POST", "/ai/generate", map[string]any{"platforms": []string{"linkedin"}}, token), 400, "Idea is required")
	h.expect(h.do("POST", "/ai/generate", map[string]any{"idea": "x", "platforms": []string{"linkedin"}, "tone": "angry"}, token), 400, "")
	h.expect(h.do("POST", "/ai/generate", map[string]any{"idea": "x", "platforms": []string{"linkedin"}, "links": []string{"ftp://x"}}, token), 400, "")
	h.expect(h.do("POST", "/ai/generate", map[string]any{"idea": "x", "platforms": []string{"linkedin"}}, ""), 401, "No token provided")
}

func TestAIGenerateStream(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey = "" })
	token := h.signup("stream@example.com")
	h.mock.Handle("POST api.openai.com/v1/chat/completions", (&aiReplies{}).handler)
	body, _ := json.Marshal(map[string]any{"idea": "moved our job queue from redis to postgres using SKIP LOCKED. took three days, retries were the hard part. small team",
		"platforms": []string{"linkedin", "twitter"}})
	req, _ := http.NewRequest("POST", h.ts.URL+"/ai/generate/stream", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, content type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	raw, _ := io.ReadAll(resp.Body)
	counts := map[string]int{}
	var order []string
	var done map[string]any
	for _, block := range strings.Split(string(raw), "\n\n") {
		var ev, data string
		for _, line := range strings.Split(block, "\n") {
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				ev = v
			} else if v, ok := strings.CutPrefix(line, "data: "); ok {
				data = v
			}
		}
		if ev == "" {
			continue
		}
		counts[ev]++
		order = append(order, ev)
		if ev == "done" {
			json.Unmarshal([]byte(data), &done) //nolint:errcheck
		}
	}
	if counts["delta"] == 0 || counts["variant"] != 6 || counts["result"] != 2 || counts["done"] != 1 || order[len(order)-1] != "done" {
		t.Fatalf("events = %v (order %v)", counts, order)
	}
	if order[0] != "delta" {
		t.Fatalf("text must stream before the first checked variant, got %v first", order[0])
	}
	if q := done["aiQuota"].(map[string]any); q["used"].(float64) != 2 {
		t.Fatalf("aiQuota = %v", q)
	}
	// Errors before the stream starts are plain JSON.
	h.expect(h.do("POST", "/ai/generate/stream", map[string]any{"idea": "x", "platforms": []string{"myspace"}}, token), 400, "Unsupported platform: myspace")
}

func TestAIGenerateReportsPartialFailures(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey = "" })
	token := h.signup("partial@example.com")
	replies := &aiReplies{}
	h.mock.Handle("POST api.openai.com/v1/chat/completions", func(w http.ResponseWriter, r *testutil.Request) {
		if strings.Contains(fmt.Sprint(r.JSON["response_format"]), "reddit_variant") {
			testutil.WriteJSON(w, 400, map[string]any{"error": map[string]any{"message": "Invalid prompt"}})
			return
		}
		replies.handler(w, r)
	})
	r := h.do("POST", "/ai/generate", map[string]any{"idea": "moved our queue to postgres", "platforms": []string{"twitter", "reddit"}}, token)
	h.expect(r, 200, "")
	if _, ok := r.body["results"].(map[string]any)["twitter"]; !ok {
		t.Fatal("twitter should succeed")
	}
	if e := r.body["errors"].(map[string]any)["reddit"]; e != "AI provider error: Invalid prompt" {
		t.Fatalf("errors = %v", r.body["errors"])
	}
	if q := r.body["aiQuota"].(map[string]any); q["used"].(float64) != 1 {
		t.Fatalf("a failed platform must not count against the quota: %v", q)
	}
}

func TestAIQuotaAndRateLimit(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey, c.AIDailyLimitFree, c.AIRateLimitPerMinute = "", 3, 100 })
	token := h.signup("quota@example.com")
	h.mock.Handle("POST api.openai.com/v1/chat/completions", (&aiReplies{}).handler)
	body := map[string]any{"idea": "moved our queue to postgres", "platforms": []string{"twitter", "threads"}}
	h.expect(h.do("POST", "/ai/generate", body, token), 200, "")
	h.expect(h.do("POST", "/ai/regenerate", map[string]any{"idea": "moved our queue to postgres", "platform": "twitter"}, token), 200, "")
	r := h.do("POST", "/ai/generate", body, token)
	h.expect(r, 429, "Daily AI limit reached for the FREE plan (3 drafts in 24 hours). Each platform drafted counts as one.")
	// Paid plans without a cap are not limited.
	h.store.Pool().Exec(context.Background(), `UPDATE "User" SET "Subscription" = 'ENTERPRISE'`) //nolint:errcheck
	h.expect(h.do("POST", "/ai/generate", body, token), 200, "")

	rl := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey, c.AIRateLimitPerMinute = "", 4 })
	tok := rl.signup("rate@example.com")
	rl.mock.Handle("POST api.openai.com/v1/chat/completions", (&aiReplies{}).handler)
	five := map[string]any{"idea": "x y z", "platforms": []string{"linkedin", "twitter", "threads", "instagram", "reddit"}}
	rl.expect(rl.do("POST", "/ai/generate", five, tok), 429, "Too many AI requests, please wait a minute and try again.")
	rl.expect(rl.do("POST", "/ai/regenerate", map[string]any{"idea": "x y z", "platform": "twitter"}, tok), 200, "")
}

func TestAIRegenerateAndRewrite(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey = "" })
	token := h.signup("rewrite@example.com")
	replies := &aiReplies{}
	h.mock.Handle("POST api.openai.com/v1/chat/completions", replies.handler)
	r := h.do("POST", "/ai/regenerate", map[string]any{"idea": "moved our queue to postgres", "platform": "linkedin", "avoidHooks": []string{"OLD HOOK ONE"}}, token)
	h.expect(r, 200, "")
	if r.body["result"].(map[string]any)["platform"] != "linkedin" {
		t.Fatalf("regenerate = %v", r.body)
	}
	if !anyUserMessage(replies, "OLD HOOK ONE") {
		t.Fatal("regenerate must ask for hooks different from the ones shown")
	}
	r = h.do("POST", "/ai/rewrite", map[string]any{"idea": "moved our queue to postgres", "platform": "linkedin", "action": "shorter",
		"draft": map[string]any{"text": "Our queue runs on Postgres now. It took three days."}}, token)
	h.expect(r, 200, "")
	if !anyUserMessage(replies, "Our queue runs on Postgres now. It took three days.") || !anyUserMessage(replies, "about half the current length") {
		t.Fatal("the rewrite prompt must carry the draft and the action")
	}
	h.expect(h.do("POST", "/ai/rewrite", map[string]any{"platform": "linkedin", "action": "louder", "text": "x"}, token), 400, "Unsupported rewrite action: louder (use shorter, punchier, personal or professional)")
	h.expect(h.do("POST", "/ai/rewrite", map[string]any{"platform": "linkedin", "action": "shorter"}, token), 400, "Draft text is required")
	h.expect(h.do("POST", "/ai/regenerate", map[string]any{"idea": "x", "platform": "myspace"}, token), 400, "Unsupported platform: myspace")
	// A hand-written draft with no idea is its own source.
	h.expect(h.do("POST", "/ai/rewrite", map[string]any{"platform": "twitter", "action": "punchier", "text": "We moved our queue to Postgres."}, token), 200, "")
}

func anyUserMessage(a *aiReplies, substr string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, b := range a.bodies {
		msgs := b["messages"].([]any)
		if strings.Contains(msgs[1].(map[string]any)["content"].(string), substr) {
			return true
		}
	}
	return false
}

func TestAIDraftNotConfigured(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.OpenRouterAPIKey, c.OpenAIAPIKey = "", "" })
	token := h.signup("noai@example.com")
	h.expect(h.do("POST", "/ai/draft", map[string]any{"prompt": "x", "platform": "twitter"}, token), 503, ai.ErrNotConfigured.Error())
	h.expect(h.do("POST", "/ai/generate", map[string]any{"idea": "x", "platforms": []string{"twitter"}}, token), 503, ai.ErrNotConfigured.Error())
}

// --------------------------------------------------- CORS, 404, limits

func TestCORS(t *testing.T) {
	h := newHarness(t)
	r := h.do("OPTIONS", "/auth/login", nil, "", "Origin", "http://localhost:8091", "Access-Control-Request-Method", "POST")
	if r.status != 204 || r.raw.Header.Get("Access-Control-Allow-Origin") != "http://localhost:8091" || r.raw.Header.Get("Access-Control-Allow-Credentials") != "true" ||
		r.raw.Header.Get("Access-Control-Allow-Methods") != "GET,POST,PUT,DELETE,PATCH,OPTIONS" || r.raw.Header.Get("Access-Control-Allow-Headers") != "Content-Type,Authorization,X-Requested-With" {
		t.Fatalf("preflight = %d %v", r.status, r.raw.Header)
	}
	locked := newHarness(t, func(c *config.Config) { c.CORSOrigins = []string{"https://app.oneprompt.example"} })
	r = locked.do("GET", "/health", nil, "", "Origin", "https://evil.example")
	if r.raw.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unlisted origin must not be allowed when CORS_ORIGINS is set")
	}
	r = locked.do("GET", "/health", nil, "", "Origin", "https://app.oneprompt.example")
	if r.raw.Header.Get("Access-Control-Allow-Origin") != "https://app.oneprompt.example" {
		t.Fatal("listed origin must be allowed")
	}
}

func TestNotFoundAndBadJSON(t *testing.T) {
	h := newHarness(t)
	h.expect(h.do("GET", "/nope", nil, ""), 404, "Cannot GET /nope")
	h.expect(h.do("GET", "/auth/login", nil, ""), 404, "Cannot GET /auth/login")
	req, _ := http.NewRequest("POST", h.ts.URL+"/auth/login", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	r, _ := http.DefaultClient.Do(req)
	if r.StatusCode != 400 {
		t.Fatalf("malformed JSON = %d", r.StatusCode)
	}
	r.Body.Close()
	h.expect(h.do("GET", "/health", nil, ""), 200, "")
}

func TestAuthRateLimit(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.AuthRateLimitPerMinute = 3 })
	for i := 0; i < 3; i++ {
		h.expect(h.do("POST", "/auth/login", map[string]any{"email": "a@b.co", "password": "x"}, ""), 404, "")
	}
	h.expect(h.do("POST", "/auth/login", map[string]any{"email": "a@b.co", "password": "x"}, ""), 429, "Too many requests, please try again later.")
	// Other routes have their own budget.
	h.expect(h.do("POST", "/auth/otp", map[string]any{}, ""), 400, "")
}

func TestStatusEndpoints(t *testing.T) {
	h := newHarness(t)
	mockAllProviders(h.mock)
	token := h.signup("status@example.com")
	for _, p := range []string{"linkedin", "twitter", "threads", "instagram", "reddit"} {
		h.expect(h.do("GET", "/access/"+p+"/status", nil, token), 404, "User not found")
	}
	h.connect(token, "linkedin")
	r := h.do("GET", "/access/linkedin/status", nil, token)
	if r.status != 200 || r.body["status"] != true {
		t.Fatalf("linkedin status = %v", r.body)
	}
	h.connect(token, "reddit")
	r = h.do("GET", "/access/reddit/status", nil, token)
	if r.body["connected"] != true || r.body["username"] != "redditor" || r.body["expiresAt"] != nil {
		t.Fatalf("reddit status = %v", r.body)
	}
}

func TestConnectUnconfiguredPlatformReturnsToDashboard(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.Threads = config.OAuthApp{} })
	r := h.do("GET", "/access/threads/login", nil, "")
	loc, _ := url.Parse(r.raw.Header.Get("Location"))
	if r.status != 302 || loc.Host != "app.test" || loc.Path != "/dashboard" || loc.Query().Get("error") != "not_configured" || !strings.Contains(loc.Query().Get("error_description"), "Threads is not set up") {
		t.Fatalf("got %d %s", r.status, loc)
	}
}

func TestNoEmailMeansSignupAndResetSaySo(t *testing.T) {
	ok := newHarness(t)
	r := ok.do("GET", "/auth/options", nil, "")
	if r.status != 200 || r.body["emailVerification"] != true || r.body["signup"] != true {
		t.Fatalf("options with email = %d %v", r.status, r.body)
	}

	h := newHarnessWithMail(t, mail.New(mail.SMTPConfig{}, false, testutil.Logger()))
	// An account created while email worked.
	hash, _ := auth.HashPassword("Str0ng#Pass")
	if _, err := h.store.CreateUser(context.Background(), "Before", "before@example.com", hash); err != nil {
		t.Fatal(err)
	}
	if err := h.store.MarkVerified(context.Background(), "before@example.com"); err != nil {
		t.Fatal(err)
	}
	r = h.do("GET", "/auth/options", nil, "")
	if r.status != 200 || r.body["emailVerification"] != false || r.body["signup"] != false || r.body["passwordReset"] != false ||
		!strings.Contains(r.msg(), "isn't available yet") {
		t.Fatalf("options without email = %d %v", r.status, r.body)
	}
	h.expect(h.do("POST", "/auth/signup", map[string]any{"name": "New User", "email": "new@example.com", "password": "Str0ng#Pass"}, ""), 503, msgSignupUnavailable)
	h.expect(h.do("POST", "/auth/login", map[string]any{"email": "new@example.com", "password": "Str0ng#Pass"}, ""), 404, "User does not exists")
	h.expect(h.do("POST", "/auth/otp", map[string]any{"email": "before@example.com"}, ""), 503, msgOTPUnavailable)
	// Same answer for an unknown address: nothing to learn about accounts.
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "before@example.com"}, ""), 503, msgResetUnavailable)
	h.expect(h.do("POST", "/auth/resetPassword", map[string]any{"email": "nobody@example.com"}, ""), 503, msgResetUnavailable)
	// Existing accounts still sign in.
	h.expect(h.do("POST", "/auth/login", map[string]any{"email": "before@example.com", "password": "Str0ng#Pass"}, ""), 200, "User logged in successfully")
}

func TestConnectionsReportUnconfiguredPlatforms(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.Threads = config.OAuthApp{}; c.X = config.OAuthApp{RedirectURI: "http://app.test/dashboard"} })
	token := h.signup("conf@example.com")
	r := h.do("GET", "/access/general/connections", nil, token)
	h.expect(r, 200, "")
	conns := r.body["connections"].(map[string]any)
	want := map[string]bool{"linkedin": true, "twitter": false, "threads": false, "instagram": true, "reddit": true}
	for p, configured := range want {
		c := conns[p].(map[string]any)
		if c["configured"] != configured || c["connected"] != false {
			t.Errorf("%s = %v, want configured=%v", p, c, configured)
		}
	}
}

func TestDrafts(t *testing.T) {
	h := newHarness(t)
	token := h.signup("drafts@example.com")
	h.expect(h.do("POST", "/access/general/drafts", map[string]any{"platform": "myspace", "text": "x"}, token), 400, "Unsupported platform: myspace")
	h.expect(h.do("POST", "/access/general/drafts", map[string]any{"platform": "linkedin", "text": "  "}, token), 400, "A draft needs some text")
	h.expect(h.do("POST", "/access/general/drafts", map[string]any{"platform": "twitter", "text": strings.Repeat("a", 281)}, token), 400, "X posts are limited to 280 characters")
	h.expect(h.do("POST", "/access/general/drafts", map[string]any{"platform": "linkedin", "text": "x"}, ""), 401, "No token provided")

	// No connected account is needed.
	r := h.do("POST", "/access/general/drafts", map[string]any{"platform": "linkedin", "text": "Draft for later"}, token)
	h.expect(r, 201, "Draft saved")
	sp := r.body["scheduledPost"].(map[string]any)
	id := int(sp["id"].(float64))
	if sp["status"] != "draft" || sp["text"] != "Draft for later" || sp["platform"] != "linkedin" {
		t.Fatalf("draft = %v", sp)
	}
	r = h.do("POST", "/access/general/drafts", map[string]any{"platform": "reddit", "title": "Only a title", "subreddit": "r/golang"}, token)
	h.expect(r, 201, "Draft saved")
	if rd := r.body["scheduledPost"].(map[string]any); rd["title"] != "Only a title" || rd["subreddit"] != "golang" {
		t.Fatalf("reddit draft = %v", rd)
	}

	list := h.do("GET", "/access/general/scheduled", nil, token)
	if posts := list.body["scheduledPosts"].([]any); len(posts) != 2 {
		t.Fatalf("scheduled list = %v", list.body)
	}
	// The scheduler never claims a draft, however old.
	claimed, err := h.store.ClaimDuePosts(context.Background(), time.Now().Add(48*time.Hour), 10)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("claimed = %v, %v", claimed, err)
	}
	h.expect(h.do("PATCH", fmt.Sprintf("/access/general/scheduled/%d", id), map[string]any{"text": "edit"}, token), 409, "")

	other := h.signup("other-drafts@example.com")
	h.expect(h.do("DELETE", fmt.Sprintf("/access/general/scheduled/%d", id), nil, other), 404, "Scheduled post not found")
	h.expect(h.do("DELETE", fmt.Sprintf("/access/general/scheduled/%d", id), nil, token), 200, "")
	if posts := h.do("GET", "/access/general/scheduled", nil, token).body["scheduledPosts"].([]any); len(posts) != 1 {
		t.Fatalf("after delete = %v", posts)
	}
}
