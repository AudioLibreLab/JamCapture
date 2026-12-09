package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
)

const sourcesConfig = `version: 2
active_config: test
definitions:
  channels:
    - {id: guitar, type: hardware, sources: ["hw:capture_1"], volume: 1}
configs:
  test:
    channels: [{ref: guitar}]
    output: {directory: DIR, format: flac}
`

func sourcesService(t *testing.T, nodes []audio.OutputNode) (*JamCaptureService, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "jamcapture.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(sourcesConfig, "DIR", dir, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadWithProfile(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	old := listOutputNodes
	listOutputNodes = func() ([]audio.OutputNode, error) { return nodes, nil }
	t.Cleanup(func() { listOutputNodes = old })
	return New(cfg, path, nil).(*JamCaptureService), path
}

func TestListBackingSourcesPlaying(t *testing.T) {
	svc, _ := sourcesService(t, []audio.OutputNode{
		{ID: 1, Name: "Google Chrome", Binary: "chrome", Running: true, Ports: []string{"a", "b"}},
	})
	if err := svc.SetBackingSourceEnabled("spotify", false); err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListBackingSources()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == "chrome" && (!s.Playing || !s.Enabled || !s.Verified) {
			t.Errorf("chrome = %+v", s)
		}
		if s.ID == "spotify" && s.Enabled {
			t.Errorf("spotify must be disabled")
		}
	}
}

func TestListPlayingSourcesKnownAs(t *testing.T) {
	svc, _ := sourcesService(t, []audio.OutputNode{
		{ID: 1, Name: "Google Chrome", Binary: "chrome", Running: true, Ports: []string{"a", "b"}},
		{ID: 49, Name: "Carla", JACK: true, Binary: "python3", Running: true, Ports: []string{"c"}},
	})
	list, err := svc.ListPlayingSources()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].KnownAs != "chrome" || list[1].KnownAs != "" || list[1].SuggestedMatch != "jack:^Carla$" {
		t.Fatalf("playing = %+v", list)
	}
}

func TestAddSourceInstrumentReloadsProfile(t *testing.T) {
	svc, path := sourcesService(t, nil)
	if err := svc.AddSource("Carla", "instrument", "jack:^Carla$", "test"); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ch := range svc.GetConfig().Channels {
		names = append(names, ch.Name)
	}
	if got := strings.Join(names, ","); got != "guitar,carla,backing" {
		t.Fatalf("channels after reload = %s", got)
	}
	if err := svc.AddSource("Audacious", "backing", "binary:audacious", ""); err != nil {
		t.Fatal(err)
	}
	root, err := config.ValidateConfigurationFormat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(root.EnabledBackingSources()); !strings.HasSuffix(got, "audacious") {
		t.Fatalf("enabled = %s", got)
	}
	if err := svc.AddSource("X", "drums", "binary:x", ""); err == nil {
		t.Fatal("an unknown role must be refused")
	}
}

func ids(sources []config.BackingSource) string {
	var out []string
	for _, s := range sources {
		out = append(out, s.ID)
	}
	return strings.Join(out, ",")
}
