package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
)

// Platform API endpoints.
const (
	LinkedInAPI   = "https://api.linkedin.com/v2"
	XAPI          = "https://api.x.com/2"
	RedditSubmit  = oauth.RedditAPIURL + "/api/submit"
	RedditMeURL   = oauth.RedditAPIURL + "/api/v1/me"
	LinkedInMeURL = "https://api.linkedin.com/v2/userinfo"
)

func (s *Service) send(ctx context.Context, hc *http.Client, method, endpoint string, hdr http.Header, body io.Reader, fallback string) (map[string]any, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	return oauth.Do(hc, req, fallback)
}

func jsonBody(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

func bearer(token string, extra ...string) http.Header {
	h := http.Header{"Authorization": {"Bearer " + token}}
	for i := 0; i+1 < len(extra); i += 2 {
		h.Set(extra[i], extra[i+1])
	}
	return h
}

// ------------------------------------------------------------- LinkedIn

// publishLinkedIn posts through the UGC Posts API (POST /v2/ugcPosts), the
// API documented for "Share on LinkedIn" (w_member_social) that the Node
// server used. Media goes through /v2/assets?action=registerUpload.
func (s *Service) publishLinkedIn(ctx context.Context, r Request) (*Result, error) {
	tok, data, err := s.linkedinAccount(ctx, r.UserID)
	if err != nil {
		return nil, err
	}
	content := map[string]any{
		"shareCommentary":    map[string]any{"text": r.Text},
		"shareMediaCategory": "NONE",
	}
	if len(r.Files) > 0 {
		var assets []map[string]any
		category := "IMAGE"
		for _, f := range r.Files {
			isVideo := strings.HasPrefix(f.MimeType, "video/")
			asset, err := s.linkedinUpload(ctx, tok.AccessToken, data.URN, f, isVideo)
			if err != nil {
				s.Log.Warn("linkedin upload failed", "file", f.Filename, "err", err)
				continue // like the Node server: skip a failed file, post the rest
			}
			if isVideo {
				category = "VIDEO"
			}
			title := f.Filename
			if title == "" {
				title = "Uploaded via API"
			}
			assets = append(assets, map[string]any{"status": "READY", "media": asset, "title": map[string]any{"text": title}})
		}
		if len(assets) == 0 {
			return nil, fail(500, "Failed to upload any files")
		}
		content["shareMediaCategory"] = category
		content["media"] = assets
	}
	payload := map[string]any{
		"author":          data.URN,
		"lifecycleState":  "PUBLISHED",
		"specificContent": map[string]any{"com.linkedin.ugc.ShareContent": content},
		"visibility":      map[string]any{"com.linkedin.ugc.MemberNetworkVisibility": "PUBLIC"},
	}
	body, hdr, err := s.send(ctx, s.HTTP, http.MethodPost, LinkedInAPI+"/ugcPosts",
		bearer(tok.AccessToken, "X-Restli-Protocol-Version", "2.0.0", "Content-Type", "application/json"),
		jsonBody(payload), "LinkedIn share failed")
	if err != nil {
		return nil, err
	}
	id := oauth.Str(body, "id")
	if id == "" && hdr != nil {
		id = hdr.Get("X-Restli-Id") // 201 Created carries the post URN in this header
		if id != "" {
			body["id"] = id
		}
	}
	return &Result{PostID: id, Data: body, ShareText: r.Text}, nil
}

func (s *Service) linkedinUpload(ctx context.Context, token, owner string, f media.File, isVideo bool) (string, error) {
	recipe := "urn:li:digitalmediaRecipe:feedshare-image"
	if isVideo {
		recipe = "urn:li:digitalmediaRecipe:feedshare-video"
	}
	reg, _, err := s.send(ctx, s.HTTP, http.MethodPost, LinkedInAPI+"/assets?action=registerUpload",
		bearer(token, "Content-Type", "application/json", "X-Restli-Protocol-Version", "2.0.0"),
		jsonBody(map[string]any{"registerUploadRequest": map[string]any{
			"recipes": []string{recipe},
			"owner":   owner,
			"serviceRelationships": []map[string]any{{
				"relationshipType": "OWNER", "identifier": "urn:li:userGeneratedContent",
			}},
		}}), "LinkedIn upload registration failed")
	if err != nil {
		return "", err
	}
	value, _ := reg["value"].(map[string]any)
	mech, _ := value["uploadMechanism"].(map[string]any)
	httpReq, _ := mech["com.linkedin.digitalmedia.uploading.MediaUploadHttpRequest"].(map[string]any)
	uploadURL := oauth.Str(httpReq, "uploadUrl")
	asset := oauth.Str(value, "asset")
	if uploadURL == "" || asset == "" {
		return "", fmt.Errorf("registerUpload response missing uploadUrl/asset")
	}
	// The documented upload is a PUT of the raw bytes (curl --upload-file).
	if _, _, err := s.send(ctx, s.HTTP, http.MethodPut, uploadURL,
		bearer(token, "Content-Type", "application/octet-stream"), bytes.NewReader(f.Data), "LinkedIn upload failed"); err != nil {
		return "", err
	}
	return asset, nil
}

// ------------------------------------------------------------------- X

// publishX posts with POST /2/tweets. Images go through the v2 media
// endpoint (POST /2/media/upload, multipart, media_category=tweet_image),
// which accepts OAuth 2.0 user tokens with the media.write scope.
func (s *Service) publishX(ctx context.Context, r Request) (*Result, error) {
	access, err := s.xAccessToken(ctx, r.UserID)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"text": r.Text}
	if len(r.Files) > 0 {
		var ids []string
		for _, f := range r.Files {
			id, err := s.xUpload(ctx, access, f)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		payload["media"] = map[string]any{"media_ids": ids}
	}
	body, _, err := s.send(ctx, s.HTTP, http.MethodPost, XAPI+"/tweets",
		bearer(access, "Content-Type", "application/json"), jsonBody(payload), "X share failed")
	if err != nil {
		return nil, err
	}
	data, _ := body["data"].(map[string]any)
	return &Result{PostID: oauth.Str(data, "id"), Data: body, ShareText: r.Text}, nil
}

func (s *Service) xUpload(ctx context.Context, token string, f media.File) (string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("media_category", "tweet_image") //nolint:errcheck
	name := f.Filename
	if name == "" {
		name = "image"
	}
	part, err := mw.CreatePart(map[string][]string{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="media"; filename=%q`, name)},
		"Content-Type":        {f.MimeType},
	})
	if err != nil {
		return "", err
	}
	part.Write(f.Data) //nolint:errcheck
	mw.Close()
	body, _, err := s.send(ctx, s.HTTP, http.MethodPost, XAPI+"/media/upload",
		bearer(token, "Content-Type", mw.FormDataContentType()), &buf, "X media upload failed")
	if err != nil {
		return "", err
	}
	data, _ := body["data"].(map[string]any)
	id := oauth.Str(data, "id")
	if id == "" {
		id = oauth.Str(body, "media_id_string")
	}
	if id == "" {
		return "", &oauth.ProviderError{Status: 502, Message: "X media upload returned no media id"}
	}
	return id, nil
}

// --------------------------------------------------- Threads / Instagram

type metaAPI struct {
	platform  string
	base      string // graph host + version
	create    string // container edge: "threads" or "media"
	publish   string // "threads_publish" or "media_publish"
	textField string // "text" or "caption"
}

func (s *Service) threadsAPI() metaAPI {
	return metaAPI{oauth.Threads, oauth.ThreadsGraphURL + "/" + s.Cfg.ThreadsGraphVersion, "threads", "threads_publish", "text"}
}

func (s *Service) instagramAPI() metaAPI {
	return metaAPI{oauth.Instagram, oauth.InstagramGraphURL + "/" + s.Cfg.InstagramGraphVersion, "media", "media_publish", "caption"}
}

func (s *Service) metaPost(ctx context.Context, api metaAPI, token, path string, params url.Values, fallback string) (map[string]any, error) {
	params.Set("access_token", token) // in the form body, not the URL
	body, _, err := s.send(ctx, s.HTTP, http.MethodPost, api.base+"/"+path,
		http.Header{"Content-Type": {"application/x-www-form-urlencoded"}},
		strings.NewReader(params.Encode()), fallback)
	return body, err
}

// waitForContainer polls a media container until it is FINISHED.
func (s *Service) waitForContainer(ctx context.Context, api metaAPI, token, id string) error {
	name := Names[api.platform]
	statusField, errField := "status", "error_message"
	if api.platform == oauth.Instagram {
		statusField, errField = "status_code", "status"
	}
	interval, timeout := s.PollInterval, s.PollTimeout
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	deadline := s.now().Add(timeout)
	q := url.Values{"fields": {statusField + "," + errField}, "access_token": {token}}
	for {
		body, _, err := s.send(ctx, s.HTTP, http.MethodGet, api.base+"/"+id+"?"+q.Encode(), nil, nil, name+" status check failed")
		if err != nil {
			return err
		}
		switch oauth.Str(body, statusField) {
		case "FINISHED", "PUBLISHED":
			return nil
		case "ERROR", "EXPIRED":
			msg := oauth.Str(body, errField)
			if msg == "" {
				msg = name + " media processing failed"
			}
			return &oauth.ProviderError{Status: 422, Message: msg}
		}
		if s.now().Add(interval).After(deadline) {
			return &oauth.ProviderError{Status: 504, Message: "Timed out waiting for " + name + " to process media"}
		}
		if err := s.sleep(ctx, interval); err != nil {
			return err
		}
	}
}

// metaPublish runs the container-then-publish flow shared by Threads and
// Instagram: one container per image (carousel items first, then the
// carousel), wait for FINISHED, then publish the top container.
func (s *Service) metaPublish(ctx context.Context, api metaAPI, acctID, token string, r Request) (map[string]any, error) {
	name := Names[api.platform]
	create := func(p url.Values) (string, error) {
		body, err := s.metaPost(ctx, api, token, acctID+"/"+api.create, p, name+" share failed")
		if err != nil {
			return "", err
		}
		id := oauth.Str(body, "id")
		if id == "" {
			return "", &oauth.ProviderError{Status: 502, Message: name + " returned no container id"}
		}
		return id, nil
	}
	imageURL := func(f media.File) (string, error) {
		u, err := s.Media.Save(f)
		if err != nil {
			return "", fmt.Errorf("save upload: %w", err)
		}
		return u, nil
	}

	var creationID string
	switch len(r.Files) {
	case 0: // Threads only; Instagram requires media (checked in Validate)
		id, err := create(url.Values{"media_type": {"TEXT"}, api.textField: {r.Text}})
		if err != nil {
			return nil, err
		}
		creationID = id
	case 1:
		u, err := imageURL(r.Files[0])
		if err != nil {
			return nil, err
		}
		p := url.Values{"image_url": {u}, api.textField: {r.Text}}
		if api.platform == oauth.Threads {
			p.Set("media_type", "IMAGE")
		}
		id, err := create(p)
		if err != nil {
			return nil, err
		}
		if err := s.waitForContainer(ctx, api, token, id); err != nil {
			return nil, err
		}
		creationID = id
	default:
		var children []string
		for _, f := range r.Files {
			u, err := imageURL(f)
			if err != nil {
				return nil, err
			}
			p := url.Values{"image_url": {u}, "is_carousel_item": {"true"}}
			if api.platform == oauth.Threads {
				p.Set("media_type", "IMAGE")
			}
			id, err := create(p)
			if err != nil {
				return nil, err
			}
			if err := s.waitForContainer(ctx, api, token, id); err != nil {
				return nil, err
			}
			children = append(children, id)
		}
		id, err := create(url.Values{"media_type": {"CAROUSEL"}, "children": {strings.Join(children, ",")}, api.textField: {r.Text}})
		if err != nil {
			return nil, err
		}
		if err := s.waitForContainer(ctx, api, token, id); err != nil {
			return nil, err
		}
		creationID = id
	}
	return s.metaPost(ctx, api, token, acctID+"/"+api.publish, url.Values{"creation_id": {creationID}}, name+" share failed")
}

func (s *Service) publishThreads(ctx context.Context, r Request) (*Result, error) {
	acct, err := s.metaAccount(ctx, r.UserID, oauth.Threads)
	if err != nil {
		return nil, err
	}
	body, err := s.metaPublish(ctx, s.threadsAPI(), acct.ExternalID, acct.AccessToken, r)
	if err != nil {
		return nil, err
	}
	return &Result{PostID: oauth.Str(body, "id"), Data: body, ShareText: r.Text}, nil
}

func (s *Service) publishInstagram(ctx context.Context, r Request) (*Result, error) {
	acct, err := s.metaAccount(ctx, r.UserID, oauth.Instagram)
	if err != nil {
		return nil, err
	}
	body, err := s.metaPublish(ctx, s.instagramAPI(), acct.ExternalID, acct.AccessToken, r)
	if err != nil {
		return nil, err
	}
	return &Result{PostID: oauth.Str(body, "id"), Data: body, ShareText: r.Text}, nil
}

// ---------------------------------------------------------------- Reddit

// publishReddit submits a self post (or a link post when URL is set) with
// POST /api/submit. Reddit reports failures inside a 200 response, in
// json.errors.
func (s *Service) publishReddit(ctx context.Context, r Request) (*Result, error) {
	_, access, err := s.redditAccessToken(ctx, r.UserID)
	if err != nil {
		return nil, err
	}
	form := url.Values{"sr": {CleanSubreddit(r.Subreddit)}, "title": {r.Title}, "api_type": {"json"}}
	if r.URL != "" {
		form.Set("kind", "link")
		form.Set("url", r.URL)
	} else {
		form.Set("kind", "self")
		form.Set("text", r.Text)
	}
	body, _, err := s.send(ctx, s.OAuth.RedditHTTP(), http.MethodPost, RedditSubmit,
		bearer(access, "Content-Type", "application/x-www-form-urlencoded"), strings.NewReader(form.Encode()), "Reddit share failed")
	if err != nil {
		return nil, err
	}
	j, _ := body["json"].(map[string]any)
	if msg := oauth.RedditErrors(j["errors"]); msg != "" {
		return nil, fail(400, msg)
	}
	data, _ := j["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	postID := oauth.Str(data, "name")
	if postID == "" {
		postID = oauth.Str(data, "id")
	}
	text := r.Text
	if strings.TrimSpace(text) == "" {
		text = r.Title
	}
	return &Result{PostID: postID, Data: data, ShareText: text}, nil
}
