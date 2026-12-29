package mix

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/util"
)

// tmpMixPrefix starts the name of the temporary directory of a mix.
const tmpMixPrefix = ".mix-"

// staleMixAge is the age after which the temporary directory of a mix is a
// leftover of an interrupted one: no mix lasts that long.
const staleMixAge = time.Hour

type Mixer struct {
	cfg *config.Config
}

func New(cfg *config.Config) *Mixer {
	return &Mixer{cfg: cfg}
}

// encoder is the FFmpeg encoder of an output format: WAV is a container, its
// sound is plain PCM.
func encoder(format string) string {
	if format == "wav" {
		return "pcm_s24le"
	}
	return format
}

func (m *Mixer) Mix(songName string) error {
	name := util.SongName(m.cfg.Output.Directory, songName, ".mkv")
	inputFile := filepath.Join(m.cfg.Output.Directory, name+".mkv")
	outputFile := filepath.Join(m.cfg.Output.Directory, name+"."+m.cfg.Output.Format)

	// Check if input file exists
	if _, err := os.Stat(inputFile); err != nil {
		return fmt.Errorf("input file not found: %s", inputFile)
	}

	// Analyze the input file to determine available streams
	analysis, err := AnalyzeMKVFile(inputFile)
	if err != nil {
		return fmt.Errorf("failed to analyze input file: %w", err)
	}

	// Build FFmpeg filter based on actual file structure
	mixFilter, outputChannels := m.cfg.BuildMixFilterForFile(analysis)
	if mixFilter == "" {
		return fmt.Errorf("no valid mix configuration found for file with %d tracks", len(analysis.Tracks))
	}

	return m.render(inputFile, outputFile, mixFilter, outputChannels)
}

// withOverrides returns a copy of channels with the command line overrides:
// guitarVol on the guitar, backingVol on the backing track, delayMs on all.
func withOverrides(channels []config.Channel, guitarVol, backingVol float64, delayMs int) []config.Channel {
	out := append([]config.Channel(nil), channels...)
	for i, channel := range out {
		if channel.Name == "guitar" && guitarVol > 0 {
			out[i].Volume = guitarVol
		}
		if (channel.Role == "backing" || channel.Name == config.BackingTrackName) && backingVol > 0 {
			out[i].Volume = backingVol
		}
		if delayMs >= 0 {
			out[i].Delay = delayMs
		}
	}
	return out
}

// withVolumes returns a copy of channels with the volumes given by channel name.
// A name the profile does not have is a track recorded with another one: it gets
// a channel of its own.
func withVolumes(channels []config.Channel, volumes map[string]float64) []config.Channel {
	out := append([]config.Channel(nil), channels...)
	for i, channel := range out {
		if vol, exists := volumes[channel.Name]; exists {
			out[i].Volume = vol
		}
	}
	for name, vol := range volumes {
		if !slices.ContainsFunc(channels, func(c config.Channel) bool { return c.Name == name }) {
			out = append(out, config.Channel{Name: name, Volume: vol})
		}
	}
	return out
}

// withChannels returns a mixer with other channels. The configuration is shared
// with the service and the other mixes: it is copied, never modified.
func (m *Mixer) withChannels(channels []config.Channel) *Mixer {
	cfg := *m.cfg
	cfg.Channels = channels
	return New(&cfg)
}

func (m *Mixer) MixWithOptions(songName string, guitarVol, backingVol float64, delayMs int) error {
	return m.withChannels(withOverrides(m.cfg.Channels, guitarVol, backingVol, delayMs)).Mix(songName)
}

// MixWithChannelVolumes creates a mix with custom volume levels for specific channels
func (m *Mixer) MixWithChannelVolumes(songName string, channelVolumes map[string]float64) error {
	slog.Debug("Mixing with custom channel volumes", "song", songName, "volumes", channelVolumes)
	return m.withChannels(withVolumes(m.cfg.Channels, channelVolumes)).Mix(songName)
}

// MixWithChannelAndGlobalVolumes creates a mix with custom volume levels for specific channels and a global volume
func (m *Mixer) MixWithChannelAndGlobalVolumes(songName string, channelVolumes map[string]float64, globalVolume float64) error {
	slog.Debug("Mixing with custom channel volumes and global volume", "song", songName, "volumes", channelVolumes, "global_volume", globalVolume)
	return m.withChannels(withVolumes(m.cfg.Channels, channelVolumes)).mixWithGlobalVolume(songName, globalVolume)
}

