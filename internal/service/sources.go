package service

import (
	"errors"
	"fmt"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
)

// ErrSessionActive refuses a configuration change while a session is READY
// or RECORDING: the recorder works from the configuration it started with.
var ErrSessionActive = errors.New("a recording session is active: stop it before changing the configuration")

// listOutputNodes lists the apps with audio outputs (tests inject).
var listOutputNodes = audio.ListOutputNodes

// BackingSourceStatus is a backing app as the Configuration tab shows it.
type BackingSourceStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Custom   bool   `json:"custom"`
	Verified bool   `json:"verified"`
	Playing  bool   `json:"playing"`
}

// PlayingSource is an app with audio outputs, offered by "Add a source".
type PlayingSource struct {
	NodeID         int    `json:"node_id"`
	Name           string `json:"name"`
	Binary         string `json:"binary"`
	JACK           bool   `json:"jack"`
	Running        bool   `json:"running"`
	SuggestedMatch string `json:"suggested_match"`
	KnownAs        string `json:"known_as"` // id of the source or instrument that already matches it
}

func playing(nodes []audio.OutputNode, match []string) []audio.OutputNode {
	criteria, err := config.ParseCriteria(match)
	if err != nil {
		return nil
	}
	return audio.MatchNodes(nodes, criteria)
}

// ListBackingSources lists every backing app, with whether it plays now.
func (s *JamCaptureService) ListBackingSources() ([]BackingSourceStatus, error) {
	root, err := config.ValidateConfigurationFormat(s.configFile)
	if err != nil {
		return nil, err
	}
	nodes, _ := listOutputNodes()
	var out []BackingSourceStatus
	for _, e := range root.BackingSourceList() {
		st := BackingSourceStatus{ID: e.ID, Name: e.Name, Enabled: e.Enabled, Custom: e.Custom, Verified: e.Verified}
		for _, n := range playing(nodes, e.Match) {
			st.Playing = st.Playing || n.Running
		}
		out = append(out, st)
	}
	return out, nil
}

// ListPlayingSources lists the apps with audio outputs now, with the match
// that would recognise each and what already recognises it.
func (s *JamCaptureService) ListPlayingSources() ([]PlayingSource, error) {
	nodes, err := listOutputNodes()
	if err != nil {
		return nil, err
	}
	root, err := config.ValidateConfigurationFormat(s.configFile)
	if err != nil {
		return nil, err
	}
	knownAs := map[int]string{}
	for _, e := range root.BackingSourceList() {
		for _, n := range playing(nodes, e.Match) {
			if _, ok := knownAs[n.ID]; !ok {
				knownAs[n.ID] = e.ID
			}
		}
	}
	if root.Definitions != nil {
		for _, d := range root.Definitions.Channels {
			for _, n := range playing(nodes, d.Match) {
				if _, ok := knownAs[n.ID]; !ok {
					knownAs[n.ID] = d.ID
				}
			}
		}
	}
	out := make([]PlayingSource, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, PlayingSource{NodeID: n.ID, Name: n.Name, Binary: n.Binary, JACK: n.JACK,
			Running: n.Running, SuggestedMatch: audio.SuggestMatch(n), KnownAs: knownAs[n.ID]})
	}
	return out, nil
}

// SetBackingSourceEnabled ticks or unticks a backing app.
func (s *JamCaptureService) SetBackingSourceEnabled(id string, enabled bool) error {
	return s.writeConfig(func() error { return config.SetBackingSourceEnabled(s.configFile, id, enabled) })
}

// AddSource adds an app: role "backing" adds it to the backing apps, role
// "instrument" adds a channel recorded on its own track, referenced by
// profile unless profile is "".
func (s *JamCaptureService) AddSource(name, role, match, profile string) error {
	id := config.SanitizeID(name)
	if id == "" {
		return fmt.Errorf("a name is required")
	}
	switch role {
	case "backing":
		return s.writeConfig(func() error {
			return config.AddCustomBackingSource(s.configFile, config.BackingSource{ID: id, Name: name, Match: []string{match}})
		})
	case "instrument":
		def := config.ChannelDefinition{ID: id, Name: id, Type: "software", Match: []string{match}, AudioMode: "stereo", Volume: 1}
		return s.writeConfig(func() error { return config.AddInstrumentChannel(s.configFile, def, profile) })
	default:
		return fmt.Errorf("role must be backing or instrument, got %q", role)
	}
}

// writeConfig runs a configuration change outside a session, then reloads
// the current profile so the next recording uses it.
func (s *JamCaptureService) writeConfig(change func() error) error {
	if status, _ := s.getRecorder().GetStatus(); status == audio.StatusReady || status == audio.StatusRecording {
		return ErrSessionActive
	}
	if err := change(); err != nil {
		return err
	}
	return s.LoadProfile(s.GetConfig().Profile)
}
