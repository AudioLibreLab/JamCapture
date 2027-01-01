package config

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var trailingDigits = regexp.MustCompile(`(\d+)$`)

// NamedPort is a hardware port group paired with an optional device description from pw-dump.
type NamedPort struct {
	Ports      []string // port name(s): 1 = mono, 2 = stereo
	DeviceName string   // node.description from pw-dump; "" = fall back to hw_input_N
}

// SanitizeID converts a string to a lowercase underscore-separated slug suitable for use as an ID.
func SanitizeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	parts := strings.FieldsFunc(b.String(), func(r rune) bool { return r == '_' })
	return strings.Join(parts, "_")
}

// stereoRightPort returns the right-channel port suffix for a stereo pair.
// If suffix2 is non-empty it is used directly; otherwise the last digit
// group in suffix is incremented (e.g. "capture_AUX16" → "capture_AUX17").
func stereoRightPort(suffix, suffix2 string) string {
	if suffix2 != "" {
		return suffix2
	}
	return trailingDigits.ReplaceAllStringFunc(suffix, func(s string) string {
		n, _ := strconv.Atoi(s)
		return strconv.Itoa(n + 1)
	})
}

// IdentifyDevices matches hwInputs against KnownDevices.
// Recognised ports are collected into DetectedDevice structs; the rest go into unmatched.
func IdentifyDevices(hwInputs [][]string) (devices []DetectedDevice, unmatched [][]string) {
	consumed := make([]bool, len(hwInputs))

	for di := range KnownDevices {
		tmpl := &KnownDevices[di]
		var dev *DetectedDevice

		for i, group := range hwInputs {
			if consumed[i] {
				continue
			}
			for _, port := range group {
				if !strings.Contains(port, tmpl.Fingerprint) {
					continue
				}
				if dev == nil {
					prefix := port[:strings.LastIndex(port, ":")]
					dev = &DetectedDevice{
						Template:    tmpl,
						PortPrefix:  prefix,
						ActualPorts: make(map[string]bool),
					}
				}
				suffix := port[strings.LastIndex(port, ":")+1:]
				dev.ActualPorts[suffix] = true
				consumed[i] = true
				break
			}
		}

		if dev != nil {
			devices = append(devices, *dev)
		}
	}

	for i, group := range hwInputs {
		if !consumed[i] {
			unmatched = append(unmatched, group)
		}
	}
	return devices, unmatched
}

