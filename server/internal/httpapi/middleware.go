package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
)

// ------------------------------------------------------------- responses

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		http.Error(w, `{"success":false,"message":"encoding error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(bytes.TrimRight(buf.Bytes(), "\n")) //nolint:errcheck
}

// fail writes the Node error shape {success:false, message}.
func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"success": false, "message": msg})
}

// failErr writes the {error} shape some Node routes used.
func failErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func (s *Server) internal(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	fail(w, http.StatusInternalServerError, "Internal server error")
}

// ---------------------------------------------------------- request body

const jsonBodyLimit = 1 << 20

var errBadJSON = errors.New("bad json")

// body decodes a JSON object body. Like express.json(), a request that is
// not JSON yields an empty body rather than an error.
func body(r *http.Request) (map[string]any, error) {
	out := map[string]any{}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "application/json" && !strings.HasSuffix(ct, "+json") {
		return out, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, jsonBodyLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > jsonBodyLimit {
		return nil, errBadJSON
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return out, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, errBadJSON
	}
	if m, ok := v.(map[string]any); ok {
		return m, nil
	}
	return out, nil
}

// readJSON decodes the body or writes a 400 and returns false.
func readJSON(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	b, err := body(r)
	if err != nil {
		fail(w, http.StatusBadRequest, "Invalid JSON body")
		return nil, false
	}
	return b, true
}

// str returns a string field; numbers are formatted (JSON 123456 -> "123456").
func str(b map[string]any, key string) string {
	switch v := b[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return fmt.Sprint(v)
	}
	return ""
}

// truthy mirrors a JavaScript truthiness check on a JSON field.
func truthy(b map[string]any, key string) bool {
	switch v := b[key].(type) {
	case nil:
		return false
	case string:
		return v != ""
	case bool:
		return v
	case json.Number:
		f, _ := v.Float64()
		return f != 0
	}
	return true
}

// form is a request body that may be multipart (with files) or JSON.
type form struct {
	fields map[string]any
	files  []media.File
}

func (f *form) get(key string) string { return str(f.fields, key) }

// readForm parses multipart/form-data (field "files" holds attachments) or
// JSON. maxBytes caps the whole request.
func readForm(w http.ResponseWriter, r *http.Request, maxBytes int64) (*form, bool) {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "multipart/form-data" {
		b, ok := readJSON(w, r)
		if !ok {
			return nil, false
		}
		return &form{fields: b}, true
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Upload too large (max %d MB per request)", maxBytes>>20))
		} else {
			fail(w, http.StatusBadRequest, "Invalid multipart body")
		}
		return nil, false
	}
	defer r.MultipartForm.RemoveAll() //nolint:errcheck
	f := &form{fields: map[string]any{}}
	for k, v := range r.MultipartForm.Value {
		if len(v) > 0 {
			// Browsers send form text with CRLF line breaks; posts use LF.
			f.fields[k] = strings.ReplaceAll(v[0], "\r\n", "\n")
		}
	}
	for _, fh := range r.MultipartForm.File["files"] {
		file, err := fh.Open()
		if err != nil {
			fail(w, http.StatusBadRequest, "Invalid file upload")
			return nil, false
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			fail(w, http.StatusBadRequest, "Invalid file upload")
			return nil, false
		}
		mt := fh.Header.Get("Content-Type")
		if mt == "" || mt == "application/octet-stream" {
			mt = http.DetectContentType(data)
			if i := strings.Index(mt, ";"); i > 0 {
				mt = mt[:i]
			}
		}
		f.files = append(f.files, media.File{Filename: fh.Filename, MimeType: mt, Data: data})
	}
	return f, true
}

// ------------------------------------------------------------ middleware

type ctxKey int

const userIDKey ctxKey = 1

func userID(r *http.Request) int {
	id, _ := r.Context().Value(userIDKey).(int)
	return id
}

// protect is middleware/protectRoute.ts: the token comes from the "jwt"
// cookie, or else from "Authorization: Bearer <token>".
func (s *Server) protect(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if c, err := r.Cookie(auth.CookieName); err == nil {
			token = c.Value
		}
		if token == "" {
			if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") {
				token = hdr[len("Bearer "):]
			}
		}
		if token == "" {
			fail(w, http.StatusUnauthorized, "No token provided")
			return
		}
		id, err := s.Tokens.Verify(token)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Invalid or expired token")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userIDKey, id)))
	})
}

// cors reproduces the Node cors() setup: credentials allowed and the
// request origin reflected. With CORS_ORIGINS set, only listed origins are
// reflected (recommended in production).
func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.Cfg.CORSOrigins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		h := w.Header()
		h.Add("Vary", "Origin")
		ok := origin != "" && (len(allowed) == 0 || allowed[strings.TrimRight(origin, "/")])
		if ok {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Expose-Headers", "Set-Cookie")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			if ok {
				h.Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,PATCH,OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Requested-With")
				h.Add("Vary", "Access-Control-Request-Headers")
			}
			h.Set("Content-Length", "0")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.Log.Error("panic", "path", r.URL.Path, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				fail(w, http.StatusInternalServerError, "Internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (sw *statusWriter) WriteHeader(code int) {
	if sw.status == 0 {
		sw.status = code
	}
	sw.ResponseWriter.WriteHeader(code)
}

func (sw *statusWriter) Write(b []byte) (int, error) {
	if sw.status == 0 {
		sw.status = http.StatusOK
	}
	n, err := sw.ResponseWriter.Write(b)
	sw.bytes += n
	return n, err
}

func (sw *statusWriter) Unwrap() http.ResponseWriter { return sw.ResponseWriter }

// logRequests writes one structured line per request. The query string is
// left out on purpose: OAuth callbacks carry authorization codes in it.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 64 {
			b := make([]byte, 8)
			rand.Read(b) //nolint:errcheck
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-Id", id)
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/health" {
			return
		}
		s.Log.Info("request",
			"request_id", id,
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"bytes", sw.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote", clientIP(r, s.Cfg.TrustProxy),
		)
	})
}

// --------------------------------------------------------- rate limiting

// rateLimiter is a fixed-window counter per key, kept in memory (per
// instance). limit <= 0 disables it.
type rateLimiter struct {
	limit  int
	window time.Duration
	mu     sync.Mutex
	hits   map[string]*windowCount
	sweep  time.Time
}

type windowCount struct {
	start time.Time
	n     int
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, hits: map[string]*windowCount{}}
}

func (l *rateLimiter) allow(key string, now time.Time) bool { return l.allowN(key, 1, now) }

// allowN spends n units of the key's window (an AI request costs one unit
// per platform it drafts).
func (l *rateLimiter) allowN(key string, n int, now time.Time) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.sweep) > l.window {
		for k, c := range l.hits {
			if now.Sub(c.start) > l.window {
				delete(l.hits, k)
			}
		}
		l.sweep = now
	}
	c := l.hits[key]
	if c == nil || now.Sub(c.start) > l.window {
		c = &windowCount{start: now}
		l.hits[key] = c
	}
	if c.n+n > l.limit {
		return false
	}
	c.n += n
	return true
}

func (s *Server) rateLimit(l *rateLimiter, key func(*http.Request) string, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(key(r), s.now()) {
			w.Header().Set("Retry-After", "60")
			fail(w, http.StatusTooManyRequests, "Too many requests, please try again later.")
			return
		}
		h(w, r)
	})
}

func ipKey(trustProxy bool) func(*http.Request) string {
	return func(r *http.Request) string { return r.URL.Path + "|" + clientIP(r, trustProxy) }
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			ip, _, _ := strings.Cut(xff, ",")
			return strings.TrimSpace(ip)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
