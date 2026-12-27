package server

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// Every page but the Record one, which shows it all, says that a recording is running.
func TestOtherPagesSayThatItRecords(t *testing.T) {
	s := newTestServer(t)
	for _, page := range []string{"/recordings", "/config", "/practice", "/about"} {
		req := httptest.NewRequest(http.MethodGet, page, nil)
		req.Host = "localhost"
		rr := httptest.NewRecorder()
		s.handler().ServeHTTP(rr, req)
		if !strings.Contains(rr.Body.String(), `src="/static/nav.js"`) {
			t.Errorf("%s does not load nav.js", page)
		}
	}
	rr := httptest.NewRecorder()
	s.handleStaticAsset(rr, httptest.NewRequest(http.MethodGet, "/static/nav.js", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("GET /static/nav.js = %d", rr.Code)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/nav_harness.js", "../../web/static/nav.js").CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != "ok" {
		t.Errorf("%v: %s", err, got)
	}
}
