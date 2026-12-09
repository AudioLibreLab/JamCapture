package mix

import (
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// --backing-volume changes the backing track only, not a software
// instrument such as Carla.
func TestBackingVolumeOverrideSkipsSoftwareInstruments(t *testing.T) {
	in := []config.Channel{
		{Name: "guitar", Type: "hardware", Role: "instrument", Volume: 4},
		{Name: "carla", Type: "software", Role: "instrument", Volume: 1},
		{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 0.8},
	}
	out := withOverrides(in, 5, 0.3, -1)
	if out[0].Volume != 5 || out[1].Volume != 1 || out[2].Volume != 0.3 {
		t.Fatalf("volumes = %v, %v, %v; want 5, 1, 0.3", out[0].Volume, out[1].Volume, out[2].Volume)
	}
	if in[2].Volume != 0.8 {
		t.Fatal("the profile's channels must not change")
	}
}
