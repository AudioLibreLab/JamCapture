package audio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ValidatePort, on the ports pw-link lists.
func TestValidatePort(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'Chrome:output_FL\nChrome:output_FL\nChrome-2:output_FL\nsystem:capture_1'\n"
	if err := os.WriteFile(filepath.Join(bin, "pw-link"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for port, want := range map[string]string{
		"system:capture_1":   "",
		"Chrome-2:output_FL": "", // another instance, not a duplicate
		"Chrome:output_FL":   "duplicate sources detected",
		"nonexistent:port":   "not found",
		"disabled":           "",
		"":                   "",
	} {
		err := NewPipeWire().ValidatePort(port)
		if (err == nil) != (want == "") || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", port, err, want)
		}
	}
}
