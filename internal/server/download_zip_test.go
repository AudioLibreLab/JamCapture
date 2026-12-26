package server

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// getZip asks for these files and returns the answer, and what the archive
// holds: name -> content.
func getZip(t *testing.T, srv *Server, query url.Values) (*httptest.ResponseRecorder, map[string]string) {
	t.Helper()
	rr := httptest.NewRecorder()
	srv.routes().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/recordings/download?"+query.Encode(), nil))
	if rr.Code != http.StatusOK {
		return rr, nil
	}
	archive, err := zip.NewReader(bytes.NewReader(rr.Body.Bytes()), int64(rr.Body.Len()))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	held := map[string]string{}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, twice := held[f.Name]; twice {
			t.Errorf("%s is there twice", f.Name)
		}
		held[f.Name] = string(data)
	}
	return rr, held
}

func TestDownloadSeveralRecordings(t *testing.T) {
	srv := newTestServer(t)
	dir, backing := srv.cfg.Output.Directory, srv.getBackingtracksDirectory()
	for path, content := range map[string]string{
		filepath.Join(dir, "Été 100% #1.flac"):          "summer",
		filepath.Join(dir, "Raw.mkv"):                   "raw",
		filepath.Join(dir, "conf.yaml"):                 "private",
		filepath.Join(filepath.Dir(dir), "secret.flac"): "SECRET",
		filepath.Join(backing, "Added.mp3"):             "added",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rr, held := getZip(t, srv, url.Values{"file": {"Été 100% #1.flac", "Raw.mkv", "Raw.mkv"}, "backing": {"Added.mp3"}})
	want := map[string]string{"Été 100% #1.flac": "summer", "Raw.mkv": "raw", "backing tracks/Added.mp3": "added"}
	if len(held) != len(want) {
		t.Errorf("holds %v, want %v", held, want)
	}
	for name, content := range want {
		if held[name] != content {
			t.Errorf("%s: %q, want %q", name, held[name], content)
		}
	}
	if got := rr.Header().Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="JamCapture-`) || !strings.HasSuffix(got, `.zip"`) {
		t.Errorf("Content-Disposition: %s", got)
	}

	// One that is gone does not stop the others, and is named.
	_, held = getZip(t, srv, url.Values{"file": {"Gone.flac", "Raw.mkv"}})
	if held["Raw.mkv"] != "raw" || !strings.Contains(held["not included.txt"], "Gone.flac") {
		t.Errorf("with a missing file: %v", held)
	}

	// Never a file of another folder, or that is not audio.
	for _, name := range []string{"../secret.flac", "..", "", "conf.yaml", "/etc/passwd", `..\secret.flac`} {
		for _, kind := range []string{"file", "backing"} {
			if rr, held := getZip(t, srv, url.Values{kind: {name}}); rr.Code != http.StatusNotFound {
				t.Errorf("%s %q: status %d, %v", kind, name, rr.Code, held)
			}
		}
	}
	if rr, _ := getZip(t, srv, nil); rr.Code != http.StatusNotFound {
		t.Errorf("nothing asked: %d", rr.Code)
	}
}
