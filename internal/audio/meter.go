package audio

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
// levelFile(dir, i). recLabels replace mapLabels in the -map arguments.
func meterFilters(mapLabels []string, dir string, sampleRate int) (parts []string, recLabels []string) {
	for i, label := range mapLabels {
		rec := fmt.Sprintf("[rec%d]", i)
		meter := fmt.Sprintf("[meter%d]", i)
		parts = append(parts,
			fmt.Sprintf("%sasplit=2%s%s", label, rec, meter),
			fmt.Sprintf("%sasetnsamples=n=%d,astats=metadata=1:reset=1,ametadata=mode=print:key=%s:file=%s:direct=1,anullsink",
				meter, sampleRate/10, levelKey, levelFile(dir, i)))
		recLabels = append(recLabels, rec)
	}
	return parts, recLabels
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
	for _, m := range maps {
		args = append(args, "-map", m)
	}
	args = append(args, "-f", "null", "-")
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