// mixWithGlobalVolume performs the actual mixing with global volume control
func (m *Mixer) mixWithGlobalVolume(songName string, globalVolume float64) error {
	name := util.SongName(m.cfg.Output.Directory, songName, ".mkv")

	// Build file paths
	inputFile := filepath.Join(m.cfg.Output.Directory, fmt.Sprintf("%s.mkv", name))
	outputFile := filepath.Join(m.cfg.Output.Directory, fmt.Sprintf("%s.%s", name, m.cfg.Output.Format))

	// Check if input file exists
	if _, err := os.Stat(inputFile); os.IsNotExist(err) {
		return fmt.Errorf("input file not found: %s", inputFile)
	}

	// Analyze the input file to determine available streams
	analysis, err := AnalyzeMKVFile(inputFile)
	if err != nil {
		return fmt.Errorf("failed to analyze input file: %w", err)
	}

	// Build FFmpeg filter with global volume based on actual file structure
	mixFilter, outputChannels := m.cfg.BuildMixFilterForFileWithGlobalVolume(analysis, globalVolume)
	if mixFilter == "" {
		return fmt.Errorf("no valid mix configuration found for file with %d tracks", len(analysis.Tracks))
	}

	return m.render(inputFile, outputFile, mixFilter, outputChannels)
}

// removeStaleMixes removes the temporary directories left in dir by mixes that
// were interrupted (Ctrl-C, crash).
func removeStaleMixes(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), tmpMixPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < staleMixAge {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			slog.Warn("Cannot remove an interrupted mix", "dir", e.Name(), "error", err)
		}
	}
}

// render runs FFmpeg and puts the mix in outputFile once it is complete: the web
// page loads a song as soon as its file is there, and the browser would keep a
// half-written one. The temporary directory is next to the output, so that the
// rename stays on one file system; the recordings are never looked for in there.
func (m *Mixer) render(inputFile, outputFile, mixFilter string, outputChannels int) error {
	removeStaleMixes(filepath.Dir(outputFile))
	tmpDir, err := os.MkdirTemp(filepath.Dir(outputFile), tmpMixPrefix)
	if err != nil {
		return fmt.Errorf("failed to create a temporary directory for the mix: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	tmpFile := filepath.Join(tmpDir, filepath.Base(outputFile))

	cmd := exec.Command("ffmpeg",
		"-i", inputFile,
		"-filter_complex", mixFilter,
		"-ac", fmt.Sprintf("%d", outputChannels),
		"-ar", fmt.Sprintf("%d", m.cfg.Audio.SampleRate),
		"-c:a", encoder(m.cfg.Output.Format),
		"-y", // Overwrite output file
		tmpFile,
	)

	slog.Debug("Running FFmpeg for mixing", "command", strings.Join(cmd.Args, " "))

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("FFmpeg mixing failed: %w\nOutput: %s", err, string(output))
	}

	if err := os.Rename(tmpFile, outputFile); err != nil {
		return fmt.Errorf("failed to save the mix: %w", err)
	}

	slog.Info("Mixed audio file saved to", "file", outputFile)
	return nil
}

// AnalyzeMKVFile extracts track information from an MKV file using ffprobe
func AnalyzeMKVFile(filePath string) (*config.MKVAnalysis, error) {
	// Validate file exists
	if _, err := os.Stat(filePath); err != nil {
		return nil, fmt.Errorf("MKV file not found: %s", filePath)
	}

	// Use ffprobe to extract stream information
	cmd := exec.Command("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		filePath,
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed for %s: %w", filePath, err)
	}

	// Parse ffprobe output
	var probeResult struct {
		Streams []struct {
			Index     int               `json:"index"`
			CodecType string            `json:"codec_type"`
			Channels  int               `json:"channels"`
			Tags      map[string]string `json:"tags"`
		} `json:"streams"`
	}

	if err := json.Unmarshal(output, &probeResult); err != nil {
		return nil, fmt.Errorf("failed to parse ffprobe output for %s: %w", filePath, err)
	}

	// Extract audio tracks only
	var tracks []config.TrackInfo
	for _, stream := range probeResult.Streams {
		if stream.CodecType != "audio" {
			continue
		}

		// Extract title from metadata, fallback to index-based name
		title := fmt.Sprintf("Track %d", stream.Index)
		if streamTitle, exists := stream.Tags["title"]; exists && streamTitle != "" {
			title = streamTitle
		} else if streamTitle, exists := stream.Tags["TITLE"]; exists && streamTitle != "" {
			title = streamTitle
		}

		track := config.TrackInfo{
			Index:    stream.Index,
			Untitled: stream.Tags["title"] == "" && stream.Tags["TITLE"] == "",
			Name:     fmt.Sprintf("track_%d", stream.Index),
			Title:    title,
			Channels: stream.Channels,
		}

		tracks = append(tracks, track)
	}

	filename := filepath.Base(filePath)
	analysis := &config.MKVAnalysis{
		Filename:   filename,
		TrackCount: len(tracks),
		Tracks:     tracks,
	}

	slog.Debug("MKV analysis completed", "filename", filename, "tracks", len(tracks))
	return analysis, nil
}
