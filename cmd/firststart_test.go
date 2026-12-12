package cmd

import (
	"bytes"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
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
		{"no audio input", []string{"alsa_output.pci-0000:playback_FL"}, nil, "no audio input found"},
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
