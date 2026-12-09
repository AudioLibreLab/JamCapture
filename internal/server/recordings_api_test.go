package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
