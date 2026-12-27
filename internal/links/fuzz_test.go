package links

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// Whatever the link, and whatever its site answers, the backing track gets a
// plain file name, without a folder. Nothing is downloaded. Run longer with
// go test ./internal/links -run '^$' -fuzz FuzzLinkGivesPlainFileName -fuzztime 1m
func FuzzLinkGivesPlainFileName(f *testing.F) {
	for _, seed := range [][3]string{
		{"https://example.com/a/My%20tune.flac", "", "application/octet-stream"},
		{"http://example.com/..%2F..%2Fx.wav", `attachment; filename="../../x.wav"`, "audio/wav"},
		{"https://example.com", `attachment; filename*=UTF-8''%2e%2e%2fx.mp3`, "audio/mpeg"},
		{"https://example.com/..", `attachment; filename="..\\..\\con.mp3"`, "audio/mpeg; charset=x"},
		{"https://user:pw@example.com/a.mp3", "", ""}, {"file:///etc/passwd", "", ""},
		{"-o/tmp/x", "", ""}, {"http://[::1]:80/a.mp3", "", "text/html"},
	} {
		f.Add(seed[0], seed[1], seed[2])
	}
	f.Fuzz(func(t *testing.T, link, disposition, kind string) {
		if Check(link) != nil {
			return
		}
		if !strings.HasPrefix(strings.ToLower(link), "http://") && !strings.HasPrefix(strings.ToLower(link), "https://") {
			t.Fatalf("accepted %q", link) // also what keeps it from being an option of yt-dlp
		}
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		resp := &http.Response{Request: &http.Request{URL: u}, Header: http.Header{
			"Content-Disposition": {disposition}, "Content-Type": {kind}}}
		title, ext, isFile := describe(resp)
		if !isFile && ext != "" {
			t.Fatalf("a page with the extension %q", ext)
		}
		name := CleanName(title)
		if name == "" || len(name) > maxNameLen || !utf8.ValidString(name) || name[0] == '.' || name[0] == '-' ||
			strings.ContainsAny(name, "/\\\x00\n") || strings.Contains(name, "..") {
			t.Fatalf("link %q, disposition %q: name %q", link, disposition, name)
		}
	})
}
