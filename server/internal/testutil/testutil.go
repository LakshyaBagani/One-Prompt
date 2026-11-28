// Package testutil provides a throwaway migrated Postgres database per test
// and a recording mock of the platform APIs.
//
// Database tests need TEST_DATABASE_URL pointing at a Postgres server (any
// database on it, e.g. postgres://user@localhost:5432/postgres); each test
// creates and drops its own database. Without it those tests are skipped.
package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/migrations"
)

// Logger discards output unless TEST_LOG=1.
func Logger() *slog.Logger {
	if os.Getenv("TEST_LOG") == "1" {
		return slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// DatabaseURL returns the URL of a fresh, migrated database, dropped when
// the test ends. The test is skipped when TEST_DATABASE_URL is unset.
func DatabaseURL(t testing.TB) string {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database test")
	}
	ctx := context.Background()
	adminPool, err := db.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect admin db: %v", err)
	}
	b := make([]byte, 6)
	rand.Read(b) //nolint:errcheck
	name := "oneprompt_test_" + hex.EncodeToString(b)
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		adminPool.Close()
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") //nolint:errcheck
		adminPool.Close()
	})
	u, _ := url.Parse(admin)
	u.Path = "/" + name
	return u.String()
}

// NewDB returns a pool on a fresh, migrated database.
func NewDB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool, err := db.Connect(context.Background(), DatabaseURL(t))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(context.Background(), pool, migrations.FS, Logger()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

// ---------------------------------------------------------- mock providers

// Request is one call received by the mock.
type Request struct {
	Method  string
	Host    string // original provider host, e.g. api.x.com
	Path    string
	Query   url.Values
	Form    url.Values // urlencoded or multipart fields
	Files   []string   // multipart file field names
	JSON    map[string]any
	Header  http.Header
	RawBody []byte
}

// Handler answers a mocked call.
type Handler func(w http.ResponseWriter, r *Request)

// Mock is an httptest server that stands in for every provider. Point
// outbound.NewClient(mock.URL, ...) at it: calls arrive as /<host><path>.
type Mock struct {
	URL string
	srv *httptest.Server

	mu       sync.Mutex
	handlers map[string]Handler // "METHOD host/path" (path may end in * for prefix)
	requests []Request
}

// NewMock starts the mock server.
func NewMock(t testing.TB) *Mock {
	m := &Mock{handlers: map[string]Handler{}}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	m.URL = m.srv.URL
	t.Cleanup(m.srv.Close)
	return m
}

// Handle registers a handler for "METHOD host/path"; a trailing * matches a prefix.
func (m *Mock) Handle(pattern string, h Handler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[pattern] = h
}

// JSON registers a handler that always answers status + body.
func (m *Mock) JSON(pattern string, status int, body any) {
	m.Handle(pattern, func(w http.ResponseWriter, _ *Request) { WriteJSON(w, status, body) })
}

// Requests returns the calls received so far.
func (m *Mock) Requests() []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Request(nil), m.requests...)
}

// Find returns the calls to "METHOD host/path" (exact).
func (m *Mock) Find(pattern string) []Request {
	var out []Request
	for _, r := range m.Requests() {
		if r.Method+" "+r.Host+r.Path == pattern {
			out = append(out, r)
		}
	}
	return out
}

// Count returns how many calls matched "METHOD host/path".
func (m *Mock) Count(pattern string) int { return len(m.Find(pattern)) }

// WriteJSON writes a JSON response.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body != nil {
		json.NewEncoder(w).Encode(body) //nolint:errcheck
	}
}

func (m *Mock) serve(w http.ResponseWriter, hr *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(hr.URL.Path, "/"), "/", 2)
	host, path := parts[0], "/"
	if len(parts) == 2 {
		path = "/" + parts[1]
	}
	raw, _ := io.ReadAll(hr.Body)
	req := Request{Method: hr.Method, Host: host, Path: path, Query: hr.URL.Query(), Form: url.Values{}, Header: hr.Header.Clone(), RawBody: raw}
	ct, params, _ := mime.ParseMediaType(hr.Header.Get("Content-Type"))
	switch {
	case ct == "application/x-www-form-urlencoded":
		req.Form, _ = url.ParseQuery(string(raw))
	case ct == "application/json":
		json.Unmarshal(raw, &req.JSON) //nolint:errcheck
	case strings.HasPrefix(ct, "multipart/"):
		mr := multipart.NewReader(strings.NewReader(string(raw)), params["boundary"])
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			if p.FileName() != "" {
				req.Files = append(req.Files, p.FormName())
			} else {
				req.Form.Add(p.FormName(), string(b))
			}
		}
	}
	m.mu.Lock()
	m.requests = append(m.requests, req)
	h := m.handlers[hr.Method+" "+host+path]
	if h == nil {
		best := ""
		for pat, cand := range m.handlers {
			if strings.HasSuffix(pat, "*") && strings.HasPrefix(hr.Method+" "+host+path, strings.TrimSuffix(pat, "*")) && len(pat) > len(best) {
				best, h = pat, cand
			}
		}
	}
	m.mu.Unlock()
	if h == nil {
		WriteJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": fmt.Sprintf("mock: no handler for %s %s%s", hr.Method, host, path)}})
		return
	}
	h(w, &req)
}

// Param returns a field from the query string or the form body.
func (r *Request) Param(key string) string {
	if v := r.Form.Get(key); v != "" {
		return v
	}
	return r.Query.Get(key)
}
