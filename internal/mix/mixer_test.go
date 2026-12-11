package mix

import (
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

// The guitar plays in the first second and the backing track in the third:
// the level of each one is read in the mix at its own time.
const (
	guitarExpr  = "if(between(t,0,1),0.1*sin(2*PI*440*t),0)"
	backingExpr = "if(between(t,2,3),0.1*sin(2*PI*440*t),0)"
)

func newMixer(t *testing.T) *Mixer {
	t.Helper()
	return New(&config.Config{
		Audio:  config.AudioConfig{SampleRate: 48000},
		Output: config.OutputConfig{Directory: t.TempDir(), Format: "flac"},
		Channels: []config.Channel{
			{Name: "guitar", Type: "hardware", Role: "instrument", AudioMode: "mono", Sources: []string{"in"}, Volume: 1},
			{Name: config.BackingTrackName, Type: "software", Role: "backing", AudioMode: "stereo", Volume: 1},
		},
	})
}

func (m *Mixer) path(name string) string { return filepath.Join(m.cfg.Output.Directory, name) }

func writeSong(t *testing.T, m *Mixer) {
	t.Helper()
	testutil.MKV(t, m.path("song.mkv"), 4, testutil.Track{Title: "guitar", Expr: guitarExpr},
		testutil.Track{Title: config.BackingTrackName, Expr: backingExpr + "|" + backingExpr})
}

// mixed is a decoded mix: stereo samples at 48 kHz.
type mixed []float32

func decode(t *testing.T, file string) mixed {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-v", "error", "-i", file, "-f", "f32le", "-ac", "2", "-ar", "48000", "-").Output()
	if err != nil {
		t.Fatalf("decoding %s: %v", file, err)
	}
	out := make(mixed, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

// peak is the highest level of a side (0 left, 1 right) between two times.
func (s mixed) peak(side int, from, to float64) float64 {
	max := 0.0
	for i := int(from * 48000); i < int(to*48000) && 2*i+side < len(s); i++ {
		max = math.Max(max, math.Abs(float64(s[2*i+side])))
	}
	return max
}

func (s mixed) guitar() float64  { return s.peak(0, 0.2, 0.8) }
func (s mixed) backing() float64 { return s.peak(0, 2.2, 2.8) }

func near(got, want float64) bool { return math.Abs(got-want) <= 0.05*want }

func mustMix(t *testing.T, m *Mixer, err error) mixed {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, m.path("song.flac"))
}

func TestMixVolumes(t *testing.T) {
	m := newMixer(t)
	writeSong(t, m)
	ref := mustMix(t, m, m.Mix("song")) // both at 1
	if ref.guitar() < 0.05 || ref.backing() < 0.05 {
		t.Fatalf("a track is missing: guitar %.3f, backing %.3f", ref.guitar(), ref.backing())
	}

	check := func(name string, got mixed, guitar, backing float64) {
		t.Helper()
		if !near(got.guitar(), guitar*ref.guitar()) || !near(got.backing(), backing*ref.backing()) {
			t.Errorf("%s: guitar x%.2f, backing x%.2f; want x%g, x%g", name,
				got.guitar()/ref.guitar(), got.backing()/ref.backing(), guitar, backing)
		}
	}
	volumes := map[string]float64{"guitar": 3, config.BackingTrackName: 0.5}
	check("custom volumes", mustMix(t, m, m.MixWithChannelVolumes("song", volumes)), 3, 0.5)
	check("global volume", mustMix(t, m, m.MixWithChannelAndGlobalVolumes("song", volumes, 2)), 6, 1)
	check("command line", mustMix(t, m, m.MixWithOptions("song", 2, 0.5, -1)), 2, 0.5)
	check("the profile after custom mixes", mustMix(t, m, m.Mix("song")), 1, 1)

	m.cfg.Channels[0].Volume = 4
	m.cfg.Channels[1].Volume = 0.5
	check("profile volumes", mustMix(t, m, m.Mix("song")), 4, 0.5)
}

// Loud tracks are held under full scale.
func TestMixDoesNotClip(t *testing.T) {
	m := newMixer(t)
	writeSong(t, m)
	got := mustMix(t, m, m.MixWithChannelVolumes("song", map[string]float64{"guitar": 30}))
	// The first milliseconds are the limiter's attack.
	if p := got.peak(0, 0.2, 0.8); p < 0.5 || p > 1 {
		t.Errorf("peak = %.2f, want loud and at most 1", p)
	}
}

func TestMixDelay(t *testing.T) {
	m := newMixer(t)
	m.cfg.Channels[0].Delay = 500
	m.cfg.Channels[1].Delay = 250
	writeSong(t, m)
	got := mustMix(t, m, m.Mix("song"))
	for side, name := range []string{"left", "right"} {
		for _, c := range []struct {
			track string
			start float64
		}{{"guitar", 0.5}, {"backing", 2.25}} {
			before, after := got.peak(side, c.start-0.2, c.start-0.02), got.peak(side, c.start+0.02, c.start+0.2)
			if before > 0.001 || after < 0.05 {
				t.Errorf("%s, %s: level %.3f before %g s and %.3f after, want silence then sound", c.track, name, before, c.start, after)
			}
		}
	}
}

// A mono track is heard on both sides, a stereo one keeps its sides.
func TestMixMonoAndStereo(t *testing.T) {
	m := newMixer(t)
	testutil.MKV(t, m.path("song.mkv"), 4, testutil.Track{Title: "guitar", Expr: guitarExpr},
		testutil.Track{Title: config.BackingTrackName, Expr: backingExpr + "|0"})
	got := mustMix(t, m, m.Mix("song"))
	if l, r := got.peak(0, 0.2, 0.8), got.peak(1, 0.2, 0.8); l < 0.05 || !near(r, l) {
		t.Errorf("mono track: left %.3f, right %.3f; want the same sound", l, r)
	}
	if l, r := got.peak(0, 2.2, 2.8), got.peak(1, 2.2, 2.8); l < 0.05 || r > 0.001 {
		t.Errorf("track on the left only: left %.3f, right %.3f", l, r)
	}
}

// A recording made before a channel was added to the profile has fewer
// tracks: the ones it has are mixed.
func TestMixFileWithFewerTracks(t *testing.T) {
	m := newMixer(t)
	testutil.MKV(t, m.path("song.mkv"), 4, testutil.Track{Title: "guitar", Expr: guitarExpr})
	got := mustMix(t, m, m.Mix("song"))
	if got.guitar() < 0.05 || got.backing() > 0.001 {
		t.Errorf("guitar %.3f, backing %.3f; want the guitar alone", got.guitar(), got.backing())
	}
}

func TestMixOutputFormat(t *testing.T) {
	m := newMixer(t)
	writeSong(t, m)
	for _, format := range []string{"flac", "wav", "mp3"} {
		m.cfg.Output.Format = format
		if err := m.Mix("song"); err != nil {
			t.Errorf("Mix to %s: %v", format, err)
			continue
		}
		if err := m.MixWithChannelAndGlobalVolumes("song", nil, 1.5); err != nil {
			t.Errorf("remix to %s: %v", format, err)
			continue
		}
		if got := decode(t, m.path("song."+format)); got.guitar() < 0.05 || got.backing() < 0.05 {
			t.Errorf("%s: guitar %.3f, backing %.3f; want both", format, got.guitar(), got.backing())
		}
	}
}

func TestMixMissingRecording(t *testing.T) {
	m := newMixer(t)
	if err := os.WriteFile(m.path("song.flac"), []byte("mix"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m.Mix("song") == nil || m.MixWithChannelAndGlobalVolumes("song", nil, 1) == nil {
		t.Error("mixing without the MKV succeeded")
	}
	if _, err := os.Stat(m.path("song.flac")); err != nil {
		t.Error("the mix was removed although its tracks are gone")
	}
}

// The web page lists and loads a song as soon as its file is there, and the
// browser keeps what it loaded: the mix must only appear once complete, and a
// failed one must leave the previous mix alone.
func TestMixAppearsOnlyWhenComplete(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	mixes := map[string]func(m *Mixer) error{
		"mix":           func(m *Mixer) error { return m.Mix("song") },
		"global volume": func(m *Mixer) error { return m.MixWithChannelAndGlobalVolumes("song", nil, 2) },
	}
	for name, mix := range mixes {
		t.Run(name, func(t *testing.T) {
			m := newMixer(t)
			writeSong(t, m)
			const previous = "previous mix"
			if err := os.WriteFile(m.path("song.flac"), []byte(previous), 0o644); err != nil {
				t.Fatal(err)
			}

			// An ffmpeg that shows the song's file while it writes its output.
			bin := t.TempDir()
			seen := filepath.Join(bin, "seen")
			script := "#!/bin/sh\nfor out; do :; done\nprintf partial > \"$out\"\n" +
				"cat '" + m.path("song.flac") + "' > '" + seen + "'\n" +
				"[ -n \"$MIX_FAILS\" ] && exit 1\nexec '" + ffmpeg + "' \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

			t.Setenv("MIX_FAILS", "1")
			if err := mix(m); err == nil {
				t.Error("no error from a failed mix")
			}
			if got, _ := os.ReadFile(m.path("song.flac")); string(got) != previous {
				t.Errorf("after a failed mix the song is %.20q, want the previous mix", got)
			}

			t.Setenv("MIX_FAILS", "")
			if err := mix(m); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(seen); string(got) != previous {
				t.Errorf("during the mix the song is %.20q, want the previous mix", got)
			}
			if got, _ := os.ReadFile(m.path("song.flac")); !strings.HasPrefix(string(got), "fLaC") {
				t.Errorf("after the mix the song is %.20q, want a FLAC file", got)
			}

			entries, err := os.ReadDir(m.cfg.Output.Directory)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Errorf("files left behind: %v", entries)
			}
		})
	}
}

// An interrupted mix leaves its temporary directory: a later mix removes it,
// but not the one of a mix still running.
func TestMixRemovesStaleTemporaryDirectories(t *testing.T) {
	m := newMixer(t)
	writeSong(t, m)
	for _, dir := range []string{".mix-stale", ".mix-running"} {
		if err := os.Mkdir(m.path(dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.path(dir+"/song.flac"), []byte("partial"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * staleMixAge)
	if err := os.Chtimes(m.path(".mix-stale"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := m.Mix("song"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.path(".mix-stale")); !os.IsNotExist(err) {
		t.Errorf("stale directory: %v, want it removed", err)
	}
	if _, err := os.Stat(m.path(".mix-running/song.flac")); err != nil {
		t.Errorf("running mix: %v, want it kept", err)
	}
}

// Mixes share the configuration of the service: custom volumes must never be
// written in it, even for the time of a mix. Run with -race.
func TestCustomMixesLeaveTheConfigurationAlone(t *testing.T) {
	m := newMixer(t)
	writeSong(t, m)
	volumes := map[string]float64{"guitar": 3}
	var wg sync.WaitGroup
	for _, mix := range []func(*Mixer) error{
		func(m *Mixer) error { return m.MixWithChannelVolumes("song", volumes) },
		func(m *Mixer) error { return m.MixWithChannelAndGlobalVolumes("song", volumes, 2) },
		func(m *Mixer) error { return m.MixWithOptions("song", 2, 0.5, 10) },
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := mix(New(m.cfg)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if v := m.cfg.Channels[0].Volume; v != 1 {
		t.Errorf("guitar volume in the configuration = %g, want 1", v)
	}
}
