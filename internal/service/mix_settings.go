package service

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// mixSettingsFile, in the recordings folder, keeps the volumes of each mix
// made by hand. Not conf.yaml: the backing tracks can be in the same folder.
const mixSettingsFile = "mixes.yaml"

// MixSettings are the volumes of a mix, as set in the mixer.
type MixSettings struct {
	Tracks map[string]float64 `yaml:"tracks" json:"tracks"` // by track title
	Global float64            `yaml:"global" json:"global"`
}

func (m MixSettings) validate() error {
	for name, v := range m.Tracks {
		if !(v >= 0 && v <= 100) { // written so that NaN is refused
			return fmt.Errorf("invalid volume of %s: %g", name, v)
		}
	}
	if !(m.Global >= 0 && m.Global <= 100) {
		return fmt.Errorf("invalid overall volume: %g", m.Global)
	}
	return nil
}

type mixSettingsConfig struct {
	Mixes map[string]MixSettings `yaml:"mixes"` // by MKV name
}

// SavedMix implements Service.
func (s *JamCaptureService) SavedMix(filename string) *MixSettings {
	s.mixSettingsMu.Lock()
	defer s.mixSettingsMu.Unlock()
	config, err := s.readMixSettings()
	if err != nil {
		slog.Warn("Volumes of the last mix ignored", "file", filename, "error", err)
		return nil
	}
	saved, known := config.Mixes[filename]
	if !known || saved.validate() != nil { // edited by hand
		return nil
	}
	return &saved
}

// saveMix remembers the volumes of a mix just made. The mix is there: a
// failure is only logged.
func (s *JamCaptureService) saveMix(filename string, set MixSettings) {
	err := set.validate()
	if err == nil {
		err = s.updateMixSettings(func(mixes map[string]MixSettings) { mixes[filename] = set })
	}
	if err != nil {
		slog.Warn("Cannot remember the volumes of the mix", "file", filename, "error", err)
	}
}

// moveMixSettings follows MKV files that changed name (old: new), or that are
// gone (old: "").
func (s *JamCaptureService) moveMixSettings(names map[string]string) {
	err := s.updateMixSettings(func(mixes map[string]MixSettings) {
		before := maps.Clone(mixes)
		for from := range names {
			delete(mixes, from)
		}
		for from, to := range names {
			if set, known := before[from]; known && to != "" {
				mixes[to] = set
			}
		}
	})
	if err != nil {
		slog.Warn("Cannot follow the volumes of renamed or deleted mixes", "error", err)
	}
}

func (s *JamCaptureService) mixSettingsPath() string {
	return filepath.Join(s.GetConfig().Output.Directory, mixSettingsFile)
}

func (s *JamCaptureService) readMixSettings() (*mixSettingsConfig, error) {
	config := &mixSettingsConfig{}
	data, err := os.ReadFile(s.mixSettingsPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("failed to read the mix settings: %w", err)
	}
	if err := yaml.Unmarshal(data, config); err != nil {
		return nil, fmt.Errorf("%w: %w", errDamagedConfig, err)
	}
	if config.Mixes == nil {
		config.Mixes = map[string]MixSettings{}
	}
	return config, nil
}

// updateMixSettings changes the file, and drops the recordings removed by
// hand. A damaged file is set aside, as conf.yaml.
func (s *JamCaptureService) updateMixSettings(change func(map[string]MixSettings)) error {
	s.mixSettingsMu.Lock()
	defer s.mixSettingsMu.Unlock()
	path := s.mixSettingsPath()
	config, err := s.readMixSettings()
	if errors.Is(err, errDamagedConfig) {
		slog.Warn("Mix settings unreadable, set aside", "file", path+".broken", "error", err)
		if err := os.Rename(path, path+".broken"); err != nil {
			return err
		}
		config = &mixSettingsConfig{Mixes: map[string]MixSettings{}}
	} else if err != nil {
		return err
	}
	before := maps.Clone(config.Mixes)
	change(config.Mixes)
	for name := range config.Mixes {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), name)); errors.Is(err, os.ErrNotExist) {
			delete(config.Mixes, name)
		}
	}
	if len(before) == 0 && len(config.Mixes) == 0 {
		return nil // no file for nothing
	}
	return writeYAML(path, config)
}
