package links

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// wav is one second of silence, 8 kHz mono.
func wav() []byte {
	data := make([]byte, 16000)
	var b bytes.Buffer
	b.WriteString("RIFF\xa4\x3e\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x80\x3e\x00\x00")
	b.Write(data)
	return b.Bytes()
}

// local returns a Downloader for the test server; tool is the text of a fake
// yt-dlp, "" for none.
func local(t *testing.T, tool string) *Downloader {
	d := New()
	d.allow = func(netip.Addr) bool { return true }
	d.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	if tool != "" {
		file := filepath.Join(t.TempDir(), "yt-dlp")
		if err := os.WriteFile(file, []byte("#!/bin/sh\n"+tool), 0755); err != nil {
			t.Fatal(err)
		}
		d.lookPath = func(string) (string, error) { return file, nil }
	}
	return d
}

func site(t *testing.T) string {
	mux := http.NewServeMux()
	send := func(kind, disposition string, body []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", kind)
			if disposition != "" {
				w.Header().Set("Content-Disposition", disposition)
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write(body)
		}
	}
	mux.HandleFunc("/typed", send("audio/x-wav", `attachment; filename="../../My: tune.wav"`, wav()))
	mux.HandleFunc("/files/", send("application/octet-stream", "", wav()))
	mux.HandleFunc("/fake.wav", send("audio/wav", "", []byte("#EXTM3U\nfile:///etc/passwd\n")))
	mux.HandleFunc("/song.ogg", send("audio/ogg", "", []byte("OggS")))
	mux.HandleFunc("/page", send("text/html", "", []byte("<html>")))
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/typed", http.StatusFound) })
	mux.HandleFunc("/to-file", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestDirectLink(t *testing.T) {
	base := site(t)
	for link, want := range map[string]string{
		"/typed": "My tune.wav", "/moved": "My tune.wav", "/files/Slow%20Blues.wav": "Slow Blues.wav",
	} {
		percent := 0
		file, name, err := local(t, "").Get(context.Background(), base+link, t.TempDir(), func(p int) { percent = p })
		if err != nil {
			t.Errorf("%s: %v", link, err)
			continue
		}
		got, _ := os.ReadFile(file)
		if name != want || percent != 100 || !bytes.Equal(got, wav()) {
			t.Errorf("%s: name %q at %d %%, %d bytes; want %q at 100 %%, the file", link, name, percent, len(got), want)
		}
	}
}

func TestRefused(t *testing.T) {
	base := site(t)
	for link, want := range map[string]string{
		"file:///etc/passwd": "not a link", "--exec=id": "not a link", "ftp://a/b.mp3": "not a link", "": "not a link",
		"http://me:secret@example.com/a.mp3": "password",
		base + "/to-file":                    "not a link",
		base + "/gone.mp3":                   "404",
		base + "/page":                       "install yt-dlp",
		base + "/song.ogg":                   "only MP3",
		base + "/fake.wav":                   "readable audio",
	} {
		_, _, err := local(t, "").Get(context.Background(), link, t.TempDir(), func(int) {})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", link, err, want)
		}
	}
	small := local(t, "")
	small.maxBytes = 1000
	if _, _, err := small.Get(context.Background(), base+"/typed", t.TempDir(), func(int) {}); !errors.Is(err, errTooBig) {
		t.Errorf("too big: %v", err)
	}
}

func TestLocalNetworkRefused(t *testing.T) {
	// The address counts, also after a redirect or behind a name.
	d := New()
	d.lookPath = func(string) (string, error) { t.Error("yt-dlp used"); return "", exec.ErrNotFound }
	if _, _, err := d.Get(context.Background(), site(t)+"/typed", t.TempDir(), func(int) {}); !errors.Is(err, errLocal) {
		t.Errorf("own computer: %v", err)
	}
	for _, a := range []string{"127.0.0.1", "192.168.1.1", "10.0.0.1", "172.16.0.1", "169.254.169.254", "100.64.0.1",
		"0.0.0.0", "224.0.0.1", "::1", "fe80::1", "fd00::1", "64:ff9b::7f00:1"} {
		if public(netip.MustParseAddr(a)) {
			t.Errorf("%s accepted", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "2606:4700::1111"} {
		if !public(netip.MustParseAddr(a)) {
			t.Errorf("%s refused", a)
		}
	}
}

func TestPage(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	args := filepath.Join(t.TempDir(), "args")
	d := local(t, fmt.Sprintf(`printf '%%s\n' "$@" > '%s'
echo 'JC  42.0%%'
ffmpeg -v error -f lavfi -i anullsrc -t 1 'Été: so nice... .flac'`, args))
	var seen []int
	_, name, err := d.Get(context.Background(), site(t)+"/page", t.TempDir(), func(p int) { seen = append(seen, p) })
	if err != nil || name != "Été so nice.flac" || fmt.Sprint(seen) != "[42]" {
		t.Errorf("name %q, progress %v, %v", name, seen, err)
	}
	got, _ := os.ReadFile(args)
	if !strings.HasSuffix(strings.TrimSpace(string(got)), "/page") || !strings.Contains(string(got), "\n--\n") {
		t.Errorf("the link is not after --: %s", got)
	}
}

func TestPageErrors(t *testing.T) {
	for tool, want := range map[string]string{
		"echo 'ERROR: [x] Private video; please report this' >&2; exit 1": "yt-dlp: [x] Private video",
		"echo 'ERROR: Unsupported URL: http://x' >&2; exit 1":             "yt-dlp: this site is not supported",
		"exit 0": "found no audio",
	} {
		_, _, err := local(t, tool).Get(context.Background(), site(t)+"/page", t.TempDir(), func(int) {})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "report") {
			t.Errorf("%v, want %q", err, want)
		}
	}
}

// A cancel stops yt-dlp and what it started.
func TestCancelPage(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	d := local(t, fmt.Sprintf("echo 'JC 1.0%%'\n(sleep 2; touch '%s') &\nwait", mark))
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	_, _, err := d.Get(ctx, site(t)+"/page", t.TempDir(), func(int) { cancel() })
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	time.Sleep(2200*time.Millisecond - time.Since(start))
	if _, err := os.Stat(mark); err == nil {
		t.Error("its child still ran")
	}
}

func TestCleanName(t *testing.T) {
	for title, want := range map[string]string{
		"So What": "So What", "../../etc/x": "etc x", "": "Track", "...": "Track", "--exec": "exec", "a\x00\nb": "a b",
		"100% Blues": "100 Blues", "Été": "Été", strings.Repeat("é", 100): strings.Repeat("é", 60),
	} {
		if got := CleanName(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}
