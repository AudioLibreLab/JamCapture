package audio

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// patchbay is a fake pw-link: the ports listed in the file "ports".
func patchbay(t *testing.T) (set func(ports string)) {
	t.Helper()
	bin := t.TempDir()
	ports := filepath.Join(bin, "ports")
	for name, text := range map[string]string{
		"pw-link": `case "$1" in -*) /bin/cat ` + ports + `;; *) /bin/grep -qx "$1" ` + ports + `;; esac`,
		"pw-dump": "echo '[]'",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	return func(text string) {
		if err := os.WriteFile(ports, []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The musician must know that the guitar is not recorded, and that it is back.
func TestSaysWhatIsNotConnected(t *testing.T) {
	set := patchbay(t)
	set("card:capture_1\ncard:capture_2")
	r := NewPipeWireRecorder(&config.Config{}, nil)
	r.monitorInterval = 20 * time.Millisecond
	r.status, r.session = StatusRecording, &SessionInfo{SongName: "song"}
	stop := make(chan struct{})
	go r.linkInstruments([]portLink{
		{"guitar", "card:capture_1", "jamcapture_rec:input_1"},
		{"keys", "card:capture_2", "jamcapture_rec:input_2"},
		{"keys", "card:capture_2", "jamcapture_rec:input_3"},
	}, stop)
	waitFor := func(what string, want []string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			_, session := r.GetStatus()
			if len(session.NotConnected)+len(want) == 0 || reflect.DeepEqual(session.NotConnected, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: not connected %v, want %v", what, session.NotConnected, want)
			}
		}
	}
	time.Sleep(200 * time.Millisecond)
	waitFor("all there", nil)
	set("card:capture_1")
	waitFor("keys unplugged", []string{"keys"})
	set("")
	waitFor("the card unplugged", []string{"guitar", "keys"})
	set("card:capture_1\ncard:capture_2")
	waitFor("plugged again", nil)

	// The watch of a take that is over says nothing about the next one.
	close(stop)
	time.Sleep(200 * time.Millisecond)
	set("")
	time.Sleep(300 * time.Millisecond)
	waitFor("after the take", nil)
}

// FFmpeg runs, but its inputs never appear: it would record nothing.
func TestStopsWhenTheSoundCardIsNotReached(t *testing.T) {
	r, broken, _ := recordWith(t, writeSome+`trap 'exit 255' INT; while :; do sleep 0.05; done`, func(r *PipeWireRecorder) { r.portTimeout = 200 * time.Millisecond })
	select {
	case <-broken:
	case <-time.After(5 * time.Second):
		t.Fatal("goes on for nothing")
	}
	if got := r.LastFailure(); !strings.Contains(got, "could not reach the sound card") {
		t.Errorf("says %q", got)
	}
}
