// Package takes splits one continuous recording into takes, using FFmpeg's
// silencedetect on the backing track to find where each song starts and ends.
package takes

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Detection and cutting parameters.
const (
	NoiseDB    = -40             // silencedetect threshold, in dB
	MinSilence = 5 * time.Second // silence needed to end a take
	PreRoll    = 2 * time.Second // kept before the backing track starts (count-in)
	PostRoll   = 5 * time.Second // kept after the backing track stops (ringing chords)
	MinTake    = 10 * time.Second
)

// Silence is a silent stretch reported by silencedetect, in seconds.
// End < 0 means the silence runs to the end of the file.
type Silence struct {
	Start, End float64
}

// Interval is a take to cut, in seconds.
type Interval struct {
	Start, End float64
}

var (
	durationRe     = regexp.MustCompile(`Duration:\s*(\d+):(\d+):(\d+(?:\.\d+)?)`)
	silenceEventRe = regexp.MustCompile(`silence_(start|end):\s*(-?\d+(?:\.\d+)?)`)
)

// ParseSilenceDetect reads FFmpeg's stderr: the input duration and the
// silence_start / silence_end events of the silencedetect filter.
func ParseSilenceDetect(stderr string) ([]Silence, float64, error) {
	m := durationRe.FindStringSubmatch(stderr)
	if m == nil {
		return nil, 0, fmt.Errorf("no Duration found in ffmpeg output")
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	sec, _ := strconv.ParseFloat(m[3], 64)
	duration := float64(h*3600+min*60) + sec

	var silences []Silence
	open := false
	for _, ev := range silenceEventRe.FindAllStringSubmatch(stderr, -1) {
		v, err := strconv.ParseFloat(ev[2], 64)
		if err != nil {
			return nil, 0, fmt.Errorf("bad silencedetect value %q: %w", ev[2], err)
		}
		switch ev[1] {
		case "start":
			if v < 0 {
				v = 0
			}
			silences = append(silences, Silence{Start: v, End: -1})
			open = true
		case "end":
			if open {
				silences[len(silences)-1].End = v
				open = false
			}
		}
	}
	return silences, duration, nil
}

// ComputeTakes returns the sound stretches between silences, padded with
// PreRoll and PostRoll and clamped to [0, duration]. Stretches shorter than
// MinTake are dropped. Padded takes may overlap.
func ComputeTakes(silences []Silence, duration float64) []Interval {
	const tolerance = 1e-9
	var takes []Interval
	add := func(start, end float64) {
		if end-start+tolerance < MinTake.Seconds() {
			return
		}
		takes = append(takes, Interval{
			Start: max(0, start-PreRoll.Seconds()),
			End:   min(duration, end+PostRoll.Seconds()),
		})
	}

	cursor := 0.0
	for _, s := range silences {
		add(cursor, s.Start)
		if s.End < 0 {
			return takes
		}
		cursor = s.End
	}
	add(cursor, duration)
	return takes
}

// Split detects the takes of inputFile on its backing tracks (MKV audio
// stream indices) and writes them next to it as <base>-takeNN.mkv, copying
// every track. It returns the written paths, or none when fewer than two
// takes are found. The original is removed only once every take is
// written, and only if keepOriginal is false; on any error it is kept.
func Split(inputFile string, backingTracks []int, keepOriginal bool) ([]string, error) {
	if len(backingTracks) == 0 {
		return nil, errors.New("no backing track to detect takes on")
	}

	intervals, err := detect(inputFile, backingTracks)
	if err != nil {
		return nil, err
	}
	if len(intervals) <= 1 {
		slog.Info("Auto takes: fewer than two takes found, keeping the recording", "file", inputFile, "takes", len(intervals))
		return []string{}, nil
	}

	base := strings.TrimSuffix(inputFile, filepath.Ext(inputFile))
	outputs := make([]string, len(intervals))
	for i := range intervals {
		outputs[i] = fmt.Sprintf("%s-take%02d.mkv", base, i+1)
		if _, err := os.Stat(outputs[i]); err == nil {
			return nil, fmt.Errorf("take file already exists: %s", outputs[i])
		}
	}

	for i, iv := range intervals {
		if err := cut(inputFile, outputs[i], iv); err != nil {
			for _, written := range outputs[:i+1] {
				os.Remove(written)
			}
			return nil, err
		}
	}

	if !keepOriginal {
		if err := os.Remove(inputFile); err != nil {
			slog.Warn("Auto takes: could not remove the full recording", "file", inputFile, "error", err)
		}
	}
	slog.Info("Auto takes: recording split", "file", inputFile, "takes", len(outputs), "kept_full", keepOriginal)
	return outputs, nil
}

func detect(inputFile string, backingTracks []int) ([]Interval, error) {
	var inputs strings.Builder
	for _, idx := range backingTracks {
		fmt.Fprintf(&inputs, "[0:a:%d]", idx)
	}
	filter := inputs.String()
	if len(backingTracks) > 1 {
		// normalize=0: a lone playing channel must not be divided by N and
		// fall under the silence threshold
		filter += fmt.Sprintf("amix=inputs=%d:normalize=0,", len(backingTracks))
	}
	filter += fmt.Sprintf("silencedetect=noise=%ddB:d=%g", NoiseDB, MinSilence.Seconds())

	cmd := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", inputFile,
		"-filter_complex", filter, "-f", "null", "-")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("silence detection failed: %w\n%s", err, out)
	}
	silences, duration, err := ParseSilenceDetect(string(out))
	if err != nil {
		return nil, err
	}
	return ComputeTakes(silences, duration), nil
}

func cut(inputFile, outputFile string, iv Interval) error {
	ts := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	// -ss/-to after -i: with -c copy, seeking on the input would snap back
	// to the previous MKV seek point, seconds before the take.
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-i", inputFile, "-ss", ts(iv.Start), "-to", ts(iv.End),
		"-map", "0", "-c", "copy", "-n", outputFile) // -n: never overwrite a file
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("cutting take %s failed: %w\n%s", outputFile, err, out)
	}
	return nil
}
