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
