package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGroupRecordingsSongsAndTakes(t *testing.T) {
	at := func(min int) time.Time { return time.Date(2026, 12, 9, 20, min, 0, 0, time.UTC) }
	files := map[string]time.Time{
		"Blues.mkv":                       at(1),
		"Blues.flac":                      at(2),
		"Jam_20261209_195837-take01.mkv":  at(10),
		"Jam_20261209_195837-take01.flac": at(11),
		"Jam_20261209_195837-take02.flac": at(12),
		"Solo_take2.mkv":                  at(5),
		"Old.wav":                         at(0),
		"notes.txt":                       at(30),
	}
	got := GroupRecordings(files)
	js, _ := json.Marshal(got)
	want := `[` +
		`{"name":"Jam_20261209_195837","mixed":"","mkv":"","mod_time":"2026-12-09T20:12:00Z","takes":[` +
		`{"name":"Jam_20261209_195837-take01","mixed":"Jam_20261209_195837-take01.flac","mkv":"Jam_20261209_195837-take01.mkv","mod_time":"2026-12-09T20:11:00Z"},` +
		`{"name":"Jam_20261209_195837-take02","mixed":"Jam_20261209_195837-take02.flac","mkv":"","mod_time":"2026-12-09T20:12:00Z"}]},` +
		`{"name":"Solo_take2","mixed":"","mkv":"Solo_take2.mkv","mod_time":"2026-12-09T20:05:00Z"},` +
		`{"name":"Blues","mixed":"Blues.flac","mkv":"Blues.mkv","mod_time":"2026-12-09T20:02:00Z"},` +
		`{"name":"Old","mixed":"Old.wav","mkv":"","mod_time":"2026-12-09T20:00:00Z"}]`
	if string(js) != want {
		t.Errorf("GroupRecordings =\n%s\nwant\n%s", js, want)
	}
}

func TestListRecordingsReadsOutputDirectory(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Blues.mkv")
	writeFile(t, cfg.Output.Directory, "Blues.flac")
	got, err := jcs.ListRecordings()
	if err != nil || len(got) != 1 || got[0].Name != "Blues" || got[0].Mixed != "Blues.flac" {
		t.Fatalf("ListRecordings = %+v, %v", got, err)
	}
}

func writeFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0644); err != nil {
		t.Fatal(err)
	}
}
