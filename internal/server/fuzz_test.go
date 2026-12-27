package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// Whatever file name a request carries, the file endpoints never read or
// delete a file outside the recordings folder. Run longer with
// go test ./internal/server -run '^$' -fuzz FuzzFileNamesStayInRecordings -fuzztime 1m
func FuzzFileNamesStayInRecordings(f *testing.F) {
	for _, seed := range []string{
		"song.flac", "../secret.flac", "..%2Fsecret.flac", "%2e%2e%2fsecret.flac",
		"....//secret.flac", "..\\secret.flac", "/etc/passwd", "sub/../../secret.flac", "",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		base := t.TempDir()
		out := filepath.Join(base, "Recordings")
		if err := os.Mkdir(out, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(base, "secret.flac")
		if err := os.WriteFile(secret, []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "song.flac"), []byte("song"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{Output: config.OutputConfig{Directory: out, Format: "flac"}}
		srv := &Server{service: service.New(cfg, "", nil), cfg: cfg}

		req := httptest.NewRequest(http.MethodGet, "/api/files/stream/x", nil)
		req.URL.Path = "/api/files/stream/" + name
		rr := httptest.NewRecorder()
		srv.handleFileStream(rr, req)
		if strings.Contains(rr.Body.String(), "SECRET") {
			t.Fatalf("stream of %q served a file outside the recordings folder", name)
		}

		req = httptest.NewRequest(http.MethodDelete, "/api/files/delete/x", nil)
		req.URL.Path = "/api/files/delete/" + name
		srv.handleFileDelete(httptest.NewRecorder(), req)
		if _, err := os.Stat(secret); err != nil {
			t.Fatalf("delete of %q removed a file outside the recordings folder", name)
		}
	})
}

// Whatever a request carries, every address answers without a crash, its JSON
// is valid, and nothing outside the JamCapture folders is read or changed.
// Run longer with
// go test ./internal/server -run '^$' -fuzz FuzzEveryAddress -fuzztime 1m
func FuzzEveryAddress(f *testing.F) {
	const form, jsonType = "application/x-www-form-urlencoded", "application/json"
	for _, path := range []string{
		"/", "/config", "/recordings", "/practice", "/about", "/static/jc.css", "/mix", "/status",
		"/config/profiles", "/config/active", "/config/details/studio", "/sources", "/api/files", "/api/recordings",
		"/api/recordings/download?file=song.flac&file=../secret.flac&backing=../secret.flac", "/api/song-name", "/api/files/stream/song.flac",
		"/api/files/download/..%2Fsecret.flac", "/api/config/globals", "/api/latest-recording", "/api/takes-mode",
		"/api/backing-sources", "/api/sources/playing", "/api/recording/song.flac", "/api/get-local-file",
		"/api/backingtrack/track.flac", "/api/backingtracks", "/api/backingtracks/selected",
		"/api/backingtracks/link", "/api/backingtracks/stream/track.flac", "/api/backingtracks/download/track.flac",
		"/api/mix/files", "/api/mix/analyze/song.mkv", "/api/mix/stream/song.flac", "/api/mix/latest-mixed",
	} {
		f.Add(http.MethodGet, path, "", "")
	}
	for _, path := range []string{"/api/files/delete/song.flac", "/api/backingtracks/delete/..%2Fsecret.flac", "/api/config/delete/studio", "/api/backingtracks/link"} {
		f.Add(http.MethodDelete, path, "", "")
	}
	for path, body := range map[string]string{
		"/ready": "song=jam&profile=studio&dated=true&auto_takes=true", "/cancel": "", "/stop": "",
		"/config/select": "profile=studio", "/config/lock": "", "/config/unlock": "",
		"/api/song-name": "name=jam", "/api/takes-mode": "auto_takes=true&keep_full=true",
		"/api/backing-sources/toggle": "id=spotify&enabled=false", "/api/config/globals": "audio_player=vlc",
		"/api/sources/add":    "name=Synth&role=instrument&match=binary:synth&add_to_profile=true",
		"/api/set-local-file": "filename=../secret.flac",
	} {
		f.Add(http.MethodPost, path, form, body)
	}
	for path, body := range map[string]string{
		"/api/recordings/delete": `{"name":"song"}`, "/api/recordings/rename": `{"name":"song","new_name":"../new"}`,
		"/api/backingtracks/trash": `{"name":"track.flac"}`, "/api/config/create": `{"name":"new"}`,
		"/api/config/clone/studio": `{"new_name":"new"}`, "/api/backingtracks/select": `{"name":"track.flac"}`,
		"/api/backingtracks/settings": `{"name":"track.flac","speed":80,"loop":{"enabled":true,"start":1,"end":2}}`,
		"/api/backingtracks/convert":  `{"recording_name":"song.flac"}`,
		"/api/backingtracks/link":     `{"url":"https://example.com/a.flac"}`,
		"/api/mix/render":             `{"filename":"song.mkv","track_volumes":{"guitar":1},"global_volume":1}`,
	} {
		f.Add(http.MethodPost, path, jsonType, body)
	}
	// The same, on the file outside the folders.
	for _, path := range []string{"/api/recordings/delete", "/api/recordings/rename", "/api/backingtracks/trash",
		"/api/backingtracks/select", "/api/backingtracks/settings", "/api/backingtracks/convert", "/api/mix/render"} {
		f.Add(http.MethodPost, path, jsonType,
			`{"name":"../secret.flac","recording_name":"../secret.flac","filename":"../secret.flac","new_name":"new","speed":80}`)
	}
	f.Add(http.MethodPut, "/api/config/update/studio", jsonType, `{}`)
	f.Add(http.MethodPost, "/api/upload-local-file", "multipart/form-data; boundary=x",
		"--x\r\nContent-Disposition: form-data; name=\"audio_file\"; filename=\"../secret.flac\"\r\n\r\ndata\r\n--x--\r\n")

	f.Setenv("PATH", "") // no FFmpeg, PipeWire nor yt-dlp
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.Cleanup(func() { slog.SetDefault(old) })

	f.Fuzz(func(t *testing.T, method, target, contentType, body string) {
		u, err := url.ParseRequestURI(target)
		if err != nil || strings.Contains(target+body, secretText) {
			return
		}
		req, err := http.NewRequest(method, "http://localhost/", strings.NewReader(body))
		if err != nil {
			return // a method no server lets in
		}
		req.URL, req.RequestURI = u, target
		req.Header.Set("Content-Type", contentType)

		base := t.TempDir()
		t.Setenv("TMPDIR", filepath.Join(base, "tmp"))
		srv := newFuzzServer(t, base)
		rr := httptest.NewRecorder()
		func() {
			defer func() {
				// How a handler cuts the connection, on purpose.
				if p := recover(); p != nil && p != http.ErrAbortHandler {
					panic(p)
				}
			}()
			srv.handler().ServeHTTP(rr, req)
		}()
		srv.service.CancelBackingLink() // waits for its end
		srv.service.CancelReady()

		if strings.Contains(rr.Body.String(), secretText) {
			t.Fatalf("%s %q gave a file outside the folders", method, target)
		}
		if data, err := os.ReadFile(filepath.Join(base, "secret.flac")); err != nil || string(data) != secretText {
			t.Fatalf("%s %q changed a file outside the folders: %q, %v", method, target, data, err)
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			switch e.Name() {
			case "Recordings", "BackingTracks", "config", "tmp", "secret.flac":
			default:
				t.Fatalf("%s %q left %q outside the folders", method, target, e.Name())
			}
		}
		if req.Method != http.MethodHead && rr.Header().Get("Content-Type") == jsonType && !json.Valid(rr.Body.Bytes()) {
			t.Fatalf("%s %q: status %d with invalid JSON: %q", method, target, rr.Code, rr.Body.String())
		}
	})
}

// inFolders tells whether the server works in the folders of the test only.
func inFolders(s *Server, base string) bool {
	return s.cfg.Output.Directory == filepath.Join(base, "Recordings") && s.cfg.BackingtracksDir() == filepath.Join(base, "BackingTracks")
}

const secretText = "S3CRET-0utside"

const fuzzConfig = `active_config: studio
definitions:
  channels:
    - id: guitar
      name: guitar
      sources: ["system:capture_1"]
      type: hardware
      volume: 1.0
configs:
  studio:
    channels:
      - ref: guitar
`

func fuzzGlobals(base string) string {
	return "version: 2\nglobals:\n  output:\n    recordings_directory: " + filepath.Join(base, "Recordings") +
		"\n    backingtracks_directory: " + filepath.Join(base, "BackingTracks") + "\n"
}

// newFuzzServer is a server with its folders in base, beside a file that no
// request may reach. Its context is over: it downloads nothing.
func newFuzzServer(t *testing.T, base string) *Server {
	t.Helper()
	recordings, backing := filepath.Join(base, "Recordings"), filepath.Join(base, "BackingTracks")
	configFile := filepath.Join(base, "config", "jamcapture.yaml")
	for file, text := range map[string]string{
		filepath.Join(base, "secret.flac"): secretText, filepath.Join(base, "tmp", "x"): "",
		filepath.Join(recordings, "song.flac"): "song", filepath.Join(recordings, "song.mkv"): "song",
		filepath.Join(backing, "track.flac"): "track",
		configFile:                           fuzzGlobals(base) + fuzzConfig,
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(configFile, "8080")
	if err != nil {
		t.Fatal(err)
	}
	srv.cancel()
	if !inFolders(srv, base) {
		t.Fatal("the folders of the user would be used")
	}
	return srv
}

// A damaged saved file, or one edited by hand, gives an error or is ignored:
// no address crashes or gives invalid JSON. Run longer with
// go test ./internal/server -run '^$' -fuzz FuzzSavedFiles -fuzztime 1m
func FuzzSavedFiles(f *testing.F) {
	const configFile, tracks, mixes = 0, 1, 2
	for _, text := range []string{fuzzConfig, "", "a", strings.Replace(fuzzConfig, "1.0", ".nan", 1),
		strings.Replace(fuzzConfig, "1.0", ".inf", 1), strings.Split(fuzzConfig, "    channels:\n      - ref")[0],
		"definitions:\n  channels: [null]\n",
		fuzzConfig + "backing_sources:\n  custom:\n    - {id: x, name: X, match: [\"binary:x\"]}\n"} {
		f.Add(byte(configFile), text)
	}
	for _, text := range []string{"", "a", "tracks:", "tracks: {track.flac: }",
		"selected_backingtrack: track.flac\ntracks:\n  track.flac:\n    loop: {enabled: true, start: 1, end: 2}\n    speed: 80\n    loops: [{name: Solo, start: 1, end: 2, speed: 60}]\n",
		"tracks: {track.flac: {speed: 80, loop: {start: .nan, end: .inf}}}", "selected_backingtrack: ../secret.flac"} {
		f.Add(byte(tracks), text)
	}
	for _, text := range []string{"", "mixes:", "mixes: {song.mkv: {tracks: {guitar: 1.5}, global: 1}}",
		"mixes: {song.mkv: {tracks: {guitar: .nan}, global: .inf}}"} {
		f.Add(byte(mixes), text)
	}
	f.Setenv("PATH", "")
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.Cleanup(func() { slog.SetDefault(old) })

	f.Fuzz(func(t *testing.T, file byte, text string) {
		base := t.TempDir()
		newFuzzServer(t, base)
		// The folders come first: a second "globals" is refused.
		path, start := filepath.Join(base, "config", "jamcapture.yaml"), fuzzGlobals(base)
		switch file % 3 {
		case tracks:
			path, start = filepath.Join(base, "BackingTracks", "conf.yaml"), ""
		case mixes:
			path, start = filepath.Join(base, "Recordings", "mixes.yaml"), ""
		}
		if err := os.WriteFile(path, []byte(start+text), 0o644); err != nil {
			t.Fatal(err)
		}
		srv, err := New(filepath.Join(base, "config", "jamcapture.yaml"), "8080")
		if err != nil {
			return // refused with an error
		}
		srv.cancel()
		if !inFolders(srv, base) {
			return // "Globals" is the same key: never touch a real folder
		}
		for _, address := range []string{"/status", "/config/profiles", "/config/active", "/config/details/studio",
			"/sources", "/api/files", "/api/recordings", "/api/song-name", "/api/config/globals", "/api/latest-recording",
			"/api/takes-mode", "/api/backing-sources", "/api/sources/playing", "/api/backingtracks",
			"/api/backingtracks/selected", "/api/mix/files", "/api/mix/analyze/song.mkv", "/api/mix/latest-mixed"} {
			req := httptest.NewRequest(http.MethodGet, address, nil)
			req.Host = "localhost"
			rr := httptest.NewRecorder()
			srv.handler().ServeHTTP(rr, req)
			if strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") && !json.Valid(rr.Body.Bytes()) {
				t.Fatalf("%s: status %d with invalid JSON %q", address, rr.Code, rr.Body.String())
			}
		}
	})
}
