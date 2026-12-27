package server

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// The file saved by the browser has the name of the song, accents included.
func TestDownloadKeepsTheName(t *testing.T) {
	s := newTestServer(t)
	out := s.cfg.Output.Directory
	backing := s.cfg.BackingtracksDir()
	if err := os.MkdirAll(backing, 0o755); err != nil {
		t.Fatal(err)
	}
	const name = "L'été indien.flac"
	for path, dir := range map[string]string{"/api/files/download/": out, "/api/backingtracks/download/": backing} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("song"), 0o644); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, path+url.PathEscape(name), nil)
		req.Host = "localhost"
		rr := httptest.NewRecorder()
		s.handler().ServeHTTP(rr, req)
		header := rr.Header().Get("Content-Disposition")
		for _, c := range header {
			if c > 126 {
				t.Errorf("%s: %q is not a valid header", path, header)
				break
			}
		}
		if _, params, err := mime.ParseMediaType(header); rr.Code != http.StatusOK || err != nil || params["filename"] != name {
			t.Errorf("%s: status %d, %q, %v", path, rr.Code, header, err)
		}
	}
}
