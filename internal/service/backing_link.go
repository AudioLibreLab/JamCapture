package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/links"
)

// ErrLinkBusy refuses a download while another one, or a session, is running.
var ErrLinkBusy = errors.New("a download is running: wait for its end or cancel it")

// ErrLinkSession is the same during a session: it would disturb the recording.
var ErrLinkSession = errors.New("a recording session is active: stop it before adding a track")

// linkDownloader is links.Downloader, replaced in tests.
type linkDownloader interface {
	Pages() bool
	Get(ctx context.Context, link, dir string, progress func(int)) (file, name string, err error)
}

// BackingLinkStatus is the state of the current or last download.
type BackingLinkStatus struct {
	Running bool   `json:"running"`
	Percent int    `json:"percent"`
	File    string `json:"file"`  // the backing track added, once done
	Error   string `json:"error"` // why it failed
	Pages   bool   `json:"pages"` // links of pages are accepted (yt-dlp is there)
}

// BackingLinkStatus implements Service.
func (s *JamCaptureService) BackingLinkStatus() BackingLinkStatus {
	pages := s.links.Pages()
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	status := s.link
	status.Pages = pages
	return status
}

// AddBackingtrackFromLink implements Service.
func (s *JamCaptureService) AddBackingtrackFromLink(ctx context.Context, link string) error {
	link = strings.TrimSpace(link)
	if err := links.Check(link); err != nil {
		return err
	}
	if status, _ := s.recorder.GetStatus(); status == audio.StatusReady || status == audio.StatusRecording {
		return ErrLinkSession
	}
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	if s.link.Running {
		return ErrLinkBusy
	}
	ctx, s.linkCancel = context.WithCancel(ctx)
	s.linkDone = make(chan struct{})
	s.link = BackingLinkStatus{Running: true}
	go s.runLink(ctx, s.linkCancel, link, s.linkDone)
	return nil
}

func (s *JamCaptureService) runLink(ctx context.Context, cancel context.CancelFunc, link string, done chan struct{}) {
	defer close(done)
	defer cancel()
	file, err := s.downloadBackingtrack(ctx, link)
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	s.link = BackingLinkStatus{File: file}
	switch {
	case errors.Is(err, context.Canceled):
		slog.Info("Download of a backing track cancelled")
	case err != nil:
		slog.Warn("Cannot add a backing track from a link", "error", err)
		s.link.Error = err.Error()
	default:
		slog.Info("Backing track added from a link", "file", file)
	}
}

// CancelBackingLink implements Service.
func (s *JamCaptureService) CancelBackingLink() {
	s.linkMu.Lock()
	cancel, done, running := s.linkCancel, s.linkDone, s.link.Running
	s.linkMu.Unlock()
	if running {
		cancel()
		<-done
	}
}

func (s *JamCaptureService) downloadBackingtrack(ctx context.Context, link string) (string, error) {
	return s.addBackingtrack(ctx, link, func(temp string) (string, string, error) {
		return s.links.Get(ctx, link, temp, func(percent int) {
			s.linkMu.Lock()
			s.link.Percent = percent
			s.linkMu.Unlock()
		})
	})
}

// AddBackingtrackFile implements Service.
func (s *JamCaptureService) AddBackingtrackFile(ctx context.Context, file io.Reader, name string) (string, error) {
	if status, _ := s.recorder.GetStatus(); status == audio.StatusReady || status == audio.StatusRecording {
		return "", ErrLinkSession
	}
	added, err := s.addBackingtrack(ctx, "", func(temp string) (string, string, error) {
		return links.Save(ctx, file, name, temp)
	})
	if err != nil {
		slog.Warn("Cannot add a file to the backing tracks", "error", err)
		return "", err
	}
	slog.Info("File added to the backing tracks", "file", added)
	return added, nil
}

// addBackingtrack adds the file that get writes into a temporary folder; get
// returns it with the name to give it. link is where it comes from, if any.
func (s *JamCaptureService) addBackingtrack(ctx context.Context, link string, get func(temp string) (file, name string, err error)) (string, error) {
	dir := s.getBackingtracksDirectory()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("failed to create backingtracks directory: %w", err)
	}
	// In the same folder, hidden: the file appears in the list once complete.
	temp, err := os.MkdirTemp(dir, ".download-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	file, name, err := get(temp)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return s.placeBackingtrack(file, dir, name, link)
}

// placeBackingtrack moves a file into the backing tracks, never over another,
// and keeps the link it comes from.
func (s *JamCaptureService) placeBackingtrack(file, dir, name, link string) (string, error) {
	if err := validateSafeFilename(name); err != nil {
		return "", err
	}
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		_, err := os.Lstat(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return "", err
		}
		name = fmt.Sprintf("%s_%d%s", base, n, ext)
	}
	if err := os.Rename(file, filepath.Join(dir, name)); err != nil {
		return "", err
	}
	if err := s.setTrackLinkLocked(name, link); err != nil {
		slog.Warn("Cannot keep the link of a backing track", "file", name, "error", err)
	}
	return name, nil
}
