package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/audio"
)

func TestBackingFileAdded(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	s, cfg, _ := newSessionServiceRec(t)
	dir := backingDir(t, cfg, "Blues.wav")
	song := filepath.Join(t.TempDir(), "song.wav")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.2", song).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	sound, err := os.ReadFile(song)
	if err != nil {
		t.Fatal(err)
	}

	// The name is only a name, and the other track stays.
	got, err := s.AddBackingtrackFile(context.Background(), strings.NewReader(string(sound)), "../../Blues.WAV")
	if err != nil || got != "Blues_2.wav" {
		t.Fatalf("added as %q, %v", got, err)
	}
	if list := listDir(t, dir); list != "Blues.wav,Blues_2.wav,conf.yaml" {
		t.Errorf("files = %s", list)
	}
	if old, _ := os.ReadFile(filepath.Join(dir, "Blues.wav")); string(old) != "Blues.wav" {
		t.Error("the other track was replaced")
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "Blues_2.wav")); string(now) != string(sound) {
		t.Error("the file was changed")
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("phone gone") }

func TestBackingFileRefused(t *testing.T) {
	s, cfg, rec := newSessionServiceRec(t)
	dir := backingDir(t, cfg)
	add := func(name string) error {
		_, err := s.AddBackingtrackFile(context.Background(), strings.NewReader("not a song"), name)
		return err
	}
	for _, name := range []string{"notes.txt", "song", ""} {
		if add(name) == nil {
			t.Errorf("%q accepted", name)
		}
	}
	if _, err := exec.LookPath("ffprobe"); err == nil && add("song.mp3") == nil {
		t.Error("a text called .mp3 was accepted")
	}
	if _, err := s.AddBackingtrackFile(context.Background(), brokenReader{}, "song.mp3"); err == nil {
		t.Error("half a file was accepted")
	}
	rec.status = audio.StatusRecording
	if err := add("song.mp3"); !errors.Is(err, ErrLinkSession) {
		t.Errorf("while recording: %v", err)
	}
	if all, _ := os.ReadDir(dir); len(all) != 0 {
		t.Errorf("left behind: %v", all)
	}
}
