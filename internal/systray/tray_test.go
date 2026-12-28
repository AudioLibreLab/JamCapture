//go:build !nosystray

package systray

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/service"
)

// fakeService answers StopSession and notes the mixes; any other call panics.
type fakeService struct {
	service.Service
	res     service.StopResult
	stopErr error
	mixErr  map[string]error
	mixed   []string
	status  service.RecordingStatus
	cancels int
}

func (f *fakeService) GetRecordingStatus() (service.RecordingStatus, *service.RecordingSession) {
	return f.status, nil
}
func (f *fakeService) CancelReady() error { f.cancels++; return nil }

func (f *fakeService) CurrentSongName() string { return f.res.Song }
func (f *fakeService) StopSession() (service.StopResult, error) {
	return f.res, f.stopErr
}
func (f *fakeService) Mix(song string) error {
	f.mixed = append(f.mixed, song)
	return f.mixErr[song]
}

// STOP in the tray mixes what the session wrote: the song or each take. The
// notifications (logged for now) tell what happened.
func TestHandleStop(t *testing.T) {
	for _, c := range []struct {
		name   string
		svc    fakeService
		mixed  string
		notes  []string
		banned string
	}{
		{"plain recording", fakeService{res: service.StopResult{Song: "Blues"}},
			"Blues", []string{"Recording Stopped", "Mix Complete"}, "Failed"},
		{"split into takes", fakeService{res: service.StopResult{Song: "Blues", Takes: []string{"Blues-take01", "Blues-take02"}}},
			"Blues-take01,Blues-take02", []string{"split into 2 takes", "Mix Complete"}, "Failed"},
		{"split failed: the full recording is mixed", fakeService{res: service.StopResult{Song: "Blues", TakesErr: errors.New("no backing track")}},
			"Blues", []string{"Auto Takes Failed", "no backing track", "Mix Complete"}, "Recording Stopped"},
		{"stop failed: nothing to mix", fakeService{res: service.StopResult{Song: "Blues"}, stopErr: errors.New("ffmpeg stuck")},
			"", []string{"Stop Failed", "ffmpeg stuck"}, "Mix Complete"},
		{"mix failed", fakeService{res: service.StopResult{Song: "Blues"}, mixErr: map[string]error{"Blues": errors.New("disk full")}},
			"Blues", []string{"Mix Failed", "disk full"}, "Mix Complete"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var log bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			defer slog.SetDefault(old)

			New(&c.svc, 8080).handleStop()

			if got := strings.Join(c.svc.mixed, ","); got != c.mixed {
				t.Errorf("mixed %q, want %q", got, c.mixed)
			}
			var notes string
			for _, line := range strings.Split(log.String(), "\n") {
				if strings.Contains(line, "msg=Notification") {
					notes += line + "\n"
				}
			}
			for _, want := range c.notes {
				if !strings.Contains(notes, want) {
					t.Errorf("no notification with %q:\n%s", want, notes)
				}
			}
			if strings.Contains(notes, c.banned) {
				t.Errorf("notification %q not expected:\n%s", c.banned, notes)
			}
		})
	}
}

// STOP while an instrument is awaited cancels: there is no take to stop.
func TestHandleStopWhileWaiting(t *testing.T) {
	svc := &fakeService{status: service.StatusReady, res: service.StopResult{Song: "Blues"}}
	(&SystemTray{service: svc}).handleStop()
	if svc.cancels != 1 || len(svc.mixed) != 0 {
		t.Errorf("cancelled %d times, mixed %v", svc.cancels, svc.mixed)
	}
}
