// Package takes splits one continuous recording into takes, using FFmpeg's
// silencedetect on the backing track to find where each song starts and ends.
package takes

import (
	"fmt"
	"regexp"
	"strconv"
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
