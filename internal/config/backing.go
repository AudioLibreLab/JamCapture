package config

import (
	"fmt"
	"regexp"
	"strings"
)

// BackingTrackName is the title of the backing track in every recording.
const BackingTrackName = "backingtrack"

// IsReservedChannelName reports whether an instrument can't use name: it is
// the backing track's title, whatever its case.
func IsReservedChannelName(name string) bool {
	return strings.EqualFold(name, BackingTrackName)
}

// ConfigVersion is the config format this build reads.
const ConfigVersion = 2

// Default settings of the backing track.
const (
	defaultBackingVolume = 0.8
	defaultBackingDelay  = 0
)

// BackingSourcesConfig is the optional backing_sources section: built-in
// apps to leave out ("*" for all of them) and apps the list doesn't know.
type BackingSourcesConfig struct {
	Disabled []string        `mapstructure:"disabled,omitempty" yaml:"disabled,omitempty"`
	Custom   []BackingSource `mapstructure:"custom,omitempty" yaml:"custom,omitempty"`
}

// BackingSource is an app that feeds the backing track when it plays.
type BackingSource struct {
	ID       string   `mapstructure:"id" yaml:"id"`
	Name     string   `mapstructure:"name,omitempty" yaml:"name,omitempty"`
	Match    []string `mapstructure:"match" yaml:"match"`
	Verified bool     `mapstructure:"-" yaml:"-"`
}

// BackingSettings are a profile's settings for the backing track.
type BackingSettings struct {
	Volume *float64 `mapstructure:"volume,omitempty" yaml:"volume,omitempty"`
	Delay  *int     `mapstructure:"delay,omitempty" yaml:"delay,omitempty"`
	Off    bool     `mapstructure:"off,omitempty" yaml:"off,omitempty"`
}

// BuiltinBackingSources returns the apps recorded as backing track by default.
// Verified entries were checked on a real stream; the others are best effort.
func BuiltinBackingSources() []BackingSource {
	return []BackingSource{
		{ID: "chrome", Name: "Chrome", Match: []string{"binary:chrome", "binary:google-chrome", "node:^Google Chrome"}, Verified: true},
		{ID: "chromium", Name: "Chromium", Match: []string{"binary:chromium", "binary:chromium-browser"}}, // not by node name: Electron apps call theirs "Chromium"
		{ID: "firefox", Name: "Firefox", Match: []string{"binary:firefox", "node:^Firefox"}},
		{ID: "brave", Name: "Brave", Match: []string{"binary:brave", "node:^Brave"}},
		{ID: "edge", Name: "Edge", Match: []string{"binary:msedge", "node:^Microsoft Edge"}},
		{ID: "opera", Name: "Opera", Match: []string{"binary:opera", "node:^Opera"}},
		{ID: "vlc", Name: "VLC", Match: []string{"binary:vlc", "flatpak:org.videolan.VLC"}},
		{ID: "spotify", Name: "Spotify", Match: []string{"binary:spotify", "flatpak:com.spotify.Client"}},
		{ID: "rhythmbox", Name: "Rhythmbox", Match: []string{"binary:rhythmbox", "flatpak:org.gnome.Rhythmbox3"}},
		{ID: "slowplay", Name: "SlowPlay", Match: []string{"binary:slowplay"}, Verified: true},
		{ID: "fluidsynth", Name: "FluidSynth (JJazzLab)", Match: []string{"jack:^fluidsynth$"}, Verified: true},
	}
}