// GenerateConfig builds a RootConfig (format version 2) from identified
// hardware devices and unmatched (generic) hardware ports: one profile per
// known interface, named after it. No software source is written: the
// backing track is automatic. Without any input, the profile "default" is
// empty and the computer-only one is active.
func GenerateConfig(devices []DetectedDevice, genericPorts []NamedPort) *RootConfig {
	var defs []ChannelDefinition
	profiles := make(map[string]*ConfigProfile)
	activeConfig := ""

	// Known hardware devices
	for _, dev := range devices {
		var deviceRefs []ChannelReference

		for _, ch := range dev.Template.Channels {
			if !dev.ActualPorts[ch.PortSuffix] {
				continue
			}
			leftPort := dev.PortPrefix + ":" + ch.PortSuffix

			def := ChannelDefinition{
				ID:        ch.ID,
				Name:      ch.Name,
				AudioMode: ch.AudioMode,
				Type:      ch.Type,
				Volume:    ch.Volume,
			}

			if ch.AudioMode == "stereo" {
				rightSuffix := stereoRightPort(ch.PortSuffix, ch.PortSuffix2)
				if !dev.ActualPorts[rightSuffix] {
					continue // incomplete stereo pair
				}
				def.Sources = []string{leftPort, dev.PortPrefix + ":" + rightSuffix}
			} else {
				def.Sources = []string{leftPort}
			}

			defs = append(defs, def)
			deviceRefs = append(deviceRefs, ChannelReference{Ref: ch.ID})
		}

		if len(deviceRefs) > 0 {
			profiles[dev.Template.ProfilePrefix] = &ConfigProfile{
				AutoMix:  true,
				Channels: deviceRefs,
				Output:   OutputConfig{Format: "flac"},
			}
			if activeConfig == "" {
				activeConfig = dev.Template.ProfilePrefix
			}
		}
	}

	// Generic fallback for unrecognised hardware — use pw-dump device names when available
	// Named devices are numbered from 1 per device, so input N matches the device's own input N.
	genericPorts = tidyGenericPorts(genericPorts)
	genericIDs := make([]string, len(genericPorts))
	perDevice := make(map[string]int)
	for i, p := range genericPorts {
		id := fmt.Sprintf("hw_input_%d", i+1)
		name := id
		mode := "mono"
		if len(p.Ports) == 2 {
			mode = "stereo" // a built-in microphone: one track
			if p.DeviceName != "" {
				id, name = SanitizeID(p.DeviceName), p.DeviceName
			}
		} else if p.DeviceName != "" {
			perDevice[p.DeviceName]++
			n := perDevice[p.DeviceName]
			slug := SanitizeID(p.DeviceName)
			id = fmt.Sprintf("%s_%d", slug, n)
			name = fmt.Sprintf("%s (input %d)", p.DeviceName, n)
		}
		genericIDs[i] = id
		defs = append(defs, ChannelDefinition{
			ID:        id,
			Name:      name,
			Sources:   p.Ports,
			AudioMode: mode,
			Type:      "hardware",
			Volume:    4.0,
		})
	}

	// all_devices profile when multiple hardware devices are present
	if len(devices) > 1 {
		var allRefs []ChannelReference
		for _, dev := range devices {
			if p, ok := profiles[dev.Template.ProfilePrefix]; ok {
				allRefs = append(allRefs, p.Channels...)
			}
		}
		if len(allRefs) > 0 {
			profiles["all_devices"] = &ConfigProfile{
				AutoMix:  true,
				Channels: allRefs,
				Output:   OutputConfig{Format: "flac"},
			}
		}
	}

	// Default fallback when no known device matched
	if len(devices) == 0 {
		var refs []ChannelReference
		for _, id := range genericIDs {
			refs = append(refs, ChannelReference{Ref: id})
		}
		profiles["default"] = &ConfigProfile{
			AutoMix:  true,
			Channels: refs,
			Output:   OutputConfig{Format: "flac"},
		}
		if len(refs) == 0 {
			activeConfig = ComputerOnlyProfile
		}
	}

	if activeConfig == "" {
		activeConfig = "default"
	}

	return &RootConfig{
		Version:      ConfigVersion,
		ActiveConfig: activeConfig,
		Audio: &AudioConfig{
			Backend:    "pipewire",
			SampleRate: 48000,
		},
		Globals: &GlobalsConfig{
			Output: GlobalOutputConfig{
				RecordingsDirectory:    "~/Audio/JamCapture/Recordings",
				BackingtracksDirectory: "~/Audio/JamCapture/BackingTracks",
			},
			AudioPlayer: detectAudioPlayer(),
		},
		Definitions:              &DefinitionsConfig{Channels: defs},
		Configs:                  profiles,
		SupportedAudioExtensions: []string{"flac", "wav", "mp3"},
	}
}

var webcamRe = regexp.MustCompile(`(?i)webcam|camera`)

// tidyGenericPorts prepares unrecognised inputs for a first configuration:
// a webcam microphone is left out when there is another input, and the left
// and right inputs of the built-in sound card (alsa_input.pci-...) become one
// stereo input. The inputs of an unknown USB interface stay separate: they
// are often two instruments.
func tidyGenericPorts(ports []NamedPort) []NamedPort {
	isWebcam := func(p NamedPort) bool {
		return webcamRe.MatchString(p.DeviceName) || (len(p.Ports) > 0 && webcamRe.MatchString(p.Ports[0]))
	}
	other := false
	for _, p := range ports {
		other = other || !isWebcam(p)
	}
	byPort := map[string]bool{}
	for _, p := range ports {
		if len(p.Ports) == 1 {
			byPort[p.Ports[0]] = true
		}
	}
	var out []NamedPort
	for _, p := range ports {
		if other && isWebcam(p) {
			continue
		}
		if len(p.Ports) == 1 && strings.HasPrefix(p.Ports[0], "alsa_input.pci-") {
			node, suffix, _ := strings.Cut(p.Ports[0], ":")
			right := node + ":capture_FR"
			if suffix == "capture_FL" && byPort[right] {
				out = append(out, NamedPort{Ports: []string{p.Ports[0], right}, DeviceName: p.DeviceName})
				continue
			}
			if suffix == "capture_FR" && byPort[node+":capture_FL"] {
				continue // with its left input
			}
		}
		out = append(out, p)
	}
	return out
}

func detectAudioPlayer() string {
	if player := xdgDefaultAudioApp(); player != "" {
		return player
	}
	for _, app := range []string{"vlc", "rhythmbox", "xdg-open"} {
		if _, err := exec.LookPath(app); err == nil {
			return app
		}
	}
	return ""
}

func xdgDefaultAudioApp() string {
	for _, mimeType := range []string{"audio/mpeg", "audio/flac", "audio/x-wav"} {
		out, err := exec.Command("xdg-mime", "query", "default", mimeType).Output()
		if err != nil || len(out) == 0 {
			continue
		}
		binary := strings.TrimSuffix(strings.TrimSpace(string(out)), ".desktop")
		if binary == "" {
			continue
		}
		if _, err := exec.LookPath(binary); err == nil {
			return binary
		}
	}
	return ""
}
