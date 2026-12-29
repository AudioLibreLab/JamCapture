package service

import (
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

// The pages follow the number of mixes, to list a new one wherever it was asked.
func TestMixCount(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	cfg.Channels = []config.Channel{{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}}}
	testutil.BackingMKV(t, cfg.Output.Directory, testutil.TwoSongs)
	if err := s.Mix("nothing"); err == nil || s.MixCount() != 0 {
		t.Errorf("no such song: %v, %d mixes", err, s.MixCount())
	}
	if err := s.Mix("song"); err != nil {
		t.Fatal(err)
	}
	if err := s.MixWithTrackAndGlobalVolumes("song.mkv", map[string]float64{"guitar": 1}, 1); err != nil {
		t.Fatal(err)
	}
	if got := s.MixCount(); got != 2 {
		t.Errorf("%d mixes, want 2", got)
	}
}
