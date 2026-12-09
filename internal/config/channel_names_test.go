package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Channel naming rules, end to end through a YAML file (replaces the former
// tests/simple-config-test.sh and tests/config-validation-e2e.sh).

const namesDefinitions = `version: 2
active_config: test
definitions:
  channels:
    - id: guitar_input
      type: hardware
      sources: ["system:capture_1"]
      audiomode: mono
      volume: 2.0
      delay: 0
    - id: app
      type: software
      sources: ["app:output_FL", "app:output_FR"]
      audiomode: stereo
      volume: 1.0
      delay: 0
configs:
  test:
    backing: {off: true}
    output:
      directory: /tmp
    channels:
`

func loadNamesConfig(t *testing.T, channels string) ([]Channel, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(path, []byte(namesDefinitions+channels), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadWithProfile(path, "test")
	if err != nil {
		return nil, err
	}
	return cfg.Channels, nil
}

func channelNames(chs []Channel) string {
	names := make([]string, len(chs))
	for i, ch := range chs {
		names[i] = ch.Name
	}
	return strings.Join(names, ",")
}

func TestChannelNameFallsBackToID(t *testing.T) {
	chs, err := loadNamesConfig(t, "      - ref: guitar_input\n      - ref: app\n")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := channelNames(chs); got != "guitar_input,app" {
		t.Fatalf("names = %s, want guitar_input,app", got)
	}
}

func TestChannelNameOverride(t *testing.T) {
	chs, err := loadNamesConfig(t, "      - ref: guitar_input\n        name: guitar\n")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := channelNames(chs); got != "guitar" {
		t.Fatalf("names = %s, want guitar", got)
	}
}

func TestDuplicateChannelNamesRejected(t *testing.T) {
	_, err := loadNamesConfig(t, "      - ref: guitar_input\n        name: same\n      - ref: app\n        name: same\n")
	if err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("err = %v, want a duplicate name error", err)
	}
}

func TestChannelReuseWithDifferentNames(t *testing.T) {
	chs, err := loadNamesConfig(t,
		"      - ref: guitar_input\n        name: lead\n        volume: 3.0\n"+
			"      - ref: guitar_input\n        name: rhythm\n        delay: 100\n")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := channelNames(chs); got != "lead,rhythm" {
		t.Fatalf("names = %s, want lead,rhythm", got)
	}
	if chs[0].Volume != 3.0 || chs[1].Delay != 100 {
		t.Fatalf("overrides not applied: %+v", chs)
	}
}