// EnabledBackingSources returns the built-in apps not disabled, then the
// custom ones; a custom source with a built-in id replaces it in place.
func (r *RootConfig) EnabledBackingSources() []BackingSource {
	var disabled = map[string]bool{}
	var custom []BackingSource
	if r.BackingSources != nil {
		for _, id := range r.BackingSources.Disabled {
			disabled[id] = true
		}
		custom = r.BackingSources.Custom
	}
	customByID := map[string]BackingSource{}
	for _, c := range custom {
		customByID[c.ID] = c
	}
	var out []BackingSource
	used := map[string]bool{}
	for _, b := range BuiltinBackingSources() {
		if c, ok := customByID[b.ID]; ok {
			used[b.ID] = true
			if !disabled[b.ID] { // "*" is for built-ins: a custom one stays
				out = append(out, c)
			}
			continue
		}
		if disabled["*"] || disabled[b.ID] {
			continue
		}
		out = append(out, b)
	}
	for _, c := range custom {
		if !used[c.ID] && !disabled[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

// BackingSourceEntry is a backing app with its state, for listing.
type BackingSourceEntry struct {
	BackingSource
	Enabled bool // recorded on the backing track when it plays
	Custom  bool // added by the user (or replacing a built-in)
}

// BackingSourceList returns every backing app, enabled or not: the built-in
// ones (a custom one with the same id replaces it), then the custom ones.
func (r *RootConfig) BackingSourceList() []BackingSourceEntry {
	enabled := map[string]bool{}
	for _, s := range r.EnabledBackingSources() {
		enabled[s.ID] = true
	}
	var custom []BackingSource
	if r.BackingSources != nil {
		custom = r.BackingSources.Custom
	}
	customByID := map[string]BackingSource{}
	for _, c := range custom {
		customByID[c.ID] = c
	}
	var out []BackingSourceEntry
	used := map[string]bool{}
	for _, b := range BuiltinBackingSources() {
		e := BackingSourceEntry{BackingSource: b, Enabled: enabled[b.ID]}
		if c, ok := customByID[b.ID]; ok {
			e.BackingSource, e.Custom = c, true
			used[b.ID] = true
		}
		out = append(out, e)
	}
	for _, c := range custom {
		if !used[c.ID] {
			out = append(out, BackingSourceEntry{BackingSource: c, Enabled: enabled[c.ID], Custom: true})
		}
	}
	return out
}

// Criterion is one way to recognise a playing app: binary (exact process
// binary), jack (regexp on a JACK client's node name), node (regexp on any
// node name) or flatpak (exact Flatpak app id).
type Criterion struct {
	Kind    string
	Pattern string
	re      *regexp.Regexp
}

// ParseCriterion parses "kind:pattern".
func ParseCriterion(s string) (Criterion, error) {
	kind, pattern, ok := strings.Cut(s, ":")
	if !ok || pattern == "" {
		return Criterion{}, fmt.Errorf("match %q: want kind:pattern", s)
	}
	c := Criterion{Kind: kind, Pattern: pattern}
	switch kind {
	case "binary", "flatpak":
	case "jack", "node":
		re, err := regexp.Compile(pattern)
		if err != nil {
			return Criterion{}, fmt.Errorf("match %q: %w", s, err)
		}
		c.re = re
	default:
		return Criterion{}, fmt.Errorf("match %q: unknown match kind %q", s, kind)
	}
	return c, nil
}

// ParseCriteria parses a match list.
func ParseCriteria(match []string) ([]Criterion, error) {
	out := make([]Criterion, 0, len(match))
	for _, m := range match {
		c, err := ParseCriterion(m)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// MatchesName reports whether a jack/node criterion's regexp matches name.
func (c Criterion) MatchesName(name string) bool {
	return c.re != nil && c.re.MatchString(name)
}

// backingChannel builds the backing track channel from a profile's settings.
func backingChannel(s *BackingSettings) (Channel, bool) {
	ch := Channel{
		Name:      BackingTrackName,
		AudioMode: "stereo",
		Type:      "software",
		Role:      "backing",
		Volume:    defaultBackingVolume,
		Delay:     defaultBackingDelay,
	}
	if s != nil {
		if s.Off {
			return Channel{}, false
		}
		if s.Volume != nil {
			ch.Volume = *s.Volume
		}
		if s.Delay != nil {
			ch.Delay = *s.Delay
		}
	}
	return ch, true
}
