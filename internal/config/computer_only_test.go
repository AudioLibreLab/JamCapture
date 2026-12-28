package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const twoProfiles = `version: 2
active_config: 2i2
globals: {output: {recordings_directory: /music}}
definitions:
  channels:
    - {id: guitar, type: hardware, sources: ["in:capture_FL"], audiomode: mono, volume: 1}
configs:
  2i2:
    auto_mix: false
    audio: {sample_rate: 44100}
    channels: [{ref: guitar}]
    output: {format: flac}
    backing: {off: true}
`

// Every installation can record only what the computer plays, without a word
// in its configuration file.
func TestComputerOnlyProfile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(file, []byte(twoProfiles), 0o644)
	cfg, err := LoadWithProfile(file, ComputerOnlyProfile)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Channels) != 1 || cfg.Channels[0].Role != "backing" {
		t.Errorf("channels: %+v", cfg.Channels)
	}
	if !cfg.AutoMix || cfg.Audio.SampleRate != 44100 || cfg.Output.Format != "flac" || cfg.Output.Directory != "/music" {
		t.Errorf("not recorded as the other profiles: %+v", cfg)
	}
	root, err := ValidateConfigurationFormat(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(root.ProfileNames(), ","); got != "2i2,"+ComputerOnlyProfile {
		t.Errorf("profiles: %s", got)
	}
	// Chosen, it is remembered, and stays out of the file.
	if err := UpdateActiveConfig(file, ComputerOnlyProfile); err != nil {
		t.Fatal(err)
	}
	if cfg, err = LoadWithProfile(file, ""); err != nil || cfg.Profile != ComputerOnlyProfile {
		t.Fatalf("after a restart: %v, %v", cfg, err)
	}
	err = AddInstrumentChannel(file, ChannelDefinition{ID: "carla", Type: "software", Match: []string{"jack:^Carla$"}, Volume: 1}, ComputerOnlyProfile)
	if err == nil || !strings.Contains(err.Error(), "choose another profile") {
		t.Errorf("an instrument in it: %v", err)
	}
}

// A profile of that name in the file is the musician's own.
func TestComputerOnlyProfileOfTheMusician(t *testing.T) {
	file := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(file, []byte(strings.ReplaceAll(twoProfiles, "2i2", ComputerOnlyProfile)), 0o644)
	cfg, err := LoadWithProfile(file, ComputerOnlyProfile)
	if err != nil || len(cfg.Channels) != 1 || cfg.Channels[0].Name != "guitar" {
		t.Errorf("%+v, %v", cfg, err)
	}
	root, _ := ValidateConfigurationFormat(file)
	if got := root.ProfileNames(); len(got) != 1 {
		t.Errorf("profiles: %v", got)
	}
}
