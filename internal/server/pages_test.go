package server

import (
	"crypto/sha256"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/version"
)

// The Recordings page: songs and takes, on the style C stylesheet.
func TestRecordingsPageServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleRecordingsPage(w, httptest.NewRequest(http.MethodGet, "/recordings", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("GET /recordings = %d", w.Code)
	}
	for _, want := range []string{`id="list"`, `id="search-row"`, `id="note"`, "jc.css", "recordings.js",
		`<title>JamCapture · Recordings</title>`} {
		if !strings.Contains(body, want) {
			t.Errorf("Recordings page lacks %s", want)
		}
	}
	if strings.Contains(body, "pico") {
		t.Error("Recordings page still loads Pico CSS")
	}
}

func TestRecordingsScriptServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleStaticAsset(w, httptest.NewRequest(http.MethodGet, "/static/recordings.js", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("GET /static/recordings.js = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}

// Recordings page behaviour, run in node with a fake page and server
// (testdata/recordings_harness.js).
func TestRecordingsPageBehaviour(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"list-newest-first", // songs newest first, takes under their song
		"plain-names",       // without the date of the file name, kept by a rename
		"mixer-percent",
		"delete-to-trash",      // no dialog, row gone, the note says where
		"search-hidden-for-10", // search only past 10 songs
		"search-shown-for-11",
		"delete-stops-player",     // no player left on a deleted file
		"backing-on",              // copied, current, REC plays it
		"backing-off",             // the next one takes over
		"backing-list-error",      // not an empty list
		"backing-off-other",       // the current one stays
		"backing-off-says-loops",  // they are kept
		"backing-added-explained", // why it cannot be switched off
		"backing-no-mix",          // says what to do
		"backing-off-stops-player",
		"backing-click-twice", // one request
		"added-files-listed",  // in the same list, a copy is not a second row
		"sort-backing-first",  // a take that is on counts for its song
		"remix-from-link",     // from the Record page
		"remix-from-stale-link",
		"delete-keeps-backing", // its copy becomes an added file
		"play-local-file",      // play a file from this device
		"remix-opens-panel",    // one slider per MKV track
		"remix-of-a-take",      // under the take
		"remix-kept-on-redraw", // with its sliders
		"remix-last-click-wins",
		"remix-save-once",
		"remix-saved-volumes", // the mixer opens as it was left
		"remix-render",        // render posts the volumes, the new mix plays
		"remix-needs-mkv",     // no remix without the MKV
		"rename-song",         // in place; a refusal keeps the field open
		"progress-line",       // under the song that plays, kept on pause
		"rename-cancel",       // Escape
		"rename-after-remix",  // the new mix stops too
		"delete-after-remix",
		"rename-keeps-focus", // when the list is drawn again
		"rename-songs-only",  // takes follow their song
		"select-ticks",       // a song with its takes, all, none
		"select-delete",      // asks once; one refused does not stop the others
		"select-download",    // one zip
		"select-and-search",  // what is ticked but not shown is told
		"link-of-a-track",    // the name of a downloaded track opens its page
	} {
		out, err := exec.Command(node, "testdata/recordings_harness.js", "../../web/static/recordings.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}

func TestIconsScriptServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handleStaticAsset(w, httptest.NewRequest(http.MethodGet, "/static/icons.js", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("GET /static/icons.js = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, page := range []string{"index.html", "recordings.html"} {
		data, err := os.ReadFile("../../web/static/" + page)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `src="/static/icons.js"`) {
			t.Errorf("%s does not load icons.js", page)
		}
	}
}

// Every script and style a page asks for is served.
func TestPageAssetsServed(t *testing.T) {
	s := newTestServer(t)
	asset := regexp.MustCompile(`(?:src|href)="(/static/[^"]+)"`)
	for _, page := range []string{"index.html", "recordings.html", "practice.html", "config.html", "about.html"} {
		data, err := os.ReadFile("../../web/static/" + page)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range asset.FindAllStringSubmatch(string(data), -1) {
			w := httptest.NewRecorder()
			s.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, m[1], nil))
			if w.Code != http.StatusOK {
				t.Errorf("%s: GET %s = %d", page, m[1], w.Code)
			}
		}
	}
}

// What a backing track plays, on both pages (web/static/loops.js).
func TestLoopsList(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/loops_harness.js", "../../web/static/loops.js").CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != "ok" {
		t.Errorf("%v: %s", err, got)
	}
	s := newTestServer(t)
	for path, want := range map[string]string{"/": `src="/static/loops.js"`, "/practice": `src="/static/loops.js"`, "/static/loops.js": "JCLoops"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "localhost"
		rr := httptest.NewRecorder()
		s.handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), want) {
			t.Errorf("GET %s = %d, without %s", path, rr.Code, want)
		}
	}
}

