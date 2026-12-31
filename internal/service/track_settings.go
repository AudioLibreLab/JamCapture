package service

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	// Percent, what the whole song comes back to; a loop has its own. 0: 100, and
	// in a request, as it is.
	SongSpeed int `yaml:"song_speed,omitempty" json:"song_speed,omitempty"`
	// Percent, one for the song and all its loops. 0: never set, plays at 100. In a
	// request, 0 leaves it as it is.
	Volume int `yaml:"volume,omitempty" json:"volume,omitempty"`
	// The passages kept under a name. In a request, nil leaves them as they are.
	Loops []SavedLoop `yaml:"loops,omitempty" json:"loops,omitempty"`
	// Where the track was downloaded from. Ignored in a request.
	Link string `yaml:"link,omitempty" json:"link,omitempty"`
}

// SavedLoop is a passage of a backing track the musician comes back to, with
// the speed it is practised at.
type SavedLoop struct {
	Name  string  `yaml:"name" json:"name"`
	Start float64 `yaml:"start" json:"start"`
	End   float64 `yaml:"end" json:"end"`
	Speed int     `yaml:"speed" json:"speed"`
}

const (
	maxSavedLoops = 50
	maxLoopName   = 40 // characters
)

var defaultTrackSettings = TrackSettings{Speed: 100}

func (t TrackSettings) validate() error {
	if err := validateSpeed(t.Speed); err != nil {
		return err
	}
	if t.SongSpeed != 0 {
		if err := validateSpeed(t.SongSpeed); err != nil {
			return err
		}
	}
	if t.Transpose < -12 || t.Transpose > 12 {
		return fmt.Errorf("invalid key: %d semitones, want -12 to 12", t.Transpose)
	}
	if t.Tune < -50 || t.Tune > 50 {
		return fmt.Errorf("invalid tuning: %d cents, want -50 to 50", t.Tune)
	}
	if t.Volume != 0 && (t.Volume < 5 || t.Volume > 200) {
		return fmt.Errorf("invalid volume: %d %%, want 5 to 200", t.Volume)
	}
	if t.Loop.Start != 0 || t.Loop.End != 0 {
		if err := validatePassage(t.Loop.Start, t.Loop.End); err != nil {
			return err
		}
	}
	return validateSavedLoops(t.Loops)
}

func validateSpeed(percent int) error {
	if percent < 50 || percent > 100 || percent%5 != 0 {
		return fmt.Errorf("invalid speed: %d %%, want 50 to 100 in steps of 5", percent)
	}
	return nil
}

func validatePassage(start, end float64) error {
	// Written so that NaN is refused; a hair of tolerance for 5.05 - 5.
	if !(start >= 0 && end-start >= minLoop-1e-9 && end < maxEnd) {
		return fmt.Errorf("invalid loop: %g to %g s", start, end)
	}
	return nil
}

func validateSavedLoops(loops []SavedLoop) error {
	if len(loops) > maxSavedLoops {
		return fmt.Errorf("too many loops: %d, %d at most", len(loops), maxSavedLoops)
	}
	names := map[string]bool{}
	for _, l := range loops {
		if strings.TrimSpace(l.Name) == "" || utf8.RuneCountInString(l.Name) > maxLoopName || strings.ContainsFunc(l.Name, unicode.IsControl) {
			return fmt.Errorf("invalid name of a loop: %q", l.Name)
		}
		if names[l.Name] {
			return fmt.Errorf("two loops are named %q", l.Name)
		}
		names[l.Name] = true
		if err := validatePassage(l.Start, l.End); err != nil {
			return err
		}
		if err := validateSpeed(l.Speed); err != nil {
			return err
		}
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
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		old, _ := c.settingsOf(name)
		set.Link = old.Link // only a download sets it
		if set.Loops == nil && validateSavedLoops(old.Loops) == nil {
			set.Loops = old.Loops
		}
		if old.validate() == nil {
			if set.Volume == 0 {
				set.Volume = old.Volume
			}
			if set.SongSpeed == 0 {
				set.SongSpeed = old.SongSpeed
			}
		}
		c.Tracks[name] = set
		delete(c.Removed, name)
	})
}

// ForgetTrackSettings drops the settings of a backing track deleted for good,
// also those set aside, so that another file of that name starts afresh.
func (s *JamCaptureService) ForgetTrackSettings(name string) error {
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	if err := s.forgetTrackSettingsLocked(name); err != nil {
		return err
	}
	return s.forgetRemovedLocked(map[string]string{name: ""})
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

// setTrackLinkLocked remembers where a backing track was just downloaded from.
// Its other settings are those of a former file of that name only when it was
// deleted in JamCapture (settingsOf), not when it was removed by hand.
func (s *JamCaptureService) setTrackLinkLocked(name, link string) error {
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		set, known := c.Removed[name]
		if !known || set.validate() != nil {
			set = defaultTrackSettings
		}
		set.Link = link
		c.Tracks[name] = set
		delete(c.Removed, name)
	})
}

// setAsideTrackSettingsLocked keeps the settings of a backing track that is
// turned off or deleted: its loops took minutes to place, and it may be a
// wrong click.
func (s *JamCaptureService) setAsideTrackSettingsLocked(name string) error {
	config, err := s.readBackingtrackConfig()
	if err != nil {
		return err
	}
	set, known := config.Tracks[name]
	if !known {
		return nil
	}
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		if c.Removed == nil {
			c.Removed = map[string]TrackSettings{}
		}
		c.Removed[name] = set
		delete(c.Tracks, name)
	})
}

// forgetRemovedLocked drops what was set aside for files that are deleted.
func (s *JamCaptureService) forgetRemovedLocked(files map[string]string) error {
	config, err := s.readBackingtrackConfig()
	if errors.Is(err, errDamagedConfig) {
		return nil // set aside by the next change
	}
	if err != nil {
		return err
	}
	concerned := false
	for name := range files {
		_, known := config.Removed[name]
		concerned = concerned || known
	}
	if !concerned {
		return nil
	}
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		for name := range files {
			delete(c.Removed, name)
		}
	})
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
	for _, tracks := range []map[string]TrackSettings{config.Tracks, config.Removed} {
		for name := range tracks {
			_, moved := names[name]
			concerned = concerned || moved
		}
	}
	if !concerned {
		return nil
	}
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		c.Tracks = renamed(c.Tracks, names)
		c.Removed = renamed(c.Removed, names)
		if to, moved := names[c.SelectedBackingtrack]; moved {
			c.SelectedBackingtrack = to
		}
	})
}

func renamed(tracks map[string]TrackSettings, names map[string]string) map[string]TrackSettings {
	after := make(map[string]TrackSettings, len(tracks))
	for name, set := range tracks {
		if _, moved := names[name]; !moved {
			after[name] = set
		}
	}
	for from, to := range names {
		if set, known := tracks[from]; known {
			after[to] = set
		}
	}
	return after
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
