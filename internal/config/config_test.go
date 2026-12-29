package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpandPath(t *testing.T) {
	// Test tilde expansion
	homeDir, _ := os.UserHomeDir()

	tests := []struct {
		input    string
		expected string
	}{
		{"~/Audio/JamCapture", filepath.Join(homeDir, "Audio", "JamCapture")},
		{"/absolute/path", "/absolute/path"},
		{"relative/path", "relative/path"},
		{"~", "~"}, // Should not expand bare tilde
	}

	for _, test := range tests {
		result := expandPath(test.input)
		if result != test.expected {
			t.Errorf("expandPath(%q) = %q, expected %q", test.input, result, test.expected)
		}
	}
}

// Helper function to check if string contains substring
func containsSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestGlobalsRecordingsDirectory(t *testing.T) {
	// Create a temporary config file with globals section
	configContent := `
version: 2
active_config: test
globals:
    output:
        recordings_directory: /global/recordings
definitions:
    channels:
        - id: guitar
          name: guitar
          sources: ["system:capture_1"]
          type: hardware
          volume: 4.0
          delay: 0
configs:
    test:
        channels:
            - ref: guitar
        output:
            directory: /profile/recordings
            format: flac
`

	// Create temporary file
	tmpfile, err := os.CreateTemp("", "jamcapture_test_*.yaml")
	if err != nil {
		t.Fatalf("Failed to create temporary config file: %v", err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.WriteString(configContent); err != nil {
		t.Fatalf("Failed to write to temporary config file: %v", err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatalf("Failed to close temporary config file: %v", err)
	}

	// Load configuration
	cfg, err := LoadWithProfile(tmpfile.Name(), "test")
	if err != nil {
		t.Fatalf("Failed to load configuration: %v", err)
	}

	// Verify that global recordings directory overrides profile directory
	expectedDir := "/global/recordings"
	if cfg.Output.Directory != expectedDir {
		t.Errorf("Expected directory '%s' from globals, got '%s'", expectedDir, cfg.Output.Directory)
	}

	// Verify other output settings still come from profile
	if cfg.Output.Format != "flac" {
		t.Errorf("Expected format 'flac' from profile, got '%s'", cfg.Output.Format)
	}
}

func TestGlobalsRecordingsDirectoryWithoutProfileDirectory(t *testing.T) {
	// Create a temporary config file with globals section but no profile directory
	configContent := `
version: 2
active_config: test
globals:
    output:
        recordings_directory: /global/recordings
definitions:
    channels:
        - id: guitar
          name: guitar
          sources: ["system:capture_1"]
          type: hardware
          volume: 4.0
          delay: 0
configs:
    test:
        channels:
            - ref: guitar
        output:
            format: wav
`

	// Create temporary file
	tmpfile, err := os.CreateTemp("", "jamcapture_test_*.yaml")
	if err != nil {
		t.Fatalf("Failed to create temporary config file: %v", err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.WriteString(configContent); err != nil {
		t.Fatalf("Failed to write to temporary config file: %v", err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatalf("Failed to close temporary config file: %v", err)
	}

	// Load configuration
	cfg, err := LoadWithProfile(tmpfile.Name(), "test")
	if err != nil {
		t.Fatalf("Failed to load configuration: %v", err)
	}

	// Verify that global recordings directory is used
	expectedDir := "/global/recordings"
	if cfg.Output.Directory != expectedDir {
		t.Errorf("Expected directory '%s' from globals, got '%s'", expectedDir, cfg.Output.Directory)
	}
}

func TestMixFilterIncludesLiveMatchedChannels(t *testing.T) {
	cfg := &Config{Channels: []Channel{
		{Name: "guitar", Sources: []string{"hw:capture_FR"}, Volume: 4, AudioMode: "mono"},
		{Name: "carla", Match: []string{"jack:^Carla$"}, Volume: 1, AudioMode: "stereo"},
		{Name: BackingTrackName, Role: "backing", Volume: 1, AudioMode: "stereo"},
	}}
	analysis := &MKVAnalysis{Tracks: []TrackInfo{
		{Index: 0, Title: "guitar", Channels: 1},
		{Index: 1, Title: "carla", Channels: 2},
		{Index: 2, Title: BackingTrackName, Channels: 2},
	}}
	filter, _ := cfg.BuildMixFilterForFile(analysis)
	for _, want := range []string{"[0:1]", "[0:2]", "amix=inputs=3"} {
		if !strings.Contains(filter, want) {
			t.Errorf("mix filter misses %q: %s", want, filter)
		}
	}
}

// A file whose tracks have no name was not made by JamCapture: they take the
// channels in their order, and one too many is mixed all the same.
func TestMixFilterOfTracksWithoutNames(t *testing.T) {
	cfg := &Config{Channels: []Channel{{Name: "guitar", Sources: []string{"hw:capture_FR"}, Volume: 4, AudioMode: "mono"}}}
	filter, _ := cfg.BuildMixFilterForFile(&MKVAnalysis{Tracks: []TrackInfo{
		{Title: "Track 0", Untitled: true, Channels: 1},
		{Title: "Track 1", Untitled: true, Channels: 1},
	}})
	for _, want := range []string{"[0:0]volume=4.0", "[0:1]volume=1.0", "amix=inputs=2"} {
		if !strings.Contains(filter, want) {
			t.Errorf("mix filter misses %q: %s", want, filter)
		}
	}
}
