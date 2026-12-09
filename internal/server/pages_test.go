package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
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

// escapeHtml output goes into attributes (data-select="..."): a track named
// with quotes must neither break the attribute nor inject one.
func TestRecordPageEscapesQuotes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	src, err := os.ReadFile("../../web/static/record.js")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?s)function escapeHtml\(text\) \{.*?\n    \}`).Find(src)
	if fn == nil {
		t.Fatal("escapeHtml not found in record.js")
	}
	script := string(fn) + "\nprocess.stdout.write(escapeHtml(`x\" onmouseover=\"alert(1)' <b>&`));"
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	if got, want := string(out), "x&quot; onmouseover=&quot;alert(1)&#39; &lt;b&gt;&amp;"; got != want {
		t.Fatalf("escapeHtml = %q, want %q", got, want)
	}
}

// The song field shows "Jam" while the file is Jam_<date>_<time>; a
// typed name, or a _takeN rename, shows as it is.
func TestRecordPageHidesTheDateOfTheDefaultName(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	src, err := os.ReadFile("../../web/static/record.js")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?s)function songLabel\(name\) \{.*?\n    \}`).Find(src)
	if fn == nil {
		t.Fatal("songLabel not found in record.js")
	}
	script := string(fn) + "\nprocess.stdout.write([" +
		"'Jam_20261209_195837', 'Blues', 'Blues_take2', 'Riff_20261209'].map(songLabel).join('|'));"
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	if got, want := string(out), "Jam|Blues|Blues_take2|Riff_20261209"; got != want {
		t.Fatalf("songLabel = %q, want %q", got, want)
	}
}

// Each light is grey (input missing), blue (input found) or green (sound
// coming in, only measured while recording).
func TestRecordPageLightStates(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	src, err := os.ReadFile("../../web/static/record.js")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?s)function lightStates\(ctx\) \{.*?\n    \}`).Find(src)
	if fn == nil {
		t.Fatal("lightStates not found in record.js")
	}
	cases := []struct{ name, ctx, want string }{
		{"at rest", `{status: 'STANDBY', sources: {guitar: 'available', mic: 'unavailable'}, backingPlaying: false}`,
			`{"guitar":"found","mic":"missing","backingtrack":"missing"}`},
		{"at rest, backing app playing", `{status: 'STANDBY', sources: {guitar: 'available', mic: 'available'}, backingPlaying: true}`,
			`{"guitar":"found","mic":"found","backingtrack":"found"}`},
		{"waiting for mic", `{status: 'READY', sources: {guitar: 'available', mic: 'available'}, waitingFor: ['mic']}`,
			`{"guitar":"found","mic":"missing","backingtrack":"missing"}`},
		{"recording", `{status: 'RECORDING', sources: {guitar: 'available', mic: 'available'}, backingApps: ['chrome'],
			signal: {guitar: true, mic: false, backingtrack: false}}`,
			`{"guitar":"sound","mic":"found","backingtrack":"found"}`},
		{"recording, backing playing", `{status: 'RECORDING', sources: {guitar: 'available', mic: 'unavailable'}, backingApps: [],
			signal: {backingtrack: true}}`,
			`{"guitar":"found","mic":"missing","backingtrack":"sound"}`},
	}
	for _, c := range cases {
		script := string(fn) + "\nconst ctx = Object.assign({names: ['guitar', 'mic', 'backingtrack'], backingName: 'backingtrack'}, " +
			c.ctx + ");\nprocess.stdout.write(JSON.stringify(lightStates(ctx)));"
		out, err := exec.Command(node, "-e", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", c.name, err, out)
		}
		if string(out) != c.want {
			t.Errorf("%s: lightStates = %s, want %s", c.name, out, c.want)
		}
	}
}

// Record page behaviour, run in node with a fake page and server
// (testdata/record_harness.js).
func TestRecordPageBehaviour(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"backing-restarts",     // a track that ended in READY plays again on RECORDING
		"backing-locked",       // no backing change mid-take
		"no-overlapping-polls", // a slow /status does not pile up requests
		"hung-status-recovers", // a /status that never answers does not stop polling
		"rec-refresh-not-lost", // the refresh asked by REC is not dropped
	} {
		out, err := exec.Command(node, "testdata/record_harness.js", "../../web/static/record.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}
