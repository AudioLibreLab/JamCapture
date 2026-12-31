package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
)

type fakeLinks struct {
	name    string
	err     error
	started chan struct{} // closed once the download runs; it then waits for release or a cancel
	release chan struct{}
}

func (f *fakeLinks) Pages() bool { return true }

func (f *fakeLinks) Get(ctx context.Context, _, dir string, progress func(int)) (string, string, error) {
	progress(40)
	file := filepath.Join(dir, "part")
	if err := os.WriteFile(file, []byte("new"), 0644); err != nil {
		return "", "", err
	}
	if f.started != nil {
		close(f.started)
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-f.release:
		}
	}
	return file, f.name, f.err
}

func addLink(t *testing.T, s *JamCaptureService) BackingLinkStatus {
	t.Helper()
	if err := s.AddBackingtrackFromLink(context.Background(), " https://example.com/a "); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.linkDone:
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	return s.BackingLinkStatus()
}

func TestBackingLinkAdded(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	dir := backingDir(t, cfg, "Blues.flac")
	s.links = &fakeLinks{name: "Blues.flac"}
	if got := addLink(t, s); got != (BackingLinkStatus{File: "Blues_2.flac", Pages: true}) {
		t.Errorf("status = %+v", got)
	}
	if got := listDir(t, dir); got != "Blues.flac,Blues_2.flac,conf.yaml" {
		t.Errorf("files = %s", got)
	}
	if old, _ := os.ReadFile(filepath.Join(dir, "Blues.flac")); string(old) != "Blues.flac" {
		t.Error("the other track was replaced")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".download-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestBackingLinkFailure(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	dir := backingDir(t, cfg)
	s.links = &fakeLinks{err: errors.New("gone")}
	if got := addLink(t, s); got.Running || got.Error != "gone" || got.File != "" {
		t.Errorf("status = %+v", got)
	}
	if all, _ := os.ReadDir(dir); len(all) != 0 {
		t.Errorf("left behind: %v", all)
	}
}

func TestBackingLinkOneAtATimeAndCancel(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	dir := backingDir(t, cfg)
	slow := &fakeLinks{name: "A.flac", started: make(chan struct{})}
	s.links = slow
	if err := s.AddBackingtrackFromLink(context.Background(), "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	<-slow.started
	if got := s.BackingLinkStatus(); !got.Running || got.Percent != 40 {
		t.Errorf("status = %+v", got)
	}
	if err := s.AddBackingtrackFromLink(context.Background(), "https://example.com/b"); !errors.Is(err, ErrLinkBusy) {
		t.Errorf("second one: %v", err)
	}
	s.CancelBackingLink()
	if got := s.BackingLinkStatus(); got != (BackingLinkStatus{Pages: true}) {
		t.Errorf("after the cancel: %+v", got)
	}
	if all, _ := os.ReadDir(dir); len(all) != 0 {
		t.Errorf("left behind: %v", all)
	}
	s.CancelBackingLink() // nothing to stop
}

func TestBackingLinkRefused(t *testing.T) {
	s, _, rec := newSessionServiceRec(t)
	s.links = &fakeLinks{}
	if err := s.AddBackingtrackFromLink(context.Background(), "file:///etc/passwd"); err == nil {
		t.Error("a file of this computer was accepted")
	}
	rec.status = audio.StatusRecording
	if err := s.AddBackingtrackFromLink(context.Background(), "https://example.com/a"); !errors.Is(err, ErrLinkSession) {
		t.Errorf("while recording: %v", err)
	}
}

// The link stays with the track, whatever the page saves; only a download sets it.
func TestBackingLinkKept(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	dir := backingDir(t, cfg, "Hand.mp3")
	s.links = &fakeLinks{name: "Blues.flac"}
	addLink(t, s)
	link := func(name string) string {
		t.Helper()
		return settingsOf(t, New(cfg, "", nil).(*JamCaptureService), name).Link
	}
	const want = "https://example.com/a"
	if got := link("Blues.flac"); got != want {
		t.Fatalf("after the download: %q", got)
	}
	mustSet(t, s, "Blues.flac", TrackSettings{Speed: 80, Link: "https://example.com/other"})
	mustSet(t, s, "Hand.mp3", TrackSettings{Speed: 80, Link: "https://example.com/other"})
	if got := link("Blues.flac"); got != want {
		t.Errorf("after a change of speed: %q", got)
	}
	if got := link("Hand.mp3"); got != "" {
		t.Errorf("set by a page: %q", got)
	}

	// Deleted, then back.
	if _, err := s.TrashBackingtrack("Blues.flac"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "Blues.flac")
	if got := link("Blues.flac"); got != want {
		t.Errorf("back from the trash: %q", got)
	}
}

// conf.yaml edited by hand: the page must not get a link that runs a script,
// and a wrong speed does not cost the link.
func TestBackingLinkEditedByHand(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	dir := backingDir(t, cfg, "A.mp3", "B.mp3")
	conf := "tracks:\n  A.mp3: {speed: 80, link: 'javascript:alert(1)'}\n  B.mp3: {speed: 7, link: 'https://example.com/b'}\n"
	if err := os.WriteFile(filepath.Join(dir, "conf.yaml"), []byte(conf), 0644); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, s, "A.mp3"); got.Link != "" || got.Speed != 80 {
		t.Errorf("A: %+v", got)
	}
	if got := settingsOf(t, s, "B.mp3"); got.Link != "https://example.com/b" || got.Speed != 100 {
		t.Errorf("B: %+v", got)
	}
}
