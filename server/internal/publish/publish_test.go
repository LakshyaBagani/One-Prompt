package publish

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/outbound"
	"github.com/LakshyaBagani/One-Prompt/server/internal/testutil"
)

var (
	png  = media.File{Filename: "a.png", MimeType: "image/png", Data: []byte("\x89PNG fake")}
	jpeg = media.File{Filename: "a.jpg", MimeType: "image/jpeg", Data: []byte("\xff\xd8\xff fake")}
)

type env struct {
	svc   *Service
	store *db.Store
	mock  *testutil.Mock
	user  int
}

func setup(t *testing.T) *env {
	t.Helper()
	pool := testutil.NewDB(t)
	store := db.NewStore(pool)
	m := testutil.NewMock(t)
	cfg := &config.Config{
		X:                     config.OAuthApp{ClientID: "x-id", ClientSecret: "x-secret", RedirectURI: "http://app.test/dashboard"},
		Threads:               config.OAuthApp{ClientID: "th-id", ClientSecret: "th-secret", RedirectURI: "http://app.test/dashboard"},
		Instagram:             config.OAuthApp{ClientID: "ig-id", ClientSecret: "ig-secret", RedirectURI: "http://app.test/dashboard"},
		Reddit:                config.OAuthApp{ClientID: "rd-id", ClientSecret: "rd-secret", RedirectURI: "http://app.test/dashboard"},
		RedditUserAgent:       "web:oneprompt-test:v1 (by /u/test)",
		InstagramGraphVersion: "v27.0",
		ThreadsGraphVersion:   "v1.0",
	}
	hc := outbound.NewClient(m.URL, 5*time.Second)
	svc := &Service{
		Store: store, OAuth: oauth.NewClient(cfg, hc, auth.NewTokens("s")), HTTP: hc,
		Media: &media.Store{Dir: t.TempDir(), BaseURL: "https://api.oneprompt.test"},
		Cfg:   cfg, Log: testutil.Logger(),
		PollInterval: time.Millisecond, PollTimeout: 2 * time.Second,
	}
	u, err := store.CreateUser(context.Background(), "Test User", "t@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	return &env{svc: svc, store: store, mock: m, user: u.ID}
}

func strp(s string) *string { return &s }

func (e *env) connectLinkedIn(t *testing.T, expires time.Time) {
	ctx := context.Background()
	if err := e.store.UpsertLinkedinToken(ctx, e.user, "li-token", expires); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CreateLinkedinData(ctx, db.LinkedinData{URN: "urn:li:person:abc", Email: "m@example.com", UserID: e.user}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) connectSocial(t *testing.T, platform, id string, expires *time.Time, refresh *string) {
	if err := e.store.UpsertSocialAccount(context.Background(), db.SocialAccount{
		UserID: e.user, Platform: platform, ExternalID: id, Username: strp("me"), AccessToken: platform + "-token", RefreshToken: refresh, ExpiresAt: expires,
	}); err != nil {
		t.Fatal(err)
	}
}

func in(d time.Duration) *time.Time { t := time.Now().Add(d); return &t }

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatalf("want *publish.Error, got %T %v", err, err)
	}
	return pe
}

// ------------------------------------------------------------- validation

