// Package media stores uploaded files that Threads and Instagram must fetch
// from a public URL (they do not accept uploaded bytes). Files are served
// at <PUBLIC_BASE_URL>/uploads/<name>.
package media

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File is an uploaded file held in memory.
type File struct {
	Filename string
	MimeType string
	Data     []byte
}

// Store writes files under Dir and returns their public URL.
type Store struct {
	Dir     string
	BaseURL string
}

// Save writes f and returns the URL Meta will fetch it from.
func (s *Store) Save(f File) (string, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(f.Filename))
	if ext == "" || len(ext) > 6 {
		ext = extFor(f.MimeType)
	}
	rnd := make([]byte, 8)
	rand.Read(rnd) //nolint:errcheck
	name := fmt.Sprintf("%d-%s%s", time.Now().UnixMilli(), hex.EncodeToString(rnd), ext)
	if err := os.WriteFile(filepath.Join(s.Dir, name), f.Data, 0o644); err != nil {
		return "", err
	}
	return strings.TrimRight(s.BaseURL, "/") + "/uploads/" + name, nil
}

// Handler serves stored files without directory listings.
func (s *Store) Handler() http.Handler {
	fs := http.FileServer(http.Dir(s.Dir))
	return http.StripPrefix("/uploads/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") || strings.Contains(r.URL.Path, "..") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fs.ServeHTTP(w, r)
	}))
}

// Cleanup removes files older than maxAge. Meta fetches media while the
// container is created, so old files are no longer needed.
func (s *Store) Cleanup(maxAge time.Duration) (int, error) {
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-maxAge)
	n := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() || info.ModTime().After(cutoff) {
			continue
		}
		if os.Remove(filepath.Join(s.Dir, e.Name())) == nil {
			n++
		}
	}
	return n, nil
}

func extFor(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "video/mp4":
		return ".mp4"
	}
	return ""
}
