package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// Whatever file name a request carries, the file endpoints never read or
// delete a file outside the recordings folder. Run longer with
// go test ./internal/server -run '^$' -fuzz FuzzFileNamesStayInRecordings -fuzztime 1m
func FuzzFileNamesStayInRecordings(f *testing.F) {
	for _, seed := range []string{
		"song.flac", "../secret.flac", "..%2Fsecret.flac", "%2e%2e%2fsecret.flac",
		"....//secret.flac", "..\\secret.flac", "/etc/passwd", "sub/../../secret.flac", "",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		base := t.TempDir()
		out := filepath.Join(base, "Recordings")
		if err := os.Mkdir(out, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(base, "secret.flac")
		if err := os.WriteFile(secret, []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "song.flac"), []byte("song"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{Output: config.OutputConfig{Directory: out, Format: "flac"}}
		srv := &Server{service: service.New(cfg, "", nil), cfg: cfg}

		req := httptest.NewRequest(http.MethodGet, "/api/files/stream/x", nil)
		req.URL.Path = "/api/files/stream/" + name
		rr := httptest.NewRecorder()
		srv.handleFileStream(rr, req)
		if strings.Contains(rr.Body.String(), "SECRET") {
			t.Fatalf("stream of %q served a file outside the recordings folder", name)
		}

		req = httptest.NewRequest(http.MethodDelete, "/api/files/delete/x", nil)
		req.URL.Path = "/api/files/delete/" + name
		srv.handleFileDelete(httptest.NewRecorder(), req)
		if _, err := os.Stat(secret); err != nil {
			t.Fatalf("delete of %q removed a file outside the recordings folder", name)
		}
	})
}
