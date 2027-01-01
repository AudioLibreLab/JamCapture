package cmd

import (
	"bytes"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// serveOutput runs "jamcapture serve" with the given args and returns the
// error and everything it printed.
func serveOutput(t *testing.T, args ...string) (error, string) {
	t.Helper()
	var errOut bytes.Buffer
	printed, err := jamcaptureErr(t, &errOut, append([]string{"serve", "--no-tray"}, args...)...)
	return err, printed + errOut.String()
}

// A first start that cannot configure itself says what to do, without the
// whole command help after it.
func TestFirstStartWithoutAudio(t *testing.T) {
	defer func(f func() ([]string, error)) { listSources = f }(listSources)
	for _, c := range []struct {
		name  string
		ports []string
		err   error
		want  string
	}{
		{"PipeWire not running", nil, errors.New("exit status 255"), "PipeWire is not running"},
	} {
		listSources = func() ([]string, error) { return c.ports, c.err }
		err, printed := serveOutput(t, "--config", filepath.Join(t.TempDir(), "jamcapture.yaml"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
		if strings.Contains(printed, "Usage:") {
			t.Errorf("%s: the command help is printed:\n%s", c.name, printed)
		}
	}
}

// The port is taken by another program: say which one and how to choose another.
func TestServeOnABusyPort(t *testing.T) {
	cfgPath, _ := setup(t)
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	err, printed := serveOutput(t, "--config", cfgPath, "--port", port)
	if err == nil || !strings.Contains(err.Error(), "port "+port+" is already used") || !strings.Contains(err.Error(), "--port") {
		t.Errorf("error %v, want the port and the --port flag", err)
	}
	if strings.Contains(printed, "Usage:") || strings.Contains(printed, "address already in use") {
		t.Errorf("printed:\n%s", printed)
	}
}

// Before the first "jamcapture serve" there is no configuration, or an empty
// file made by hand: the commands say what to run.
func TestCommandsBeforeTheFirstStart(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "jamcapture.yaml")
	empty := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(empty, []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{missing, empty} {
		var errOut bytes.Buffer
		_, err := jamcaptureErr(t, &errOut, "--config", file, "config", "show")
		if err == nil || !strings.Contains(err.Error(), "jamcapture serve") || !strings.Contains(err.Error(), "jamcapture config init") {
			t.Errorf("config show: error %v, want 'jamcapture serve' and 'jamcapture config init'", err)
		}
		printed, err := jamcaptureErr(t, &errOut, "--config", file)
		if err != nil || !strings.Contains(printed+errOut.String(), "Usage:") {
			t.Errorf("jamcapture alone: error %v, printed %q, want the help", err, printed)
		}
	}
}

// Without any audio input, JamCapture is set up to record what the computer
// plays. An input plugged in later is found at the next start, and the
// settings made meanwhile are kept.
func TestFirstStartWithoutAnInput(t *testing.T) {
	defer func(f func() ([]string, error)) { listSources = f }(listSources)
	ports := []string{"alsa_output.pci-0000:playback_FL"}
	listSources = func() ([]string, error) { return ports, nil }
	file := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(file, nil, 0o644); err != nil { // an empty file is no configuration
		t.Fatal(err)
	}
	load := func() *config.Config {
		t.Helper()
		if err := ensureValidConfig(file); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadWithProfile(file, "")
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	for range 2 { // the second start finds nothing new
		if cfg := load(); cfg.Profile != config.ComputerOnlyProfile || cfg.Output.Directory == "" {
			t.Fatalf("profile %q, recordings in %q", cfg.Profile, cfg.Output.Directory)
		}
	}
	if err := config.SetSongName(file, "Blues"); err != nil {
		t.Fatal(err)
	}

	ports = append(ports, "alsa_input.pci-0000:capture_FL", "alsa_input.pci-0000:capture_FR")
	cfg := load()
	recorded := false
	for _, ch := range cfg.Channels {
		recorded = recorded || strings.Contains(strings.Join(ch.Sources, " "), "alsa_input.pci-0000:capture_FL")
	}
	if cfg.Profile != "default" || !recorded {
		t.Errorf("with a microphone: profile %q, channels %+v", cfg.Profile, cfg.Channels)
	}
	if root, err := config.ValidateConfigurationFormat(file); err != nil || root.SongName != "Blues" {
		t.Errorf("song name lost: %+v, %v", root, err)
	}
}
