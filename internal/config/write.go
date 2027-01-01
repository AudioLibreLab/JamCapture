package config

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sync"

	"gopkg.in/yaml.v3"
)

// writeMu serializes the writers of the configuration file in this process:
// each one reads, changes and writes the whole file, so two at once would
// lose a change or read the other's half-written file.
var writeMu sync.Mutex

// updateRoot reads file, applies change to its RootConfig and writes it back.
// The result is validated before it is written, so a change never leaves an
// unreadable configuration behind.
func updateRoot(file string, change func(*RootConfig) error) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	root, err := ValidateConfigurationFormat(file)
	if err != nil {
		return err
	}
	if err := change(root); err != nil {
		return err
	}
	data, err := yaml.Marshal(root)
	if err != nil {
		return fmt.Errorf("cannot serialize config: %w", err)
	}
	return replaceConfig(file, data, nil)
}

// replaceConfig replaces the content of file, keeping its permissions, once
// the new one is checked: valid and, unless want is nil, read back as want.
func replaceConfig(file string, data []byte, want *RootConfig) error {
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	tmp := file + ".tmp.yaml" // viper picks the format from the extension
	defer os.Remove(tmp)      // gone already when all went well
	if err := os.WriteFile(tmp, data, info.Mode().Perm()); err != nil {
		return fmt.Errorf("cannot write config: %w", err)
	}
	if err := os.Chmod(tmp, info.Mode().Perm()); err != nil { // umask
		return fmt.Errorf("cannot write config: %w", err)
	}
	root, err := ValidateConfigurationFormat(tmp)
	if err != nil {
		return fmt.Errorf("change refused, the config would be invalid: %w", err)
	}
	if want != nil && !reflect.DeepEqual(root, want) {
		return fmt.Errorf("change refused, it would alter the rest of the config")
	}
	return os.Rename(tmp, file)
}

func isBuiltinBackingSource(id string) bool {
	for _, b := range BuiltinBackingSources() {
		if b.ID == id {
			return true
		}
	}
	return false
}

func knownBackingSource(root *RootConfig, id string) bool {
	for _, b := range BuiltinBackingSources() {
		if b.ID == id {
			return true
		}
	}
	if root.BackingSources != nil {
		for _, c := range root.BackingSources.Custom {
			if c.ID == id {
				return true
			}
		}
	}
	return false
}

// SetBackingSourceEnabled ticks or unticks a backing app (built-in or custom).
func SetBackingSourceEnabled(file, id string, enabled bool) error {
	return updateRoot(file, func(root *RootConfig) error {
		if !knownBackingSource(root, id) {
			return fmt.Errorf("unknown backing source %q", id)
		}
		if root.BackingSources == nil {
			root.BackingSources = &BackingSourcesConfig{}
		}
		bs := root.BackingSources
		if enabled && isBuiltinBackingSource(id) && slices.Contains(bs.Disabled, "*") {
			return fmt.Errorf("cannot enable %s: backing_sources.disabled: [\"*\"] turns off every built-in app; edit it by hand in %s", id, file)
		}
		bs.Disabled = slices.DeleteFunc(bs.Disabled, func(d string) bool { return d == id })
		if !enabled {
			bs.Disabled = append(bs.Disabled, id)
		}
		return nil
	})
}

// AddCustomBackingSource adds an app the built-in list doesn't know.
func AddCustomBackingSource(file string, src BackingSource) error {
	if src.ID == "" || len(src.Match) == 0 {
		return fmt.Errorf("a backing source needs an id and a match")
	}
	if _, err := ParseCriteria(src.Match); err != nil {
		return err
	}
	return updateRoot(file, func(root *RootConfig) error {
		if knownBackingSource(root, src.ID) {
			return fmt.Errorf("backing source %q already exists", src.ID)
		}
		if root.BackingSources == nil {
			root.BackingSources = &BackingSourcesConfig{}
		}
		root.BackingSources.Custom = append(root.BackingSources.Custom, src)
		return nil
	})
}

// AddInstrumentChannel adds a channel definition and, unless profile is "",
// a reference to it at the end of that profile's channels.
func AddInstrumentChannel(file string, def ChannelDefinition, profile string) error {
	if IsReservedChannelName(def.ID) || IsReservedChannelName(def.Name) {
		return fmt.Errorf("%s is reserved for the backing track, choose another name", BackingTrackName)
	}
	return updateRoot(file, func(root *RootConfig) error {
		if root.Definitions == nil {
			root.Definitions = &DefinitionsConfig{}
		}
		for _, d := range root.Definitions.Channels {
			if d.ID == def.ID {
				return fmt.Errorf("channel %q already exists", def.ID)
			}
		}
		if profile != "" {
			p, ok := root.Configs[profile]
			if !ok && profile == ComputerOnlyProfile {
				return fmt.Errorf("this profile records no instrument: choose another profile first")
			}
			if !ok {
				return fmt.Errorf("profile '%s' not found", profile)
			}
			p.Channels = append(p.Channels, ChannelReference{Ref: def.ID})
		}
		root.Definitions.Channels = append(root.Definitions.Channels, def)
		return nil
	})
}

// AddDetectedInputs completes a configuration written when there was no audio
// input with the channels and profiles of detected, and makes its profile the
// active one. The other settings are kept.
func AddDetectedInputs(file string, detected *RootConfig) error {
	return updateRoot(file, func(root *RootConfig) error {
		root.Definitions = detected.Definitions
		if root.Configs == nil {
			root.Configs = map[string]*ConfigProfile{}
		}
		for name, p := range detected.Configs {
			if old := root.Configs[name]; old != nil {
				old.Channels = p.Channels // keeps its backing track settings
			} else {
				root.Configs[name] = p
			}
		}
		root.ActiveConfig = detected.ActiveConfig
		return nil
	})
}

// SetSongName saves the song name suggested on the Record page ("" for none).
func SetSongName(file, name string) error {
	return setRootValue(file, "song_name", name, func(root *RootConfig) { root.SongName = name })
}

// setRootValue saves a text at the top level of the configuration ("" removes
// it); set does the same on a RootConfig. Only its line changes, so the file
// keeps its comments and layout; where that cannot work (value on several
// lines...), the whole file is written.
func setRootValue(file, key, value string, set func(*RootConfig)) error {
	if err := setRootLine(file, key, value, set); err == nil {
		return nil
	}
	return updateRoot(file, func(root *RootConfig) error {
		set(root)
		return nil
	})
}

func setRootLine(file, key, value string, set func(*RootConfig)) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	want, err := ValidateConfigurationFormat(file)
	if err != nil {
		return err
	}
	set(want)
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	line := []byte{}
	if value != "" {
		if line, err = yaml.Marshal(map[string]string{key: value}); err != nil {
			return err
		}
	}
	present := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `[ \t]*:.*\n?`)
	if present.Match(data) {
		data = present.ReplaceAllLiteral(data, line)
	} else {
		if len(data) > 0 && data[len(data)-1] != '\n' {
			data = append(data, '\n')
		}
		data = append(data, line...)
	}
	return replaceConfig(file, data, want)
}