// The names shown on the pages (web/static/names.js).
func TestNames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, page := range []string{"index.html", "recordings.html", "practice.html", "config.html"} {
		data, err := os.ReadFile("../../web/static/" + page)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `src="/static/names.js"`) {
			t.Errorf("%s does not load names.js", page)
		}
	}
	out, err := exec.Command(node, "testdata/names_harness.js", "../../web/static/names.js").CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != "ok" {
		t.Errorf("%v: %s", err, got)
	}
}

// The icon buttons shared by the Record and Recordings pages
// (testdata/icons_harness.js).
func TestIconButtons(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"order",      // download, remix, backing track, delete
		"on-off",     // the tooltip says what a click does
		"no-mkv",     // no remix
		"no-mix",     // cannot be a backing track yet
		"remix-link", // from the Record page
		"escaping",   // quotes, # and % in names
		"added",      // a file added by hand
	} {
		out, err := exec.Command(node, "testdata/icons_harness.js", "../../web/static/icons.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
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
	for _, want := range []string{`id="rec"`, `id="lights"`, `id="backing-switch"`, `id="auto-takes"`, `list="song-names"`, `<datalist id="song-names"`, "jc.css", "record.js"} {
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
		{"recording, backing playing", `{status: 'RECORDING', sources: {guitar: 'unavailable', mic: 'available'}, backingApps: [],
			notConnected: ['mic'], signal: {backingtrack: true}}`, // the sources are those of the start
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
		"nothing-to-play", // says what to do
		"one-profile",     // nothing to choose: no card
		"profile-card-from-two",
		"plain-names",      // without the date of the file name, kept by a rename
		"backing-restarts", // a track that ended in READY plays again on RECORDING
		"latest-actions",   // the icons of the Recordings page
		"latest-other-page-stops",
		"latest-backing-on",        // copied, current, switch on, REC plays it
		"latest-backing-off",       // the next one takes over, the player stops
		"latest-backing-off-loops", // they are kept
		"latest-backing-twice",     // one request
		"latest-delete",
		"backing-search-hidden",         // not for 5 tracks
		"backing-search",                // filters, Enter picks the first match
		"backing-search-keys",           // Escape closes, Space does not record
		"backing-refreshed-after-error", // REC is possible then
		"backing-list-error",            // not an empty list
		"latest-rename-backing",
		"backing-refreshed-on-return", // changed from another device
		"backing-locked",              // no backing change mid-take
		"backing-passage",             // loop and speed of the Practice page, also with REC
		"loop-switch",                 // same setting as on the Practice page
		"backing-volume",              // heard, saved and recorded
		"save-speed",                  // of a loop or of the song
		"choose-loop",                 // whole song, saved loop or passage
		"link-added",                  // a backing track from a link
		"link-added-while-recording",
		"link-error",
		"link-refused",
		"link-cancel",
		"link-resumed",
		"file-added", // a backing track from a local file
		"file-refused",
		"file-first-track",     // seen without opening the list
		"takes-or-backing",     // auto takes only without a backing track
		"no-overlapping-polls", // a slow /status does not pile up requests
		"hung-status-recovers", // a /status that never answers does not stop polling
		"rec-refresh-not-lost", // the refresh asked by REC is not dropped
		"latest-after-stop",    // latest takes show the mix written by STOP
		"song-name-saved",      // the typed name is saved and comes back after STOP
		"progress-line",        // under what plays, even with two files of the same name
		"rename-latest",        // click a latest take's name to rename its song
		"rename-during-stop",   // the refresh after the mix keeps the field
		"song-suggestions",     // names of the existing songs, for the song field
		"rec-track-with-accents",
		"asks-when-missing",     // before the take: record without it, or cancel
		"computer-only",         // a name for a musician
		"not-connected",         // during the take, until it is back
		"no-sound-at-all",       // from any instrument; one silent input is normal
		"leaving-during-a-take", // it would cut the backing track
		"browser-not-ticked",    // it plays the backing track: said before REC
		"browser-chrome-not-ticked",
		"browser-not-recognised",
		"browser-of-a-phone",
		"backing-cannot-play", // said during the take
		"server-closed",       // at rest
		"server-gone",         // during a take: says it, the time stops
		"recording-breaks",    // says it, and shows what was kept once mixed
		"rec-dates-the-name",  // REC asks for a date, the track's name is not kept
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

func TestSettingsPageServed(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.handleConfigPage(rec, httptest.NewRequest(http.MethodGet, "/config", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{"/static/settings.js", "/static/jc.css", `href="/config" class="on"`,
		"docs/configuration.md#profiles", `target="_blank"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Settings page lacks %q", want)
		}
	}
	for _, banned := range []string{"pico", "htmx", "cdn.", "unpkg"} {
		if strings.Contains(strings.ToLower(body), banned) {
			t.Errorf("Settings page still uses %q", banned)
		}
	}
	// The audio player is only used by the tray icon and the CLI: set in the YAML file.
	if strings.Contains(body, "audio-player") {
		t.Error("Settings page still shows the audio player field")
	}
}

func TestSettingsScriptServed(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.handleStaticAsset(rec, httptest.NewRequest(http.MethodGet, "/static/settings.js", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("settings.js: status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// Settings page behaviour, run in node with a fake page and server
// (testdata/settings_harness.js).
func TestSettingsPageBehaviour(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"language", "language-refused", "profiles-listed", // active first with ✓, channels shown
		"activate-profile",        // posts the profile, ✓ moves
		"activate-refused",        // 409 during a session: error shown, ✓ stays
		"profile-error",           // a broken profile does not break the page
		"toggle-backing-source",   // on/off per app, playing mark
		"folders-shown",           // general settings
		"add-source",              // a JACK app proposed as instrument
		"add-source-none-playing", // nothing to add: hint, Add disabled
		"add-source-refused",      // the refusal shows next to Add, not only at the top
		"details-toggle",          // a click on a profile name shows or hides its channels
		"channels-compact",        // short device names, no repeated defaults
		"escapes-names",           // quotes and < in names
		"sources-error",           // a failed list shows the error, not "No backing source"
		"toggle-sends-box-state",  // a quick untick + re-tick saves what the box shows
		"source-labels",           // custom label, running mark
		"plain-inputs",            // Microphone, not the model of the sound card
	} {
		out, err := exec.Command(node, "testdata/settings_harness.js", "../../web/static/settings.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}

// Old bookmarks of the Mix page land on the Recordings page, where remix lives.
func TestMixRedirectsToRecordings(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mix", nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/recordings" {
		t.Fatalf("/mix: status %d, Location %q; want 301 to /recordings", rec.Code, rec.Header().Get("Location"))
	}
}

func TestNoPageUsesACDN(t *testing.T) {
	s := newTestServer(t)
	mux := s.routes()
	for _, page := range []string{"/", "/recordings", "/config"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, page, nil))
		body := strings.ToLower(rec.Body.String())
		for _, banned := range []string{"cdn.", "unpkg", "pico", "htmx"} {
			if strings.Contains(body, banned) {
				t.Errorf("%s still uses %q", page, banned)
			}
		}
	}
}

func TestThemeCSSGone(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.handleStaticAsset(rec, httptest.NewRequest(http.MethodGet, "/static/theme.css", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/static/theme.css: status %d, want 404", rec.Code)
	}
}

// Error text is red and a disabled button looks disabled.
func TestStylesheetErrorAndDisabledStyles(t *testing.T) {
	css, err := os.ReadFile("../../web/static/jc.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{".row.err", ".row button.primary:disabled"} {
		if !strings.Contains(string(css), rule) {
			t.Errorf("jc.css lacks %s", rule)
		}
	}
}

// Music styles (issue #16): a second switch next to the theme one.
func TestStyleSwitch(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"style-default",     // classic: no data-style
		"style-menu",        // every style, its icon, the choice remembered
		"style-menu-closes", // a click elsewhere, or on the switch again
		"style-menu-keys",   // arrows, Escape, and Space does not record
		"style-saved",       // a saved style applies at load
		"style-no-storage",  // blocked localStorage: the switch still works
	} {
		out, err := exec.Command(node, "testdata/theme_harness.js", "../../web/static/theme.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}

var musicStyles = []string{"jazzy", "funky", "bluesy", "hiphop", "electro"}

// Each style sets all its colours in light, dark and auto, and leaves the
// signal colours alone: red (REC), green (sound) and the blue of a found input.
func TestStylesInStylesheet(t *testing.T) {
	data, err := os.ReadFile("../../web/static/jc.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	block := func(pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern + ` \{([^}]*)\}`).FindStringSubmatch(css)
		if m == nil {
			t.Errorf("jc.css lacks %s", pattern)
			return ""
		}
		return strings.Join(strings.Fields(m[1]), " ")
	}
	for _, style := range musicStyles {
		root := `:root\[data-style="` + style + `"\]`
		light := block(root)
		dark := block(root + `\[data-theme="dark"\]`)
		// Auto is dark only when the system is.
		auto := block(`@media \(prefers-color-scheme: dark\) \{\s*` + root + `:not\(\[data-theme\]\)`)
		if auto != dark {
			t.Errorf("%s: auto on a dark system differs from dark:\n%s\n%s", style, auto, dark)
		}
		for name, b := range map[string]string{"light": light, "dark": dark} {
			for _, token := range []string{"--bg", "--card", "--line", "--text", "--muted", "--faint", "--blue", "--on-accent"} {
				if !strings.Contains(b, token+": ") {
					t.Errorf("%s %s does not set %s", style, name, token)
				}
			}
			for _, token := range []string{"--red", "--green", "--found"} {
				if strings.Contains(b, token+":") {
					t.Errorf("%s %s changes %s", style, name, token)
				}
			}
		}
	}
	if !strings.Contains(block(`\nbody`), "var(--font)") {
		t.Error("body font is not a token (--font)")
	}
}

// The lights mean the same in every style: the help says blue and green, so
// neither follows the accent, and their size does not depend on the font.
func TestSignalLightsSameInEveryStyle(t *testing.T) {
	data, err := os.ReadFile("../../web/static/jc.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	for _, want := range []string{
		`--found: #007aff;`,
		`\.light\.found::before \{ background: var\(--found\); \}`,
		`\.light\.on::before \{ background: var\(--green\); \}`,
		`\.light::before \{ content: ""; [^}]*width: \d+px; height: \d+px; border-radius: 50%;`,
	} {
		if !regexp.MustCompile(want).MatchString(css) {
			t.Errorf("jc.css lacks %s", want)
		}
	}
}

// On a phone the menu takes its own row, or the switches leave the screen.
func TestNavWrapsOnPhone(t *testing.T) {
	data, err := os.ReadFile("../../web/static/jc.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?s)@media \(max-width: 460px\) \{.*?\.nav \{ flex-wrap: wrap;.*?\.nav \.menu \{ order: 1; flex-basis: 100%;`).Match(data) {
		t.Error("the nav does not wrap below 460px")
	}
}

// Text stays readable in every style, in light, dark and auto: links and grey
// text on the cards and on the page, and text on an accent button. The blue of
// the classic style was too dark on its dark cards (3.5).
func TestStylesContrast(t *testing.T) {
	data, err := os.ReadFile("../../web/static/jc.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	if !regexp.MustCompile(`button\.primary \{[^}]*color: var\(--on-accent\)`).MatchString(css) {
		t.Error("primary button text does not use --on-accent")
	}
	var selectors []string
	for _, style := range musicStyles {
		root := `:root[data-style="` + style + `"]`
		selectors = append(selectors, root+" {", root+`[data-theme="dark"] {`, root+":not([data-theme]) {")
	}
	// Classic in light is the blue everyone knows, kept on purpose (4.0).
	selectors = append(selectors, "\n"+`:root[data-theme="dark"] {`, "\n    :root:not([data-theme]) {")
	for _, sel := range selectors {
		i := strings.Index(css, sel)
		if i < 0 {
			t.Errorf("jc.css lacks %s", sel)
			continue
		}
		block := css[i : i+strings.Index(css[i:], "}")]
		for _, pair := range [][2]string{{"--blue", "--card"}, {"--blue", "--bg"}, {"--blue", "--on-accent"},
			{"--muted", "--card"}, {"--muted", "--bg"}, {"--text", "--card"}} {
			var colour [2]string
			for k, name := range pair {
				if m := regexp.MustCompile(name + `: (#[0-9a-f]{6}|#[0-9a-f]{3});`).FindStringSubmatch(block); m != nil {
					colour[k] = m[1]
				}
				if len(colour[k]) == 4 { // #fff
					c := colour[k]
					colour[k] = "#" + c[1:2] + c[1:2] + c[2:3] + c[2:3] + c[3:4] + c[3:4]
				}
			}
			if colour[0] == "" || colour[1] == "" {
				t.Errorf("%s lacks %s or %s", sel, pair[0], pair[1])
				continue
			}
			if c := contrast(t, colour[0], colour[1]); c < 4.5 {
				t.Errorf("%s %s on %s: contrast %.1f, want at least 4.5", sel, pair[0], pair[1], c)
			}
		}
	}
}

// contrast is the WCAG contrast ratio of two #rrggbb colours.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	luminance := func(hex string) float64 {
		n, err := strconv.ParseUint(hex[1:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		channel := func(v uint64) float64 {
			c := float64(v&0xff) / 255
			if c <= 0.03928 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(n>>16) + 0.7152*channel(n>>8) + 0.0722*channel(n)
	}
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// The line under the song being played: time, total, and seeking.
func TestProgressLine(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/progress_harness.js", "../../web/static/progress.js").CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "ok" {
		t.Error(got)
	}
	w := httptest.NewRecorder()
	newTestServer(t).handleStaticAsset(w, httptest.NewRequest(http.MethodGet, "/static/progress.js", nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Errorf("GET /static/progress.js = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, page := range []string{"index.html", "recordings.html", "practice.html"} {
		data, err := os.ReadFile("../../web/static/" + page)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `src="/static/progress.js"`) {
			t.Errorf("%s does not load progress.js", page)
		}
	}
}

// The player shared by the Record and Practice pages (testdata/player_harness.js).
func TestPlayer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"take",                 // as recorded, on <audio>
		"loop",                 // from A, exact, the context rests after pause
		"whole-track-loop",     // no markers
		"end",                  // loop off: plays past B, ends, starts again
		"live",                 // speed and markers while it plays
		"pitch",                // semitones and cents, live
		"markers-past-the-end", // the file got shorter
		"last-chosen-wins",     // track changed while the first one loads
		"rec-before-loaded",    // REC does not wait for the track
		"pause-while-loading",
		"impatient-start",
		"change-while-filling",
		"outline-before-click", // no sound allowed yet
		"no-worklet",           // http:// from a phone
		"engine-fails",
		"cannot-decode",
		"hear-a",    // a short part repeats, loop off
		"hear-join", // the end then the start, through the jump of the engine
		"hear-on-audio",
		"volume", // of the track, whatever REC mutes
		"volume-on-audio",
		"same-loudness", // whatever the file
		"louder",        // up to 200 %, without crackling
	} {
		out, err := exec.Command(node, "testdata/player_harness.js", "../../web/static/player.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}

// The picture of the Practice page (testdata/waveform_harness.js).
func TestWaveform(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"sweep-zooms", // and never moves A or B
		"line-is-not-a-handle",
		"label-moves",
		"click-plays",
		"cancelled",
		"own-zoom-kept", // after hearing A or the join
	} {
		out, err := exec.Command(node, "testdata/waveform_harness.js", "../../web/static/waveform.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}

func TestPracticePageServed(t *testing.T) {
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.handlePracticePage(w, httptest.NewRequest(http.MethodGet, "/practice", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /practice = %d", w.Code)
	}
	for _, script := range []string{"stretch.js", "player.js", "waveform.js", "practice.js"} {
		if !strings.Contains(w.Body.String(), `src="/static/`+script+`"`) {
			t.Errorf("Practice page does not load %s", script)
		}
		a := httptest.NewRecorder()
		s.handleStaticAsset(a, httptest.NewRequest(http.MethodGet, "/static/"+script, nil))
		if a.Code != http.StatusOK || !strings.HasPrefix(a.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("GET /static/%s = %d %q", script, a.Code, a.Header().Get("Content-Type"))
		}
	}
}

// Practice page behaviour (testdata/practice_harness.js).
func TestPracticePageBehaviour(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, scenario := range []string{
		"restart",         // back to the start of the loop, or of the song
		"by-ear",          // A then B while it plays: it loops, saved
		"loop-off-past-b", // to set B further
		"typed-times",
		"steps", // 10 ms, 100 and 1 with a key; never crossed
		"whole-track",
		"drag", // saved once, at the end
		"undo", // every change of A and B, clear included
		"speed",
		"volume", // one for the song and its loops
		"song-speed",
		"pitch",
		"pitch-not-here", // no engine: said, not offered
		"last-save-wins",
		"save-error",
		"recording", // its sound would be recorded
		"typing",    // the keys do not act in a field
		"saved-passage",
		"no-track",            // asks for one
		"choose-track",        // after the changes of the other one are saved
		"choose-track-search", // past 5 tracks, as on the Record page
		"other-device",        // followed at rest only
		"saved-loops",         // save, load, undo, refused names
		"saved-loops-there",
		"same-place",             // two loops there: the buttons are about the one shown
		"saved-loops-old-server", // tells that they are not kept
		"help",                   // one text at a time
		"whole-song",             // chosen from the list, without losing the passage
		"saved-loops-full",       // 50, as the server
		"hear",                   // A, then the join, while the markers move
		"hear-edges",             // short passage, end of the track, no B, no sound
		"hear-while-loading",
		"hear-seconds", // the time around the markers, remembered here only
	} {
		out, err := exec.Command(node, "testdata/practice_harness.js", "../../web/static/practice.js", scenario).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: node: %v\n%s", scenario, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok" {
			t.Errorf("%s: %s", scenario, got)
		}
	}
}

// The library is the published one, served with its licence.
func TestStretchLibrary(t *testing.T) {
	w := httptest.NewRecorder()
	newTestServer(t).handleStaticAsset(w, httptest.NewRequest(http.MethodGet, "/static/stretch.js", nil))
	notice, code, found := strings.Cut(w.Body.String(), " */\n")
	if !found || !strings.Contains(notice, "Copyright (c) 2022 Geraint Luff") || !strings.Contains(notice, "Permission is hereby granted") {
		t.Error("stretch.js lacks its licence")
	}
	const want = "fe0e23b6bb5dbffb231a91e7dc39f9d2a7d10c7f793fb0237d819ca748f7f778"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(code))); got != want {
		t.Errorf("stretch.js is not SignalsmithStretch.js 1.3.2: sha256 %s", got)
	}
}

// The version at the bottom of every page leads to the About page.
func TestAboutPage(t *testing.T) {
	s := newTestServer(t)
	for name, handler := range map[string]http.HandlerFunc{
		"record": s.handleIndex, "recordings": s.handleRecordingsPage, "settings": s.handleConfigPage} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if want := `<a href="/about">JamCapture ` + version.String() + `</a>`; !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s page misses %s", name, want)
		}
	}
	w := httptest.NewRecorder()
	s.handleAboutPage(w, httptest.NewRequest(http.MethodGet, "/about", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, "{{") {
		t.Fatalf("GET /about = %d, %s", w.Code, body)
	}
	for _, want := range []string{`id="version">` + version.String() + `<`, "JamCapture/issues", "JamCapture/releases"} {
		if !strings.Contains(body, want) {
			t.Errorf("About page misses %s", want)
		}
	}
}

// The ways to add a track come before the tracks, however many.
func TestLinkFieldAboveBackingTracks(t *testing.T) {
	page, err := os.ReadFile("../../web/static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for _, id := range []string{"backing-chooser", "backing-options", "backing-loop-row", "backing-plays", "backing-file", "backing-link", "link-running", "backing-search", "backing-list"} {
		at := strings.Index(string(page), `id="`+id+`"`)
		if at <= last {
			t.Errorf("%s is missing or not after the one before it", id)
		}
		last = at
	}
}
