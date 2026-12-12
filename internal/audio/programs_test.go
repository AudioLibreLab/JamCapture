package audio

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// A program the recording needs is missing: REC refuses at once and names the
// package to install, instead of failing later with a generic error.
func TestStartReadyNamesAMissingProgram(t *testing.T) {
	for program, pkg := range map[string]string{"pw-jack": "pipewire-jack", "ffmpeg": "ffmpeg", "pw-link": "pipewire-bin"} {
		r := NewPipeWireRecorder(&config.Config{Output: config.OutputConfig{Directory: t.TempDir()}}, nil)
		r.lookPath = func(name string) (string, error) {
			if name == program {
				return "", exec.ErrNotFound
			}
			return "/usr/bin/" + name, nil
		}
		err := r.StartReady("Blues")
		if err == nil {
			t.Fatalf("%s missing: StartReady accepted", program)
		}
		for _, want := range []string{program, pkg, "#install"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s missing: error %q does not mention %q", program, err, want)
			}
		}
		if status, _ := r.GetStatus(); status != StatusStandby {
			t.Errorf("%s missing: status %s, want STANDBY", program, status)
		}
	}
}
