package server

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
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

// The same menu on every page, each entry with an icon and a word, and the
// page one is on marked; the name of the app leads to the Record page.
func TestMenu(t *testing.T) {
	s := newTestServer(t)
	menu := regexp.MustCompile(`(?s)<span class="menu">.*?</nav>`)
	entry := regexp.MustCompile(`<a href="([^"]+)"( class="on")?><svg class="ico" [^>]*aria-hidden="true">.+?</svg><span>([A-Z][a-z]+)</span></a>`)
	first := ""
	for _, page := range []string{"/", "/practice", "/recordings", "/config", "/about"} {
		req := httptest.NewRequest(http.MethodGet, page, nil)
		req.Host = "localhost"
		rr := httptest.NewRecorder()
		s.handler().ServeHTTP(rr, req)
		body := rr.Body.String()
		if !strings.Contains(body, `<a href="/" class="brand">JamCapture</a>`) {
			t.Errorf("%s: the name does not lead to the Record page", page)
		}
		got := menu.FindString(body)
		words, on := "", ""
		for _, m := range entry.FindAllStringSubmatch(got, -1) {
			words += m[1] + " " + m[3] + "\n"
			if m[2] != "" {
				on += m[1]
			}
		}
		if want := "/ Record\n/practice Practice\n/recordings Recordings\n/config Settings\n"; words != want {
			t.Errorf("%s: menu %q, want %q", page, words, want)
		}
		if want := strings.TrimSuffix(page, "/about"); on != want {
			t.Errorf("%s: marked %q, want %q", page, on, want)
		}
		same := strings.ReplaceAll(got, ` class="on"`, "")
		if first == "" {
			first = same
		} else if same != first {
			t.Errorf("%s: not the menu of the other pages", page)
		}
	}
}

// An icon without a word has a name: on hover, and for screen readers.
func TestIconsAloneAreNamed(t *testing.T) {
	s := newTestServer(t)
	for page, wants := range map[string][]string{
		"/": {`<label for="backing-volume" title="Volume"><svg `, `id="backing-volume" [^>]*aria-label="Volume of this track"`,
			`<select id="backing-plays" [^>]*aria-label="Passage"`},
		"/practice": {`<label for="volume" title="Volume"><svg `, `id="volume" [^>]*aria-label="Volume of this track"`,
			`id="a-here" title="Set A here" aria-label="Set A here"><svg .+?</svg> A</button>`,
			`id="b-here" title="Set B here" aria-label="Set B here"><svg .+?</svg> B</button>`,
			`<span role="img" title="Zoom" aria-label="Zoom"><svg `},
	} {
		req := httptest.NewRequest(http.MethodGet, page, nil)
		req.Host = "localhost"
		rr := httptest.NewRecorder()
		s.handler().ServeHTTP(rr, req)
		for _, want := range wants {
			if !regexp.MustCompile(want).MatchString(rr.Body.String()) {
				t.Errorf("%s lacks %s", page, want)
			}
		}
	}
}
