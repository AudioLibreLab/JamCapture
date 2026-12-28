package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// The pages follow the computer, then the choice of Settings, kept in the
// configuration: another server finds it.
func TestLanguageOfThePages(t *testing.T) {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANGUAGE"} {
		t.Setenv(name, "")
	}
	t.Setenv("LANG", "fr_FR.UTF-8")
	file := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(file, []byte(`version: 2
active_config: p
definitions:
  channels:
    - {id: guitar, name: guitar, type: hardware, sources: ["in:capture_FL"], audiomode: mono, volume: 1}
configs:
  p:
    channels: [{ref: guitar}]
    output: {format: flac}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	shown := func() string {
		s := &Server{configFile: file}
		languages := map[string]bool{}
		for _, handler := range []http.HandlerFunc{s.handleIndex, s.handlePracticePage, s.handleRecordingsPage, s.handleConfigPage, s.handleAboutPage} {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest(http.MethodGet, "/", nil))
			_, rest, _ := strings.Cut(w.Body.String(), `<html lang="`)
			code, _, _ := strings.Cut(rest, `"`)
			languages[code] = true
		}
		if len(languages) != 1 {
			t.Errorf("the pages are in several languages: %v", languages)
		}
		for code := range languages {
			return code
		}
		return ""
	}
	choose := func(code string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/language", strings.NewReader(url.Values{"language": {code}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		(&Server{configFile: file}).handleLanguage(w, r)
		return w.Code
	}
	if got := shown(); got != "fr" {
		t.Errorf("as the computer: %q, want fr", got)
	}
	if code := choose("en"); code != http.StatusOK || shown() != "en" {
		t.Errorf("chosen: %d, %q, want en", code, shown())
	}
	if code := choose(`"><script>`); code != http.StatusBadRequest || shown() != "en" {
		t.Errorf("unknown language: %d, %q", code, shown())
	}
	if code := choose(""); code != http.StatusOK || shown() != "fr" {
		t.Errorf("as the computer again: %d, %q", code, shown())
	}
}

// Every text has its translation, in each language (testdata/i18n_harness.js).
func TestEveryTextIsTranslated(t *testing.T) {
	for _, l := range config.Languages {
		if l.Code == "en" {
			continue
		}
		if _, ok := staticAssetTypes["lang-"+l.Code+".js"]; !ok {
			t.Errorf("lang-%s.js is not served", l.Code)
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/i18n_harness.js", "../../web/static").CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != "ok" {
		t.Errorf("%v\n%s", err, got)
	}
}
