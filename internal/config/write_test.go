package config

import (
	"os"
	"strings"
	"sync"
	"testing"
)

func enabledIDs(t *testing.T, path string) string {
	t.Helper()
	root, err := ValidateConfigurationFormat(path)
	if err != nil {
		t.Fatal(err)
	}
	return ids(root.EnabledBackingSources())
}

func TestSetBackingSourceEnabled(t *testing.T) {
	path := writeConfig(t, v2Base)
	if err := SetBackingSourceEnabled(path, "spotify", false); err != nil {
		t.Fatal(err)
	}
	if got := enabledIDs(t, path); strings.Contains(got, "spotify") || !strings.Contains(got, "chrome") {
		t.Fatalf("after disable: %s", got)
	}
	if err := SetBackingSourceEnabled(path, "spotify", true); err != nil {
		t.Fatal(err)
	}
	if got := enabledIDs(t, path); !strings.Contains(got, "spotify") {
		t.Fatalf("after enable: %s", got)
	}
	if err := SetBackingSourceEnabled(path, "nope", false); err == nil {
		t.Fatal("an unknown source must be refused")
	}
	if _, err := LoadWithProfile(path, ""); err != nil {
		t.Fatalf("config no longer loads: %v", err)
	}
}

func TestAddCustomBackingSource(t *testing.T) {
	path := writeConfig(t, v2Base)
	src := BackingSource{ID: "myapp", Name: "My App", Match: []string{"node:^MyApp$"}}
	if err := AddCustomBackingSource(path, src); err != nil {
		t.Fatal(err)
	}
	if got := enabledIDs(t, path); !strings.HasSuffix(got, ",myapp") {
		t.Fatalf("enabled = %s, want myapp last", got)
	}
	if err := AddCustomBackingSource(path, src); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want already exists", err)
	}
	if err := AddCustomBackingSource(path, BackingSource{ID: "chrome", Match: []string{"binary:chrome"}}); err == nil {
		t.Fatal("a built-in id must be refused")
	}
	if err := AddCustomBackingSource(path, BackingSource{ID: "bad", Match: []string{"foo:bar"}}); err == nil {
		t.Fatal("a bad match must be refused")
	}
}

func TestAddInstrumentChannelToProfile(t *testing.T) {
	path := writeConfig(t, v2Base)
	def := ChannelDefinition{ID: "carla", Type: "software", Match: []string{"jack:^Carla$"}, AudioMode: "stereo", Volume: 1}
	if err := AddInstrumentChannel(path, def, "2i2"); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadWithProfile(path, "2i2")
	if err != nil {
		t.Fatalf("config no longer loads: %v", err)
	}
	var names []string
	for _, ch := range cfg.Channels {
		names = append(names, ch.Name)
	}
	if got := strings.Join(names, ","); got != "guitar,mic,carla,backingtrack" {
		t.Fatalf("channels = %s", got)
	}
	if err := AddInstrumentChannel(path, def, ""); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want already exists", err)
	}
	other := def
	other.ID = "carla2"
	if err := AddInstrumentChannel(path, other, "nope"); err == nil || !strings.Contains(err.Error(), "profile 'nope' not found") {
		t.Fatalf("err = %v, want profile not found", err)
	}
}

// Concurrent changes (quick clicks on several checkboxes) must all be kept:
// each one reads, changes and writes the file without losing the others.
func TestConcurrentConfigWritesAllKept(t *testing.T) {
	path := writeConfig(t, v2Base)
	apps := []string{"spotify", "vlc", "firefox", "brave", "edge", "opera", "rhythmbox", "chromium"}
	var wg sync.WaitGroup
	errs := make(chan error, len(apps)+1)
	for _, app := range apps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- SetBackingSourceEnabled(path, app, false)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		errs <- UpdateGlobalAudioPlayer(path, "vlc")
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent write failed: %v", err)
		}
	}
	got := enabledIDs(t, path)
	for _, app := range apps {
		if strings.Contains(","+got+",", ","+app+",") {
			t.Fatalf("%s still enabled, a concurrent change was lost: %s", app, got)
		}
	}
}

