package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig writes a YAML config to a temp file and returns its path.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const v2Base = `
version: 2
active_config: 2i2
definitions:
  channels:
    - id: 2i2_guitar
      name: guitar
      type: hardware
      sources: ["alsa_input.test:capture_FR"]
      volume: 4.0
    - id: 2i2_mic
      name: mic
      type: hardware
      sources: ["alsa_input.test:capture_FL"]
      volume: 3.0
configs:
  2i2:
    auto_mix: true
    channels: [{ref: 2i2_guitar}, {ref: 2i2_mic}]
    output: {format: flac}
`

func TestLoadRefusesConfigWithoutVersion(t *testing.T) {
	path := writeConfig(t, strings.Replace(v2Base, "version: 2\n", "", 1))
	_, err := LoadWithProfile(path, "")
	if err == nil {
		t.Fatal("a config without version must be refused")
	}
	for _, want := range []string{"version 0, want 2", "jamcapture config init"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should contain %q", err, want)
		}
	}
}

func TestLoadAppendsBackingChannel(t *testing.T) {
	cfg, err := LoadWithProfile(writeConfig(t, v2Base), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Channels) != 3 {
		t.Fatalf("channels = %+v, want guitar, mic, backing", cfg.Channels)
	}
	for _, ch := range cfg.Channels[:2] {
		if ch.Role != "instrument" {
			t.Errorf("%s role = %q, want instrument", ch.Name, ch.Role)
		}
	}
	b := cfg.Channels[2]
	if b.Name != BackingTrackName || b.Role != "backing" || b.AudioMode != "stereo" || b.Volume != 0.8 || b.Delay != 0 {
		t.Fatalf("backing channel = %+v", b)
	}
}

