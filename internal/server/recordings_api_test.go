package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListRecordingsEndpoint(t *testing.T) {
	srv := newTestServer(t)
	dir := srv.cfg.Output.Directory
	for i, name := range []string{"Old.flac", "New.mkv", "New.flac"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
		mod := time.Date(2026, 12, 9, 20, i, 0, 0, time.UTC)
		os.Chtimes(path, mod, mod)
	}

	rr := httptest.NewRecorder()
	srv.handleRecordings(rr, httptest.NewRequest(http.MethodGet, "/api/recordings", nil))

	var body struct {
		Success    bool `json:"success"`
		Recordings []struct {
			Name  string `json:"name"`
			Mixed string `json:"mixed"`
			MKV   string `json:"mkv"`
		} `json:"recordings"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("%v: %s", err, rr.Body.String())
	}
	if !body.Success || len(body.Recordings) != 2 || body.Recordings[0].Name != "New" ||
		body.Recordings[0].MKV != "New.mkv" || body.Recordings[1].Mixed != "Old.flac" {
		t.Errorf("recordings = %s", rr.Body.String())
	}
}

func postJSON(t *testing.T, handler http.HandlerFunc, url, body string) (int, map[string]interface{}) {
	t.Helper()
	rr := httptest.NewRecorder()
	handler(rr, httptest.NewRequest(http.MethodPost, url, strings.NewReader(body)))
	var out map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %v: %s", url, err, rr.Body.String())
	}
	return rr.Code, out
}

func TestDeleteRecordingEndpointTrashes(t *testing.T) {
	srv := newTestServer(t)
	dir := srv.cfg.Output.Directory
	os.WriteFile(filepath.Join(dir, "Blues.flac"), []byte("x"), 0644)

	code, out := postJSON(t, srv.handleDeleteRecording, "/api/recordings/delete", `{"name":"Blues"}`)
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("delete = %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".trash", "Blues.flac")); err != nil {
		t.Errorf("Blues.flac not in the trash: %v", err)
	}

	code, out = postJSON(t, srv.handleDeleteRecording, "/api/recordings/delete", `{"name":"../etc"}`)
	if code != http.StatusBadRequest || out["success"] != false {
		t.Errorf("traversal delete = %d %v, want 400", code, out)
	}
}

func TestTrashBackingtrackEndpoint(t *testing.T) {
	srv := newTestServer(t)
	dir := srv.cfg.BackingtracksDir()
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "Loop.mp3"), []byte("x"), 0644)

	code, out := postJSON(t, srv.handleTrashBackingtrack, "/api/backingtracks/trash", `{"name":"Loop.mp3"}`)
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("trash = %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".trash", "Loop.mp3")); err != nil {
		t.Errorf("Loop.mp3 not in the trash: %v", err)
	}
}

func TestRenameRecordingEndpoint(t *testing.T) {
	srv := newTestServer(t)
	dir := srv.cfg.Output.Directory
	for _, f := range []string{"Jam.flac", "Used.flac"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	code, out := postJSON(t, srv.handleRenameRecording, "/api/recordings/rename", `{"name":"Jam","new_name":"Used"}`)
	if code != http.StatusBadRequest || out["success"] != false {
		t.Errorf("rename to a used name = %d %v, want 400", code, out)
	}
	code, out = postJSON(t, srv.handleRenameRecording, "/api/recordings/rename", `{"name":"Jam","new_name":"Blues"}`)
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("rename = %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "Blues.flac")); err != nil {
		t.Error(err)
	}
}

// A renamed or remixed file must not play from the browser's cache: the same
// URL may now be another recording.
func TestRecordingStreamRevalidated(t *testing.T) {
	srv := newTestServer(t)
	file := filepath.Join(srv.cfg.Output.Directory, "Jam.flac")
	get := func(etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/recording/Jam.flac", nil)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		srv.handleRecordingStream(w, req)
		return w
	}
	write := func(content string, mod time.Time) {
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(file, mod, mod)
	}
	write("one", time.Now())
	w := get("")
	etag := w.Header().Get("ETag")
	if w.Header().Get("Cache-Control") != "no-cache" || etag == "" {
		t.Fatalf("Cache-Control %q, ETag %q: want no-cache and an ETag", w.Header().Get("Cache-Control"), etag)
	}
	if w := get(etag); w.Code != http.StatusNotModified {
		t.Errorf("same file = %d, want 304", w.Code)
	}
	write("two", time.Now().Add(-time.Hour)) // an older recording took the name
	if w := get(etag); w.Code != http.StatusOK || w.Body.String() != "two" {
		t.Errorf("other file = %d %q, want 200 two", w.Code, w.Body.String())
	}
}

// A remixed backing track keeps its name: its address must change, or an open
// page goes on with the audio it has loaded, and the browser must ask again.
func TestBackingtrackStreamFollowsTheFile(t *testing.T) {
	srv := newTestServer(t)
	dir := srv.cfg.BackingtracksDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	address := func(content string, mod time.Time) string {
		t.Helper()
		file := filepath.Join(dir, "Jam.flac")
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(file, mod, mod)
		list, err := srv.service.ListBackingtracks()
		if err != nil || len(list) != 1 {
			t.Fatalf("ListBackingtracks = %v, %v", list, err)
		}
		return list[0].StreamURL
	}
	old := address("one", time.Now().Add(-time.Hour))
	if now := address("two", time.Now()); now == old {
		t.Errorf("same address %s for another content", now)
	}
	w := httptest.NewRecorder()
	srv.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, old, nil))
	if w.Body.String() != "two" || w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("ETag") == "" {
		t.Errorf("GET %s = %q, Cache-Control %q, ETag %q", old, w.Body.String(), w.Header().Get("Cache-Control"), w.Header().Get("ETag"))
	}
}

func TestBackingtrackSettingsEndpoint(t *testing.T) {
	srv := newTestServer(t)
	dir := srv.cfg.BackingtracksDir()
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "Loop.mp3"), []byte("x"), 0644)
	set := func(body string) int {
		code, _ := postJSON(t, srv.handleBackingtrackSettings, "/api/backingtracks/settings", body)
		return code
	}
	listed := func() string {
		rr := httptest.NewRecorder()
		srv.handleBackingtracks(rr, httptest.NewRequest(http.MethodGet, "/api/backingtracks", nil))
		return rr.Body.String()
	}
	if code := set(`{"name":"Loop.mp3","loop":{"enabled":true,"start":1.5,"end":3.25},"speed":70,"transpose":-2,"tune":8}`); code != http.StatusOK {
		t.Fatalf("settings = %d", code)
	}
	if _, got := postJSON(t, srv.handleBackingtrackSettings, "/api/backingtracks/settings", `{"name":"Loop.mp3","speed":70}`); got["loops_kept"] != true {
		t.Errorf("the page cannot know that saved loops are kept: %v", got)
	}
	set(`{"name":"Loop.mp3","loop":{"enabled":true,"start":1.5,"end":3.25},"speed":70,"transpose":-2,"tune":8}`)
	want := `"settings":{"loop":{"enabled":true,"start":1.5,"end":3.25},"speed":70,"transpose":-2,"tune":8}`
	if got := listed(); !strings.Contains(got, want) {
		t.Errorf("list lacks %s:\n%s", want, got)
	}
	for _, body := range []string{`{`, `{"name":"Loop.mp3","speed":10}`, `{"name":"No.mp3","speed":100}`, `{"name":"../x.mp3","speed":100}`} {
		if code := set(body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, code)
		}
	}
	rr := httptest.NewRecorder()
	srv.handleDeleteBackingtrack(rr, httptest.NewRequest(http.MethodDelete, "/api/backingtracks/delete/Loop.mp3", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rr.Code, rr.Body.String())
	}
	os.WriteFile(filepath.Join(dir, "Loop.mp3"), []byte("x"), 0644)
	if got := listed(); !strings.Contains(got, `"start":0,"end":0},"speed":100,"transpose":0,"tune":0}`) {
		t.Errorf("a new file has the settings of the deleted one:\n%s", got)
	}
}
