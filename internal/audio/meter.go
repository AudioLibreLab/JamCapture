package audio

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Signal lights: the recording FFmpeg measures each channel's level in a
// side branch of its filter graph and writes it to one text file per channel;
// Go only reads those files. The recorded tracks are not changed.

const (
	// signalThresholdDB is the RMS level above which a channel has signal.
	signalThresholdDB = -50.0
	levelKey          = "lavfi.astats.Overall.RMS_level"
)

// levelFile is the file where channel i's levels are written.
func levelFile(dir string, i int) string {
	return filepath.Join(dir, fmt.Sprintf("level_%d.txt", i))
}

// meterFilters splits each mapped channel stream into a recorded copy
// ([rec<i>]) and a metering branch measuring its RMS level every 100 ms into
// levelFile(dir, i). recLabels replace mapLabels in the -map arguments;
// meterLabels go to a discarded output (nullOutput).
func meterFilters(mapLabels []string, dir string, sampleRate int) (parts, recLabels, meterLabels []string) {
	for i, label := range mapLabels {
		rec := fmt.Sprintf("[rec%d]", i)
		meter := fmt.Sprintf("[meter%d]", i)
		level := fmt.Sprintf("[level%d]", i)
		parts = append(parts,
			fmt.Sprintf("%sasplit=2%s%s", label, rec, meter),
			fmt.Sprintf("%sasetnsamples=n=%d,astats=metadata=1:reset=1,ametadata=mode=print:key=%s:file=%s:direct=1%s",
				meter, sampleRate/10, levelKey, levelFile(dir, i), level))
		recLabels = append(recLabels, rec)
		meterLabels = append(meterLabels, level)
	}
	return parts, recLabels, meterLabels
}

// nullOutput returns the FFmpeg arguments that run the metering branches and
// discard their sound. They do not end in anullsink: FFmpeg 7.1 aborts when a
// graph with one is interrupted.
func nullOutput(meterLabels []string) []string {
	var args []string
	for _, label := range meterLabels {
		args = append(args, "-map", label)
	}
	return append(args, "-f", "null", "-")
}

// lastLevel returns the last RMS level in the text written by ametadata
// ("lavfi.astats.Overall.RMS_level=-23.5"); -inf (silence) parses too.
func lastLevel(text string) (float64, bool) {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		value, found := strings.CutPrefix(strings.TrimSpace(lines[i]), levelKey+"=")
		if !found {
			continue
		}
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

// checkGraph runs filter on a short silent input with inputs channels and
// reports whether FFmpeg accepts it, so a metering branch it can't run never
// stops a recording (tests replace it).
var checkGraph = func(inputs, sampleRate int, filter string, maps []string) error {
	exprs := make([]string, inputs)
	for i := range exprs {
		exprs[i] = "0"
	}
	args := []string{"-v", "error", "-f", "lavfi",
		"-i", fmt.Sprintf("aevalsrc=%s:d=0.2:s=%d", strings.Join(exprs, "|"), sampleRate),
		"-filter_complex", filter}
	args = append(args, nullOutput(maps)...)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// signalWindow is how long a channel stays green after its last loud level.
const signalWindow = time.Second

// levelMeter reads the level files of a recording and tells which channels
// have signal. poll runs in its own goroutine while status handlers call
// signal, hence the lock.
type levelMeter struct {
	dir      string
	channels []string // channel names, in input order (file i = channels[i])

	mu        sync.Mutex
	offset    []int64     // bytes of each file already read
	pending   []string    // incomplete last line of each file
	lastAbove []time.Time // last time each channel was above the threshold
}

func newLevelMeter(dir string, channels []string) *levelMeter {
	n := len(channels)
	return &levelMeter{dir: dir, channels: append([]string(nil), channels...),
		offset: make([]int64, n), pending: make([]string, n), lastAbove: make([]time.Time, n)}
}

// poll reads what FFmpeg appended to each level file since the last poll and
// records now for the channels with a level above the threshold. A file not
// written yet is skipped: its channel stays grey.
func (m *levelMeter) poll(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.channels {
		data, err := readFrom(levelFile(m.dir, i), m.offset[i])
		if err != nil || len(data) == 0 {
			continue
		}
		m.offset[i] += int64(len(data))
		text := m.pending[i] + string(data)
		cut := strings.LastIndexByte(text, '\n')
		m.pending[i] = text[cut+1:]
		for _, line := range strings.Split(text[:cut+1], "\n") {
			if v, ok := lastLevel(line); ok && v > signalThresholdDB {
				m.lastAbove[i] = now
			}
		}
	}
}

// signal returns, per channel name, whether it had signal in the last
// signalWindow.
func (m *levelMeter) signal(now time.Time) map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]bool, len(m.channels))
	for i, name := range m.channels {
		out[name] = !m.lastAbove[i].IsZero() && now.Sub(m.lastAbove[i]) <= signalWindow
	}
	return out
}

func readFrom(path string, offset int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// levelPollInterval is how often the level files are read while recording.
const levelPollInterval = 250 * time.Millisecond

// pollLevels reads the level files until stop is closed.
func pollLevels(m *levelMeter, stop <-chan struct{}) {
	ticker := time.NewTicker(levelPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-ticker.C:
			m.poll(now)
		}
	}
}
