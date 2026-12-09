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