func TestValidate(t *testing.T) {
	big := media.File{Filename: "big.jpg", MimeType: "image/jpeg", Data: make([]byte, 9<<20)}
	mov := media.File{Filename: "v.mp4", MimeType: "video/mp4", Data: []byte("v")}
	pdf := media.File{Filename: "d.pdf", MimeType: "application/pdf", Data: []byte("%PDF")}
	cases := []struct {
		name, platform string
		req            Request
		want           string
	}{
		{"linkedin empty", oauth.LinkedIn, Request{Text: "  "}, "Post text cannot be empty"},
		{"linkedin too long", oauth.LinkedIn, Request{Text: strings.Repeat("a", 3001)}, "LinkedIn posts are limited to 3000 characters"},
		{"linkedin pdf", oauth.LinkedIn, Request{Files: []media.File{pdf}}, "Only images (JPEG, PNG, GIF, WebP) and videos (MP4, AVI, MOV, WMV, FLV, WebM) are allowed"},
		{"linkedin video+image", oauth.LinkedIn, Request{Files: []media.File{mov, png}}, "A LinkedIn post can have up to 10 images or one video, not both"},
		{"linkedin ok media", oauth.LinkedIn, Request{Files: []media.File{png, jpeg}}, ""},
		{"x empty", oauth.X, Request{}, "Text must be 1-280 characters"},
		{"x 281", oauth.X, Request{Text: strings.Repeat("a", 281)}, "Text must be 1-280 characters"},
		{"x emoji counts double", oauth.X, Request{Text: strings.Repeat("😀", 141)}, "Text must be 1-280 characters"},
		{"x 5 images", oauth.X, Request{Text: "hi", Files: []media.File{png, png, png, png, png}}, "You can upload a maximum of 4 images"},
		{"x pdf", oauth.X, Request{Text: "hi", Files: []media.File{pdf}}, "Only JPEG, PNG, GIF, and WebP images are allowed"},
		{"x ok", oauth.X, Request{Text: strings.Repeat("a", 280)}, ""},
		{"threads empty", oauth.Threads, Request{Text: " "}, "Post text cannot be empty"},
		{"threads image only ok", oauth.Threads, Request{Files: []media.File{png}}, ""},
		{"threads 501", oauth.Threads, Request{Text: strings.Repeat("a", 501)}, "Threads posts are limited to 500 characters"},
		{"threads webp", oauth.Threads, Request{Text: "x", Files: []media.File{{Filename: "a.webp", MimeType: "image/webp", Data: []byte("x")}}}, "Threads only accepts JPEG and PNG images"},
		{"threads 9MB", oauth.Threads, Request{Text: "x", Files: []media.File{big}}, "Threads images must be 8 MB or smaller"},
		{"instagram no image", oauth.Instagram, Request{Text: "caption"}, "Instagram posts require at least one image"},
		{"instagram png", oauth.Instagram, Request{Files: []media.File{png}}, "Instagram only accepts JPEG images (a.png)"},
		{"instagram 2201", oauth.Instagram, Request{Text: strings.Repeat("a", 2201), Files: []media.File{jpeg}}, "Instagram captions are limited to 2200 characters"},
		{"instagram 31 hashtags", oauth.Instagram, Request{Text: strings.Repeat("#tag ", 31), Files: []media.File{jpeg}}, "Instagram captions can include at most 30 hashtags"},
		{"instagram 11 images", oauth.Instagram, Request{Files: []media.File{jpeg, jpeg, jpeg, jpeg, jpeg, jpeg, jpeg, jpeg, jpeg, jpeg, jpeg}}, "Maximum 10 images allowed"},
		{"instagram ok", oauth.Instagram, Request{Text: "hi #go", Files: []media.File{jpeg}}, ""},
		{"reddit no sub", oauth.Reddit, Request{Title: "t"}, "Subreddit is required"},
		{"reddit r/ only", oauth.Reddit, Request{Subreddit: "r/", Title: "t"}, "Subreddit is required"},
		{"reddit no title", oauth.Reddit, Request{Subreddit: "golang"}, "Title is required"},
		{"reddit 301 title", oauth.Reddit, Request{Subreddit: "golang", Title: strings.Repeat("t", 301)}, "Reddit titles are limited to 300 characters"},
		{"reddit 40001 body", oauth.Reddit, Request{Subreddit: "golang", Title: "t", Text: strings.Repeat("b", 40001)}, "Reddit posts are limited to 40000 characters"},
		{"reddit ok", oauth.Reddit, Request{Subreddit: "/r/golang", Title: "t", Text: "b"}, ""},
	}
	for _, c := range cases {
		err := Validate(c.platform, c.req)
		got := ""
		if err != nil {
			got = err.Message
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestQuota(t *testing.T) {
	cases := []struct {
		plan  string
		count int
		want  string
	}{
		{"FREE", 3, ""}, {"FREE", 4, "Free post limit reached"},
		{"PROFESSIONAL", 4, ""}, {"PROFESSIONAL", 30, ""}, {"PROFESSIONAL", 31, "Premium post limit reached"},
		{"ENTERPRISE", 1000, ""},
	}
	for _, c := range cases {
		err := QuotaError(&db.User{Subscription: c.plan, FreeCount: c.count})
		got := ""
		if err != nil {
			got = err.Message
		}
		if got != c.want {
			t.Errorf("%s/%d: got %q want %q", c.plan, c.count, got, c.want)
		}
	}
	q := QuotaFor(&db.User{Subscription: "FREE", FreeCount: 1})
	if *q.Limit != 4 || *q.Remaining != 3 {
		t.Errorf("FREE quota = %+v", q)
	}
	if q := QuotaFor(&db.User{Subscription: "ENTERPRISE"}); q.Limit != nil {
		t.Errorf("uncapped plan should have no limit: %+v", q)
	}
}

// --------------------------------------------------------------- LinkedIn

func TestLinkedInTextUsesHeaderIDWhenBodyEmpty(t *testing.T) {
	e := setup(t)
	e.connectLinkedIn(t, time.Now().Add(24*time.Hour))
	e.mock.Handle("POST api.linkedin.com/v2/ugcPosts", func(w http.ResponseWriter, r *testutil.Request) {
		w.Header().Set("X-RestLi-Id", "urn:li:share:42")
		w.WriteHeader(201)
	})
	res, err := e.svc.Publish(context.Background(), oauth.LinkedIn, Request{UserID: e.user, Text: "Hello LinkedIn"})
	if err != nil {
		t.Fatal(err)
	}
	if res.PostID != "urn:li:share:42" || res.Label != "Linkedin" {
		t.Fatalf("result = %+v", res)
	}
	r := e.mock.Find("POST api.linkedin.com/v2/ugcPosts")[0]
	content := r.JSON["specificContent"].(map[string]any)["com.linkedin.ugc.ShareContent"].(map[string]any)
	if r.JSON["author"] != "urn:li:person:abc" || content["shareCommentary"].(map[string]any)["text"] != "Hello LinkedIn" || content["shareMediaCategory"] != "NONE" {
		t.Errorf("payload = %v", r.JSON)
	}
	if r.Header.Get("Authorization") != "Bearer li-token" || r.Header.Get("X-Restli-Protocol-Version") != "2.0.0" {
		t.Errorf("headers = %v", r.Header)
	}
}

func TestLinkedInImagesRegisterUploadAndPost(t *testing.T) {
	e := setup(t)
	e.connectLinkedIn(t, time.Now().Add(24*time.Hour))
	var n int32
	e.mock.Handle("POST api.linkedin.com/v2/assets", func(w http.ResponseWriter, r *testutil.Request) {
		k := atomic.AddInt32(&n, 1)
		if k == 2 { // the second file fails to register: skipped, the rest is posted
			testutil.WriteJSON(w, 500, map[string]any{"message": "boom"})
			return
		}
		testutil.WriteJSON(w, 200, map[string]any{"value": map[string]any{
			"uploadMechanism": map[string]any{"com.linkedin.digitalmedia.uploading.MediaUploadHttpRequest": map[string]any{"uploadUrl": "https://api.linkedin.com/mediaUpload/x"}},
			"asset":           "urn:li:digitalmediaAsset:A",
		}})
	})
	e.mock.Handle("PUT api.linkedin.com/mediaUpload/x", func(w http.ResponseWriter, r *testutil.Request) { w.WriteHeader(201) })
	e.mock.JSON("POST api.linkedin.com/v2/ugcPosts", 201, map[string]any{"id": "urn:li:share:7"})
	res, err := e.svc.Publish(context.Background(), oauth.LinkedIn, Request{UserID: e.user, Text: "pics", Files: []media.File{png, jpeg, png}})
	if err != nil {
		t.Fatal(err)
	}
	if res.PostID != "urn:li:share:7" {
		t.Fatalf("post id = %q", res.PostID)
	}
	if got := e.mock.Count("PUT api.linkedin.com/mediaUpload/x"); got != 2 {
		t.Errorf("uploads = %d, want 2", got)
	}
	post := e.mock.Find("POST api.linkedin.com/v2/ugcPosts")[0].JSON
	content := post["specificContent"].(map[string]any)["com.linkedin.ugc.ShareContent"].(map[string]any)
	if content["shareMediaCategory"] != "IMAGE" || len(content["media"].([]any)) != 2 {
		t.Errorf("content = %v", content)
	}
	if reg := e.mock.Find("POST api.linkedin.com/v2/assets")[0]; reg.Query.Get("action") != "registerUpload" {
		t.Errorf("register query = %v", reg.Query)
	}
}

func TestLinkedInAllUploadsFail(t *testing.T) {
	e := setup(t)
	e.connectLinkedIn(t, time.Now().Add(24*time.Hour))
	e.mock.JSON("POST api.linkedin.com/v2/assets", 500, map[string]any{"message": "down"})
	_, err := e.svc.Publish(context.Background(), oauth.LinkedIn, Request{UserID: e.user, Files: []media.File{png}})
	if pe := asError(t, err); pe.Status != 500 || pe.Message != "Failed to upload any files" {
		t.Fatalf("err = %+v", pe)
	}
}

func TestLinkedInExpiredTokenIsInvalidated(t *testing.T) {
	e := setup(t)
	e.connectLinkedIn(t, time.Now().Add(-time.Minute))
	_, err := e.svc.Publish(context.Background(), oauth.LinkedIn, Request{UserID: e.user, Text: "x"})
	if pe := asError(t, err); pe.Status != 401 || !strings.Contains(pe.Message, "expired") {
		t.Fatalf("err = %+v", pe)
	}
	tok, _ := e.store.LinkedinToken(context.Background(), e.user)
	if tok.Valid {
		t.Fatal("expired token should be marked invalid")
	}
	_, err = e.svc.Publish(context.Background(), oauth.LinkedIn, Request{UserID: e.user, Text: "x"})
	if pe := asError(t, err); pe.Status != 401 || !strings.Contains(pe.Message, "invalid") {
		t.Fatalf("second err = %+v", pe)
	}
}

func TestNotConnected(t *testing.T) {
	e := setup(t)
	for p, want := range map[string]string{
		oauth.LinkedIn: "No LinkedIn record found", oauth.X: "User not found",
		oauth.Threads: "No Threads record found", oauth.Reddit: "No Reddit record found",
	} {
		req := Request{UserID: e.user, Text: "hello", Title: "t", Subreddit: "s"}
		_, err := e.svc.Publish(context.Background(), p, req)
		if pe := asError(t, err); pe.Status != 404 || pe.Message != want {
			t.Errorf("%s: %+v", p, pe)
		}
	}
}

// ---------------------------------------------------------------------- X

func TestXTextAndImages(t *testing.T) {
	e := setup(t)
	if err := e.store.UpsertTwitterToken(context.Background(), e.user, "x-at", "x-rt", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var ids int32
	e.mock.Handle("POST api.x.com/2/media/upload", func(w http.ResponseWriter, r *testutil.Request) {
		testutil.WriteJSON(w, 200, map[string]any{"data": map[string]any{"id": "m" + string(rune('0'+atomic.AddInt32(&ids, 1)))}})
	})
	e.mock.JSON("POST api.x.com/2/tweets", 201, map[string]any{"data": map[string]any{"id": "1900000000000000001", "text": "hi"}})

	res, err := e.svc.Publish(context.Background(), oauth.X, Request{UserID: e.user, Text: "hi", Files: []media.File{png, jpeg}})
	if err != nil {
		t.Fatal(err)
	}
	if res.PostID != "1900000000000000001" {
		t.Fatalf("post id %q (large ids must survive JSON decoding)", res.PostID)
	}
	ups := e.mock.Find("POST api.x.com/2/media/upload")
	if len(ups) != 2 || ups[0].Form.Get("media_category") != "tweet_image" || len(ups[0].Files) != 1 || ups[0].Files[0] != "media" {
		t.Fatalf("uploads = %+v", ups)
	}
	tweet := e.mock.Find("POST api.x.com/2/tweets")[0]
	mediaIDs := tweet.JSON["media"].(map[string]any)["media_ids"].([]any)
	if tweet.JSON["text"] != "hi" || len(mediaIDs) != 2 || mediaIDs[0] != "m1" || tweet.Header.Get("Authorization") != "Bearer x-at" {
		t.Fatalf("tweet = %+v", tweet.JSON)
	}
}

func TestXRefreshesExpiredTokenAndStoresRotation(t *testing.T) {
	e := setup(t)
	if err := e.store.UpsertTwitterToken(context.Background(), e.user, "old-at", "old-rt", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.mock.JSON("POST api.x.com/2/oauth2/token", 200, map[string]any{"access_token": "new-at", "refresh_token": "new-rt", "expires_in": 7200})
	e.mock.JSON("POST api.x.com/2/tweets", 201, map[string]any{"data": map[string]any{"id": "5"}})
	if _, err := e.svc.Publish(context.Background(), oauth.X, Request{UserID: e.user, Text: "after refresh"}); err != nil {
		t.Fatal(err)
	}
	if got := e.mock.Find("POST api.x.com/2/tweets")[0].Header.Get("Authorization"); got != "Bearer new-at" {
		t.Errorf("tweet used %q", got)
	}
	tok, _ := e.store.TwitterToken(context.Background(), e.user)
	if tok.AccessToken != "new-at" || tok.RefreshToken != "new-rt" || !tok.ExpiresAt.After(time.Now().Add(time.Hour)) {
		t.Errorf("stored token = %+v", tok)
	}
}

func TestXConcurrentPublishesRefreshOnce(t *testing.T) {
	e := setup(t)
	if err := e.store.UpsertTwitterToken(context.Background(), e.user, "old-at", "old-rt", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var refreshes int32
	e.mock.Handle("POST api.x.com/2/oauth2/token", func(w http.ResponseWriter, r *testutil.Request) {
		if r.Form.Get("refresh_token") != "old-rt" { // single-use: a second spend would fail
			testutil.WriteJSON(w, 400, map[string]any{"error": "invalid_request", "error_description": "refresh token already used"})
			return
		}
		atomic.AddInt32(&refreshes, 1)
		time.Sleep(50 * time.Millisecond)
		testutil.WriteJSON(w, 200, map[string]any{"access_token": "new-at", "refresh_token": "new-rt", "expires_in": 7200})
	})
	e.mock.JSON("POST api.x.com/2/tweets", 201, map[string]any{"data": map[string]any{"id": "5"}})
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.svc.Publish(context.Background(), oauth.X, Request{UserID: e.user, Text: "concurrent"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("publish failed: %v", err)
		}
	}
	if refreshes != 1 {
		t.Fatalf("refresh token spent %d times, want exactly 1", refreshes)
	}
}

func TestXRefreshFailureAsksToReconnect(t *testing.T) {
	e := setup(t)
	if err := e.store.UpsertTwitterToken(context.Background(), e.user, "old-at", "old-rt", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.mock.JSON("POST api.x.com/2/oauth2/token", 400, map[string]any{"error": "invalid_request", "error_description": "Value passed for the token was invalid."})
	_, err := e.svc.Publish(context.Background(), oauth.X, Request{UserID: e.user, Text: "x"})
	if pe := asError(t, err); pe.Status != 401 || !strings.Contains(pe.Message, "reconnect") || pe.Retryable {
		t.Fatalf("err = %+v", pe)
	}
	if tok, _ := e.store.TwitterToken(context.Background(), e.user); tok.Valid {
		t.Error("token should be marked invalid after a failed refresh")
	}
}

func TestProviderErrorsAreClassifiedForRetry(t *testing.T) {
	e := setup(t)
	if err := e.store.UpsertTwitterToken(context.Background(), e.user, "at", "rt", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	e.mock.JSON("POST api.x.com/2/tweets", 503, map[string]any{"title": "Service Unavailable", "detail": "Over capacity"})
	_, err := e.svc.Publish(context.Background(), oauth.X, Request{UserID: e.user, Text: "x"})
	if pe := asError(t, err); pe.Status != 500 || pe.Message != "Over capacity" || !pe.Retryable {
		t.Fatalf("503: %+v", pe)
	}
	e.mock.JSON("POST api.x.com/2/tweets", 403, map[string]any{"detail": "You are not permitted to perform this action."})
	_, err = e.svc.Publish(context.Background(), oauth.X, Request{UserID: e.user, Text: "x"})
	if pe := asError(t, err); pe.Retryable || !strings.Contains(pe.Message, "not permitted") {
		t.Fatalf("403: %+v", pe)
	}
}

// ------------------------------------------------------- Threads/Instagram

func threadsMock(e *env, statuses ...string) *int32 {
	var polls int32
	var n int32
	e.mock.Handle("POST graph.threads.com/v1.0/th-user/threads", func(w http.ResponseWriter, r *testutil.Request) {
		testutil.WriteJSON(w, 200, map[string]any{"id": "c" + string(rune('0'+atomic.AddInt32(&n, 1)))})
	})
	e.mock.Handle("GET graph.threads.com/v1.0/c*", func(w http.ResponseWriter, r *testutil.Request) {
		i := int(atomic.AddInt32(&polls, 1)) - 1
		st := "FINISHED"
		if i < len(statuses) {
			st = statuses[i]
		}
		body := map[string]any{"status": st}
		if st == "ERROR" {
			body["error_message"] = "FAILED_DOWNLOADING_VIDEO"
		}
		testutil.WriteJSON(w, 200, body)
	})
	e.mock.JSON("POST graph.threads.com/v1.0/th-user/threads_publish", 200, map[string]any{"id": "th-post-1"})
	return &polls
}

func TestThreadsTextPublishesWithoutPolling(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Threads, "th-user", in(30*24*time.Hour), nil)
	polls := threadsMock(e)
	res, err := e.svc.Publish(context.Background(), oauth.Threads, Request{UserID: e.user, Text: "just text"})
	if err != nil {
		t.Fatal(err)
	}
	c := e.mock.Find("POST graph.threads.com/v1.0/th-user/threads")[0]
	if c.Param("media_type") != "TEXT" || c.Param("text") != "just text" || c.Form.Get("access_token") != "threads-token" {
		t.Errorf("container = %v", c.Form)
	}
	if c.Query.Get("access_token") != "" {
		t.Error("access token must go in the body, not the URL")
	}
	pub := e.mock.Find("POST graph.threads.com/v1.0/th-user/threads_publish")[0]
	if pub.Param("creation_id") != "c1" || res.PostID != "th-post-1" || *polls != 0 {
		t.Errorf("publish creation_id=%q post=%q polls=%d", pub.Param("creation_id"), res.PostID, *polls)
	}
}

func TestThreadsImageWaitsForContainer(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Threads, "th-user", in(30*24*time.Hour), nil)
	polls := threadsMock(e, "IN_PROGRESS", "IN_PROGRESS")
	if _, err := e.svc.Publish(context.Background(), oauth.Threads, Request{UserID: e.user, Text: "with image", Files: []media.File{png}}); err != nil {
		t.Fatal(err)
	}
	c := e.mock.Find("POST graph.threads.com/v1.0/th-user/threads")[0]
	if c.Param("media_type") != "IMAGE" || !strings.HasPrefix(c.Param("image_url"), "https://api.oneprompt.test/uploads/") {
		t.Errorf("container = %v", c.Form)
	}
	if *polls != 3 {
		t.Errorf("polled %d times, want 3 (IN_PROGRESS, IN_PROGRESS, FINISHED)", *polls)
	}
}

func TestThreadsCarousel(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Threads, "th-user", in(30*24*time.Hour), nil)
	threadsMock(e)
	if _, err := e.svc.Publish(context.Background(), oauth.Threads, Request{UserID: e.user, Text: "carousel", Files: []media.File{png, jpeg, png}}); err != nil {
		t.Fatal(err)
	}
	cs := e.mock.Find("POST graph.threads.com/v1.0/th-user/threads")
	if len(cs) != 4 {
		t.Fatalf("containers = %d, want 3 items + 1 carousel", len(cs))
	}
	for _, item := range cs[:3] {
		if item.Param("is_carousel_item") != "true" || item.Param("text") != "" {
			t.Errorf("carousel item = %v", item.Form)
		}
	}
	parent := cs[3]
	if parent.Param("media_type") != "CAROUSEL" || parent.Param("children") != "c1,c2,c3" || parent.Param("text") != "carousel" {
		t.Errorf("carousel = %v", parent.Form)
	}
	if e.mock.Find("POST graph.threads.com/v1.0/th-user/threads_publish")[0].Param("creation_id") != "c4" {
		t.Error("must publish the carousel container")
	}
}

func TestThreadsContainerErrorStopsBeforePublish(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Threads, "th-user", in(30*24*time.Hour), nil)
	threadsMock(e, "ERROR")
	_, err := e.svc.Publish(context.Background(), oauth.Threads, Request{UserID: e.user, Text: "x", Files: []media.File{png}})
	if pe := asError(t, err); pe.Message != "FAILED_DOWNLOADING_VIDEO" {
		t.Fatalf("err = %+v", pe)
	}
	if e.mock.Count("POST graph.threads.com/v1.0/th-user/threads_publish") != 0 {
		t.Fatal("must not publish a failed container")
	}
}

func TestThreadsRefreshesTokenNearExpiry(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Threads, "th-user", in(3*24*time.Hour), nil)
	// Meta only refreshes tokens older than 24h
	e.store.Pool().Exec(context.Background(), `UPDATE "SocialAccount" SET "generatedAt" = "generatedAt" - interval '2 days'`) //nolint:errcheck
	threadsMock(e)
	e.mock.JSON("GET graph.threads.com/refresh_access_token", 200, map[string]any{"access_token": "th-fresh", "expires_in": 5183944})
	if _, err := e.svc.Publish(context.Background(), oauth.Threads, Request{UserID: e.user, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := e.mock.Find("POST graph.threads.com/v1.0/th-user/threads")[0].Form.Get("access_token"); got != "th-fresh" {
		t.Errorf("container used token %q, want the refreshed one", got)
	}
	acct, _ := e.store.SocialAccount(context.Background(), e.user, oauth.Threads)
	if acct.AccessToken != "th-fresh" || acct.ExpiresAt.Before(time.Now().Add(59*24*time.Hour)) {
		t.Errorf("stored = %+v", acct)
	}
}

func TestMetaRefreshFailureKeepsWorkingToken(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Threads, "th-user", in(3*24*time.Hour), nil)
	e.store.Pool().Exec(context.Background(), `UPDATE "SocialAccount" SET "generatedAt" = "generatedAt" - interval '2 days'`) //nolint:errcheck
	threadsMock(e)
	e.mock.JSON("GET graph.threads.com/refresh_access_token", 400, map[string]any{"error": map[string]any{"message": "nope"}})
	if _, err := e.svc.Publish(context.Background(), oauth.Threads, Request{UserID: e.user, Text: "x"}); err != nil {
		t.Fatalf("a failed refresh must not block publishing with a still-valid token: %v", err)
	}
}

func TestExpiredMetaTokenIsRejected(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Instagram, "ig-user", in(-time.Hour), nil)
	_, err := e.svc.Publish(context.Background(), oauth.Instagram, Request{UserID: e.user, Files: []media.File{jpeg}})
	if pe := asError(t, err); pe.Status != 401 || pe.Message != "Instagram access token has expired. Please reconnect your account." {
		t.Fatalf("err = %+v", pe)
	}
}

func TestInstagramSingleAndCarousel(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Instagram, "17841400000000001", in(30*24*time.Hour), nil)
	var n int32
	e.mock.Handle("POST graph.instagram.com/v27.0/17841400000000001/media", func(w http.ResponseWriter, r *testutil.Request) {
		testutil.WriteJSON(w, 200, map[string]any{"id": "ig" + string(rune('0'+atomic.AddInt32(&n, 1)))})
	})
	e.mock.Handle("GET graph.instagram.com/v27.0/ig*", func(w http.ResponseWriter, r *testutil.Request) {
		if r.Query.Get("fields") != "status_code,status" {
			testutil.WriteJSON(w, 400, nil)
			return
		}
		testutil.WriteJSON(w, 200, map[string]any{"status_code": "FINISHED"})
	})
	e.mock.JSON("POST graph.instagram.com/v27.0/17841400000000001/media_publish", 200, map[string]any{"id": "17900000000000001"})

	res, err := e.svc.Publish(context.Background(), oauth.Instagram, Request{UserID: e.user, Text: "one #pic", Files: []media.File{jpeg}})
	if err != nil {
		t.Fatal(err)
	}
	single := e.mock.Find("POST graph.instagram.com/v27.0/17841400000000001/media")[0]
	if single.Param("caption") != "one #pic" || single.Param("media_type") != "" || single.Param("image_url") == "" {
		t.Errorf("single = %v", single.Form)
	}
	if res.PostID != "17900000000000001" || res.Label != "Instagram" {
		t.Errorf("result = %+v", res)
	}

	if _, err := e.svc.Publish(context.Background(), oauth.Instagram, Request{UserID: e.user, Text: "two", Files: []media.File{jpeg, jpeg}}); err != nil {
		t.Fatal(err)
	}
	cs := e.mock.Find("POST graph.instagram.com/v27.0/17841400000000001/media")[1:]
	if len(cs) != 3 || cs[0].Param("is_carousel_item") != "true" || cs[2].Param("media_type") != "CAROUSEL" || cs[2].Param("children") != "ig2,ig3" || cs[2].Param("caption") != "two" {
		t.Fatalf("carousel calls = %+v", cs)
	}
	if got := e.mock.Find("POST graph.instagram.com/v27.0/17841400000000001/media_publish")[1].Param("creation_id"); got != "ig4" {
		t.Errorf("published %q, want the carousel ig4", got)
	}
}

// ----------------------------------------------------------------- Reddit

func TestRedditSubmit(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Reddit, "rd1", in(time.Hour), strp("rd-refresh"))
	e.mock.Handle("POST oauth.reddit.com/api/submit", func(w http.ResponseWriter, r *testutil.Request) {
		if r.Form.Get("sr") == "nope" {
			testutil.WriteJSON(w, 200, map[string]any{"json": map[string]any{"errors": []any{[]any{"SUBREDDIT_NOEXIST", "that subreddit doesn't exist", "sr"}}}})
			return
		}
		testutil.WriteJSON(w, 200, map[string]any{"json": map[string]any{"errors": []any{}, "data": map[string]any{"id": "abc", "name": "t3_abc", "url": "https://reddit.com/r/golang/abc"}}})
	})
	res, err := e.svc.Publish(context.Background(), oauth.Reddit, Request{UserID: e.user, Subreddit: "/r/golang", Title: "Hello", Text: ""})
	if err != nil {
		t.Fatal(err)
	}
	f := e.mock.Find("POST oauth.reddit.com/api/submit")[0]
	if f.Form.Get("sr") != "golang" || f.Form.Get("kind") != "self" || f.Form.Get("title") != "Hello" || f.Form.Get("api_type") != "json" {
		t.Errorf("form = %v", f.Form)
	}
	if f.Header.Get("User-Agent") != "web:oneprompt-test:v1 (by /u/test)" || f.Header.Get("Authorization") != "Bearer reddit-token" {
		t.Errorf("headers = %v", f.Header)
	}
	if res.PostID != "t3_abc" || res.ShareText != "Hello" {
		t.Errorf("result = %+v (an empty body records the title in history)", res)
	}
	_, err = e.svc.Publish(context.Background(), oauth.Reddit, Request{UserID: e.user, Subreddit: "nope", Title: "Hello"})
	if pe := asError(t, err); pe.Status != 400 || pe.Message != "that subreddit doesn't exist" {
		t.Fatalf("err = %+v", pe)
	}
}

func TestRedditRefreshesExpiredToken(t *testing.T) {
	e := setup(t)
	e.connectSocial(t, oauth.Reddit, "rd1", in(-time.Minute), strp("rd-refresh"))
	e.mock.JSON("POST www.reddit.com/api/v1/access_token", 200, map[string]any{"access_token": "rd-new", "expires_in": 3600})
	e.mock.JSON("POST oauth.reddit.com/api/submit", 200, map[string]any{"json": map[string]any{"errors": []any{}, "data": map[string]any{"name": "t3_x"}}})
	if _, err := e.svc.Publish(context.Background(), oauth.Reddit, Request{UserID: e.user, Subreddit: "golang", Title: "t", Text: "b"}); err != nil {
		t.Fatal(err)
	}
	if got := e.mock.Find("POST oauth.reddit.com/api/submit")[0].Header.Get("Authorization"); got != "Bearer rd-new" {
		t.Errorf("submit used %q", got)
	}
	acct, _ := e.store.SocialAccount(context.Background(), e.user, oauth.Reddit)
	if acct.AccessToken != "rd-new" || acct.RefreshToken == nil || *acct.RefreshToken != "rd-refresh" {
		t.Errorf("stored = %+v (refresh token must be kept)", acct)
	}
}
