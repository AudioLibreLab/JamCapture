package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Started from a folder with other pages, as the project folder of a newer
// version, JamCapture shows its own: it does not know what the others ask.
func TestShowsItsOwnPages(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "web", "static", "practice.html")
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("another version"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	read := func() string {
		t.Helper()
		content, err := readWebPage("static/practice.html")
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	if got := read(); !strings.Contains(got, "loop-save") {
		t.Errorf("shows the pages of the folder: %q", got)
	}
	t.Setenv("JAMCAPTURE_WEB_DIR", filepath.Join(dir, "web")) // on request
	if got := read(); got != "another version" {
		t.Errorf("JAMCAPTURE_WEB_DIR is ignored: %.40q", got)
	}
}
