package service

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// minLoop is the shortest passage a loop repeats, in seconds.
const minLoop = 0.05

// maxEnd is past any track, in seconds: refuses infinity, which JSON lacks.
const maxEnd = 1e6

// TrackLoop repeats a passage of a backing track, in seconds of the original
// file. No passage (both 0) stands for the whole track.
type TrackLoop struct {
	Enabled bool    `yaml:"enabled" json:"enabled"`
	Start   float64 `yaml:"start" json:"start"`
	End     float64 `yaml:"end" json:"end"`
}

// TrackSettings is how a backing track is played: the file never changes.
type TrackSettings struct {
	Loop      TrackLoop `yaml:"loop" json:"loop"`
	Speed     int       `yaml:"speed" json:"speed"`         // percent
	Transpose int       `yaml:"transpose" json:"transpose"` // semitones, 0: original key
	Tune      int       `yaml:"tune" json:"tune"`           // cents, on top of Transpose
}

var defaultTrackSettings = TrackSettings{Speed: 100}

func (t TrackSettings) validate() error {
	if t.Speed < 50 || t.Speed > 100 || t.Speed%5 != 0 {
		return fmt.Errorf("invalid speed: %d %%, want 50 to 100 in steps of 5", t.Speed)
	}
	if t.Transpose < -12 || t.Transpose > 12 {
		return fmt.Errorf("invalid key: %d semitones, want -12 to 12", t.Transpose)
	}
	if t.Tune < -50 || t.Tune > 50 {
		return fmt.Errorf("invalid tuning: %d cents, want -50 to 50", t.Tune)
	}
	if t.Loop.Start == 0 && t.Loop.End == 0 {
		return nil
	}
	// Written so that NaN is refused; a hair of tolerance for 5.05 - 5.
	if !(t.Loop.Start >= 0 && t.Loop.End-t.Loop.Start >= minLoop-1e-9 && t.Loop.End < maxEnd) {
		return fmt.Errorf("invalid loop: %g to %g s", t.Loop.Start, t.Loop.End)
	}
	return nil
}

// SetTrackSettings remembers how to play a backing track.
func (s *JamCaptureService) SetTrackSettings(name string, set TrackSettings) error {
	if err := validateSafeFilename(name); err != nil {
		return err
	}
	if err := set.validate(); err != nil {
		return err
	}
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	info, err := os.Stat(filepath.Join(s.getBackingtracksDirectory(), name))
	if err != nil || info.IsDir() || !backingtrackExts[lowerExt(name)] {
		return fmt.Errorf("no backing track named %q", name)
	}
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) { c.Tracks[name] = set })
}

// ForgetTrackSettings drops the settings of a backing track that is gone, so
// that another file of that name starts afresh.
func (s *JamCaptureService) ForgetTrackSettings(name string) error {
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	return s.forgetTrackSettingsLocked(name)
}

func (s *JamCaptureService) forgetTrackSettingsLocked(name string) error {
	config, err := s.readBackingtrackConfig()
	if err != nil {
		return err
	}
	if _, known := config.Tracks[name]; !known {
		return nil
	}
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) { delete(c.Tracks, name) })
}

// renameInBackingtrackConfig follows files that changed name (old: new): the
// current track stays current and keeps its settings. The caller holds
// backingtrackMutex.
func (s *JamCaptureService) renameInBackingtrackConfig(names map[string]string) error {
	config, err := s.readBackingtrackConfig()
	if errors.Is(err, errDamagedConfig) {
		return nil // nothing to follow; set aside by the next change
	}
	if err != nil {
		return err
	}
	_, concerned := names[config.SelectedBackingtrack]
	for name := range config.Tracks {
		_, moved := names[name]
		concerned = concerned || moved
	}
	if !concerned {
		return nil
	}
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		tracks := make(map[string]TrackSettings, len(c.Tracks))
		for name, set := range c.Tracks {
			if _, moved := names[name]; !moved {
				tracks[name] = set
			}
		}
		for from, to := range names {
			if set, known := c.Tracks[from]; known {
				tracks[to] = set
			}
		}
		c.Tracks = tracks
		if to, moved := names[c.SelectedBackingtrack]; moved {
			c.SelectedBackingtrack = to
		}
	})
}

// readBackingtrackConfig reads conf.yaml of the backing tracks folder; a
// missing file is an empty one. The caller holds backingtrackMutex.
func (s *JamCaptureService) readBackingtrackConfig() (*BackingtrackConfig, error) {
	config := &BackingtrackConfig{Tracks: map[string]TrackSettings{}}
	data, err := os.ReadFile(s.getBackingtrackConfigPath())
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read backing track config: %w", err)
	}
	if err := yaml.Unmarshal(data, config); err != nil {
		return nil, fmt.Errorf("%w: %w", errDamagedConfig, err)
	}
	if config.Tracks == nil {
		config.Tracks = map[string]TrackSettings{}
	}
	return config, nil
}

var errDamagedConfig = errors.New("failed to parse backing track config")

// updateBackingtrackConfig changes conf.yaml, keeping all the rest. A damaged
// file is set aside as conf.yaml.broken. The caller holds backingtrackMutex.
func (s *JamCaptureService) updateBackingtrackConfig(change func(*BackingtrackConfig)) error {
	path := s.getBackingtrackConfigPath()
	config, err := s.readBackingtrackConfig()
	if errors.Is(err, errDamagedConfig) {
		slog.Warn("Backing track settings unreadable, set aside", "file", path+".broken", "error", err)
		if err := os.Rename(path, path+".broken"); err != nil {
			return err
		}
		config = &BackingtrackConfig{Tracks: map[string]TrackSettings{}}
	} else if err != nil {
		return err
	}
	change(config)
	config.LastUpdated = time.Now().Format(time.RFC3339)

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}
	if err := writeYAML(path, config); err != nil {
		return fmt.Errorf("failed to write backing track config: %w", err)
	}
	return nil
}

// writeYAML writes a file through a temp one: a full disk must not cost what
// it holds.
func writeYAML(path string, content any) error {
	data, err := yaml.Marshal(content)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	err = os.WriteFile(tmp, data, 0644)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
