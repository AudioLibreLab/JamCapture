package server

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Each control of the Practice page is beside what it acts on: the zoom under
// the picture, "clear" under A and B, then the sound in its own block.
func TestPracticePageOrder(t *testing.T) {
	content, err := os.ReadFile("../../web/static/practice.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(content)
	last := -1
	for _, part := range []string{`id="wave"`, `id="zoom-out"`, `id="zoom-all"`, `<div class="group">`, `id="play"`, `id="loop"`,
		`id="loop-choice"`, `id="speed"`, `id="a-time"`, `id="b-time"`, `id="loop-rename"`, `id="loop-save"`, `id="clear"`, `<div class="group" id="sound">`, `id="transpose-value"`, `id="tune"`} {
		at := strings.Index(page, part)
		if at < 0 {
			t.Fatalf("no %s", part)
		}
		if at < last {
			t.Errorf("%s is too high in the page", part)
		}
		last = at
	}
}

// What acts on a loop looks like a button, and says what it does.
func TestPracticePageButtons(t *testing.T) {
	content, err := os.ReadFile("../../web/static/practice.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"loop-update", "loop-save", "loop-cancel", "undo", "clear"} {
		if !regexp.MustCompile(`<button type="button" class="step[^"]*" id="` + id + `"`).Match(content) {
			t.Errorf("%s is not a button", id)
		}
	}
}
