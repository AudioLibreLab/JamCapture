package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The former main page, with its player, lives on at /recordings.
func TestRecordingsPageServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleRecordingsPage(w, httptest.NewRequest(http.MethodGet, "/recordings", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Backingtracks") {
		t.Fatalf("GET /recordings = %d, body without the player tabs", w.Code)
	}
}

func TestStylesheetServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleStaticAsset(w, httptest.NewRequest(http.MethodGet, "/static/jc.css", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") ||
		!strings.Contains(w.Body.String(), ".recbtn") {
		t.Fatalf("GET /static/jc.css = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}

// The Record page: the controls of a jam, on the style C stylesheet.
func TestRecordPageHasControls(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleIndex(w, httptest.NewRequest(http.MethodGet, "/", nil))
	body := w.Body.String()
	for _, want := range []string{`id="rec"`, `id="lights"`, `id="backing-switch"`, `id="auto-takes"`, "jc.css", "record.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("Record page misses %s", want)
		}
	}
	if strings.Contains(body, "pico") {
		t.Error("Record page still loads Pico CSS")
	}
}

func TestRecordScriptServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleStaticAsset(w, httptest.NewRequest(http.MethodGet, "/static/record.js", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("GET /static/record.js = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}