// Adding an instrument named like the backing track is refused before
// anything is written: the profile must keep loading.
func TestAddInstrumentNamedBackingtrackRefused(t *testing.T) {
	path := writeConfig(t, v2Base)
	def := ChannelDefinition{ID: "backingtrack", Name: "BackingTrack", Type: "software", Match: []string{"jack:^Carla$"}, AudioMode: "stereo", Volume: 1}
	err := AddInstrumentChannel(path, def, "2i2")
	if err == nil || !strings.Contains(err.Error(), "backingtrack is reserved for the backing track, choose another name") {
		t.Fatalf("err = %v, want the reserved name refused", err)
	}
	if _, err := LoadWithProfile(path, "2i2"); err != nil {
		t.Fatalf("config no longer loads: %v", err)
	}
}

// With disabled: ["*"], enabling a built-in app can't just drop its id: the
// change is refused with what to edit by hand, instead of a false success.
func TestEnableBuiltinUnderWildcardRefused(t *testing.T) {
	path := writeConfig(t, v2Base+"backing_sources:\n  disabled: [\"*\"]\n")
	err := SetBackingSourceEnabled(path, "chrome", true)
	if err == nil || !strings.Contains(err.Error(), `disabled: ["*"]`) {
		t.Fatalf("err = %v, want a refusal explaining the wildcard", err)
	}
	if got := enabledIDs(t, path); got != "" {
		t.Fatalf("enabled = %q, want none (file unchanged)", got)
	}
	// Disabling under the wildcard stays a no-op success
	if err := SetBackingSourceEnabled(path, "chrome", false); err != nil {
		t.Fatalf("disable under wildcard: %v", err)
	}
}

func TestSetSongName(t *testing.T) {
	path := writeConfig(t, v2Base)
	for _, name := range []string{"Blues in A", ""} {
		if err := SetSongName(path, name); err != nil {
			t.Fatal(err)
		}
		root, err := ValidateConfigurationFormat(path)
		if err != nil {
			t.Fatal(err)
		}
		if root.SongName != name {
			t.Errorf("song_name = %q, want %q", root.SongName, name)
		}
	}
	// The other writers keep it.
	if err := SetSongName(path, "Blues"); err != nil {
		t.Fatal(err)
	}
	if err := SetBackingSourceEnabled(path, "spotify", false); err != nil {
		t.Fatal(err)
	}
	root, err := ValidateConfigurationFormat(path)
	if err != nil || root.SongName != "Blues" {
		t.Errorf("song_name after another change = %q, %v; want Blues", root.SongName, err)
	}
}

// The name is saved each time the musician types one: the rest of the file,
// hand-written comments included, must not move.
func TestSetSongNameKeepsTheFile(t *testing.T) {
	content := "# my own notes\n" + strings.TrimSuffix(v2Base, "\n") // no newline at the end
	path := writeConfig(t, content)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, want string }{
		{"Blues in A", content + "\nsong_name: Blues in A\n"},
		{"123", content + "\nsong_name: \"123\"\n"},
		{"", content + "\n"},
	} {
		if err := SetSongName(path, c.name); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Errorf("after %q the file is\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v; want 0600", info.Mode(), err)
	}
}

// Files where a line cannot simply be replaced or added are still saved.
func TestSetSongNameUnusualFile(t *testing.T) {
	for _, content := range []string{
		v2Base + "\nsong_name: Old\n  Name\n", // value on two lines
		v2Base + "\n...\n",                    // end of document mark
	} {
		path := writeConfig(t, content)
		if err := SetSongName(path, "Blues"); err != nil {
			t.Fatal(err)
		}
		root, err := ValidateConfigurationFormat(path)
		if err != nil || root.SongName != "Blues" || len(root.Configs) == 0 {
			t.Errorf("saved %+v, %v; want Blues and the profiles", root, err)
		}
	}
}
