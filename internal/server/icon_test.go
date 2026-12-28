package server

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every page shows the icon of JamCapture in its tab: the drawing, or the
// picture made from it where the browser does not take an SVG.
func TestTabIcon(t *testing.T) {
	routes := (&Server{}).routes()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, w.Code)
		}
		return w
	}
	for _, page := range []string{"/", "/recordings", "/practice", "/config", "/about"} {
		body := get(page).Body.String()
		for _, link := range []string{
			`<link rel="icon" href="/static/icon.png" sizes="128x128" type="image/png">`,
			`<link rel="icon" href="/static/icon.svg" sizes="any" type="image/svg+xml">`,
		} {
			if !strings.Contains(body, link) {
				t.Errorf("%s has no %s", page, link)
			}
		}
	}
	svg := get("/static/icon.svg")
	if got := svg.Header().Get("Content-Type"); got != "image/svg+xml" || !strings.Contains(svg.Body.String(), "<svg") {
		t.Errorf("icon.svg is served as %q", got)
	}
	picture := get("/static/icon.png")
	if got := picture.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("icon.png is served as %q", got)
	}
	img, err := png.Decode(bytes.NewReader(picture.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 128 || b.Dy() != 128 {
		t.Errorf("icon.png is %v, want 128x128", b)
	}
	if _, _, _, alpha := img.At(0, 0).RGBA(); alpha != 0 {
		t.Error("the corners of icon.png are not transparent")
	}
}
