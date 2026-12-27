package audio

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// Cancelling while the sources are being checked must not freeze: the check
// needs the lock of the recorder to write what it found.
func TestCancelReadyWhileSourcesAreChecked(t *testing.T) {
	bin := t.TempDir()
	busy := filepath.Join(bin, "busy")
	// pw-link takes a while and finds no port: the session waits for the guitar.
	script := "#!/bin/sh\n: > " + busy + "\nexec /bin/sleep 0.3\n"
	for _, name := range []string{"pw-link", "pw-dump", "pw-jack", "ffmpeg"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	r := NewPipeWireRecorder(&config.Config{
		Output:   config.OutputConfig{Directory: t.TempDir()},
		Channels: []config.Channel{{Name: "guitar", Type: "hardware", AudioMode: "mono", Sources: []string{"card:capture_1"}}},
	}, nil)
	if err := r.StartReady("song"); err != nil {
		t.Fatal(err)
	}
	os.Remove(busy)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(busy); err == nil {
			break // the check has begun
		}
		if time.Now().After(deadline) {
			t.Fatal("the sources are never checked")
		}
	}
	done := make(chan error, 1)
	go func() { done <- r.CancelReady() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CancelReady never returns, and the recorder stays locked")
	}
	if status, session := r.GetStatus(); status != StatusStandby || session != nil {
		t.Errorf("status %s, session %v", status, session)
	}
	// A new session starts, and an old check does not disturb it.
	if err := r.StartReady("other"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if status, session := r.GetStatus(); status != StatusReady || session == nil || session.SongName != "other" {
		t.Errorf("the new session: status %s, session %v", status, session)
	}
	if err := r.CancelReady(); err != nil {
		t.Error(err)
	}
}