func TestLoadBackingOverridesAndOff(t *testing.T) {
	over := strings.Replace(v2Base, "    output: {format: flac}\n", "    output: {format: flac}\n    backing: {delay: 200, volume: 0.5}\n", 1)
	cfg, err := LoadWithProfile(writeConfig(t, over), "")
	if err != nil {
		t.Fatal(err)
	}
	b := cfg.Channels[len(cfg.Channels)-1]
	if b.Name != BackingTrackName || b.Delay != 200 || b.Volume != 0.5 {
		t.Fatalf("backing channel = %+v, want delay 200, volume 0.5", b)
	}

	off := strings.Replace(v2Base, "    output: {format: flac}\n", "    output: {format: flac}\n    backing: {off: true}\n", 1)
	cfg, err = LoadWithProfile(writeConfig(t, off), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range cfg.Channels {
		if ch.Name == BackingTrackName {
			t.Fatal("backing: {off: true} must not add a backing channel")
		}
	}
}

func TestSoftwareChannelWithMatch(t *testing.T) {
	carla := strings.Replace(v2Base, "configs:\n", `    - id: carla
      type: software
      match: ["jack:^Carla$"]
      volume: 1.0
configs:
`, 1)
	carla = strings.Replace(carla, "[{ref: 2i2_guitar}, {ref: 2i2_mic}]", "[{ref: carla}]", 1)
	cfg, err := LoadWithProfile(writeConfig(t, carla), "")
	if err != nil {
		t.Fatal(err)
	}
	ch := cfg.Channels[0]
	if ch.Name != "carla" || ch.Role != "instrument" || ch.AudioMode != "stereo" || len(ch.Match) != 1 {
		t.Fatalf("carla channel = %+v", ch)
	}

	none := strings.Replace(carla, `      match: ["jack:^Carla$"]`+"\n", "", 1)
	if _, err := LoadWithProfile(writeConfig(t, none), ""); err == nil || !strings.Contains(err.Error(), "'sources' or 'match' is required") {
		t.Fatalf("err = %v, want 'sources' or 'match' is required", err)
	}
}

func TestParseCriterion(t *testing.T) {
	for _, ok := range []string{"binary:chrome", "jack:^Carla$", "node:^Google Chrome", "flatpak:com.spotify.Client"} {
		if _, err := ParseCriterion(ok); err != nil {
			t.Errorf("ParseCriterion(%q): %v", ok, err)
		}
	}
	if _, err := ParseCriterion("node:(["); err == nil {
		t.Error("a bad regexp must be refused")
	}
	if _, err := ParseCriterion("foo:bar"); err == nil || !strings.Contains(err.Error(), `unknown match kind "foo"`) {
		t.Errorf("err = %v, want unknown match kind", err)
	}
}

func ids(sources []BackingSource) string {
	var out []string
	for _, s := range sources {
		out = append(out, s.ID)
	}
	return strings.Join(out, ",")
}

func TestEnabledBackingSources(t *testing.T) {
	all := "chrome,chromium,firefox,brave,edge,opera,vlc,spotify,rhythmbox,slowplay,fluidsynth"
	if got := ids((&RootConfig{}).EnabledBackingSources()); got != all {
		t.Fatalf("defaults = %s, want %s", got, all)
	}
	r := &RootConfig{BackingSources: &BackingSourcesConfig{Disabled: []string{"spotify"}}}
	if got := ids(r.EnabledBackingSources()); strings.Contains(got, "spotify") || strings.Count(got, ",") != 9 {
		t.Fatalf("disabled spotify = %s", got)
	}
	r = &RootConfig{BackingSources: &BackingSourcesConfig{
		Disabled: []string{"*"},
		Custom:   []BackingSource{{ID: "jc_backing", Match: []string{"node:^jc_backing$"}}},
	}}
	if got := ids(r.EnabledBackingSources()); got != "jc_backing" {
		t.Fatalf("disabled * + custom = %s, want jc_backing", got)
	}
	r = &RootConfig{BackingSources: &BackingSourcesConfig{
		Custom: []BackingSource{{ID: "chrome", Name: "My Chrome", Match: []string{"node:^Chrome$"}}},
	}}
	got := r.EnabledBackingSources()
	if ids(got) != all || got[0].Name != "My Chrome" {
		t.Fatalf("custom chrome must replace the built-in in place: %+v", got[0])
	}
}

// An instrument can't take the backing track's name, whatever its case and
// even with the backing track off: two MKV tracks would share the title the
// mix and auto takes look for.
func TestInstrumentNamedBackingtrackRejected(t *testing.T) {
	for _, tc := range []struct{ name, extra string }{
		{"backingtrack", ""},
		{"BackingTrack", ""},
		{"backingtrack", "    backing: {off: true}\n"},
	} {
		yaml := strings.Replace(v2Base, "      name: guitar\n", "      name: "+tc.name+"\n", 1)
		yaml = strings.Replace(yaml, "    output: {format: flac}\n", "    output: {format: flac}\n"+tc.extra, 1)
		path := writeConfig(t, yaml)
		if _, err := LoadWithProfile(path, ""); err == nil || !strings.Contains(err.Error(), `"backingtrack" is reserved`) {
			t.Errorf("name %s %q: err = %v, want the backingtrack name reserved", tc.name, tc.extra, err)
		}
	}
}

func TestBackingSourceList(t *testing.T) {
	r := &RootConfig{BackingSources: &BackingSourcesConfig{
		Disabled: []string{"spotify", "myapp"},
		Custom: []BackingSource{
			{ID: "chrome", Name: "My Chrome", Match: []string{"node:^Chrome$"}},
			{ID: "myapp", Name: "My App", Match: []string{"node:^MyApp$"}},
		},
	}}
	list := r.BackingSourceList()
	if len(list) != 12 {
		t.Fatalf("%d entries, want 11 built-ins + myapp", len(list))
	}
	byID := map[string]BackingSourceEntry{}
	for _, e := range list {
		byID[e.ID] = e
	}
	if e := byID["chrome"]; e.Name != "My Chrome" || !e.Custom || !e.Enabled {
		t.Errorf("chrome = %+v, want the custom one, enabled", e)
	}
	if e := byID["spotify"]; e.Enabled || e.Custom {
		t.Errorf("spotify = %+v, want built-in, disabled", e)
	}
	if e := byID["myapp"]; e.Enabled || !e.Custom || list[11].ID != "myapp" {
		t.Errorf("myapp = %+v, want custom, disabled, last", e)
	}
	if e := byID["fluidsynth"]; !e.Verified {
		t.Errorf("fluidsynth should be verified")
	}
}

// A profile named "default" is an ordinary profile: the others inherit
// nothing from it, and a live-matched instrument keeps its match.
func TestDefaultProfileNotInherited(t *testing.T) {
	yaml := v2Base + `  default:
    channels: [{ref: 2i2_guitar}, {ref: carla}]
    output: {format: wav}
  carla:
    channels: [{ref: carla}]
    output: {format: flac}
`
	yaml = strings.Replace(yaml, "configs:\n", `    - id: carla
      name: carla
      type: software
      match: ["jack:^Carla$"]
      volume: 1
configs:
`, 1)
	path := writeConfig(t, yaml)
	cfg, err := LoadWithProfile(path, "carla")
	if err != nil {
		t.Fatalf("profile carla does not load next to a default profile: %v", err)
	}
	var names []string
	for _, ch := range cfg.Channels {
		names = append(names, ch.Name)
		if ch.Name == "carla" && (len(ch.Match) == 0 || ch.Role != "instrument" || len(ch.Sources) > 0) {
			t.Errorf("carla = match %v role %q sources %v, want its live match only", ch.Match, ch.Role, ch.Sources)
		}
	}
	if got := strings.Join(names, ","); got != "carla,"+BackingTrackName {
		t.Errorf("channels = %s, want carla,%s (nothing from default)", got, BackingTrackName)
	}
	if cfg.Output.Format != "flac" {
		t.Errorf("format = %s, want flac", cfg.Output.Format)
	}
}
