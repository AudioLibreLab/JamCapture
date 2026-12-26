package server

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The two icons of the backing track have no text: each needs a tooltip and
// the same name for a screen reader, and must work from the keyboard.
func TestBackingTrackIconsAreNamed(t *testing.T) {
	page, err := os.ReadFile("../../web/static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range map[string]string{
		"backing-change": "Choose another track",
		"backing-adjust": "Set the loop, speed and key",
	} {
		tag := regexp.MustCompile(`<(a|button) [^>]*id="` + id + `"[^>]*><svg`).FindString(string(page))
		if tag == "" {
			t.Errorf("%s is not an icon", id)
			continue
		}
		for _, want := range []string{`title="` + name + `"`, `aria-label="` + name + `"`} {
			if !strings.Contains(tag, want) {
				t.Errorf("%s: no %s in %s", id, want, tag)
			}
		}
		if strings.HasPrefix(tag, "<a ") && !strings.Contains(tag, "href=") {
			t.Errorf("%s cannot be reached from the keyboard: %s", id, tag)
		}
	}
}
