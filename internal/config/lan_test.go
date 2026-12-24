package config

import (
	"os"
	"path/filepath"
	"testing"
)

func loadLANConfig(t *testing.T, globals string) *Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jamcapture.yaml")
	yaml := namesDefinitions + "      - ref: guitar_input\n" + globals
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadWithProfile(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// The web server stays on this computer unless the config opens it to the network.
func TestLANIsOffUnlessSetInGlobals(t *testing.T) {
	if loadLANConfig(t, "").LAN {
		t.Error("LAN is on without globals.lan")
	}
	if !loadLANConfig(t, "globals:\n  lan: true\n").LAN {
		t.Error("globals.lan: true did not turn LAN on")
	}
}
