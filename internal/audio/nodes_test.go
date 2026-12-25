package audio

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// sampleNodes parses testdata/pwdump-sample.json, a trimmed pw-dump of a real
// session: Chrome, Carla and fluidsynth (JACK), JJazzLab through ALSA, a
// Scarlett 2i2 (hardware) and a synthetic jamcapture_rec whose client claims
// the chrome binary.
func sampleNodes(t *testing.T) []OutputNode {
	t.Helper()
	data, err := os.ReadFile("testdata/pwdump-sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var objects []map[string]interface{}
	if err := json.Unmarshal(data, &objects); err != nil {
		t.Fatal(err)
	}
	return ParseOutputNodes(objects)
}

func nodeByName(t *testing.T, nodes []OutputNode, name string) OutputNode {
	t.Helper()
	for _, n := range nodes {
		if n.Name == name {
			return n
		}
	}
	t.Fatalf("node %q not found in %+v", name, nodes)
	return OutputNode{}
}

func criteria(t *testing.T, match ...string) []config.Criterion {
	t.Helper()
	cs, err := config.ParseCriteria(match)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func names(nodes []OutputNode) string {
	var out []string
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func TestParseOutputNodes(t *testing.T) {
	nodes := sampleNodes(t)

	chrome := nodeByName(t, nodes, "Google Chrome")
	if chrome.Binary != "chrome" || chrome.JACK || !chrome.Running ||
		strings.Join(chrome.Ports, ",") != "Google Chrome:output_FL,Google Chrome:output_FR" {
		t.Errorf("chrome = %+v", chrome)
	}

	carla := nodeByName(t, nodes, "Carla")
	if !carla.JACK || strings.Join(carla.Ports, ",") != "Carla:audio-out1,Carla:audio-out2" {
		t.Errorf("carla = %+v, want JACK with its two audio outputs and no events-out", carla)
	}

	fluid := nodeByName(t, nodes, "fluidsynth")
	if fluid.Binary != "java" || !fluid.JACK {
		t.Errorf("fluidsynth = %+v, want binary java, JACK", fluid)
	}
}

func TestParseOutputNodesExcludesOwnAndHardware(t *testing.T) {
	for _, n := range sampleNodes(t) {
		if n.Name == "jamcapture_rec" || strings.HasPrefix(n.Name, "alsa_input") {
			t.Errorf("node %q must never be a candidate", n.Name)
		}
	}
}

// Chrome's microphone stream (Stream/Input/Audio) has monitor outputs too:
// matching it would record the mic into the backing track.
func TestParseOutputNodesExcludesInputStreams(t *testing.T) {
	for _, n := range sampleNodes(t) {
		if n.Name == "Google Chrome input" {
			t.Errorf("input stream %q must never be a candidate", n.Name)
		}
	}
}

// Electron apps name their node "Chromium" (here BreakTimer): the built-in
// chromium source must recognise the browser by its binary only.
func TestBuiltinChromiumIgnoresElectronApps(t *testing.T) {
	nodes := sampleNodes(t)
	for _, b := range config.BuiltinBackingSources() {
		if b.ID != "chromium" {
			continue
		}
		if got := names(MatchNodes(nodes, criteria(t, b.Match...))); got != "" {
			t.Errorf("chromium matched %q, want nothing (Electron app)", got)
		}
	}
}

// SlowPlay's official build, as PipeWire shows it (version 0.3.2).
func TestBuiltinSlowPlay(t *testing.T) {
	nodes := []OutputNode{{Name: "slowplay", Binary: "slowplay", AppName: "slowplay"}}
	for _, b := range config.BuiltinBackingSources() {
		if got := names(MatchNodes(nodes, criteria(t, b.Match...))); (got != "") != (b.ID == "slowplay") {
			t.Errorf("%s matched %q", b.ID, got)
		}
		if b.ID == "slowplay" {
			return
		}
	}
	t.Error("no built-in slowplay source")
}

func TestMatchNodes(t *testing.T) {
	nodes := sampleNodes(t)
	for _, tc := range []struct {
		match []string
		want  string
	}{
		{[]string{"binary:chrome"}, "Google Chrome"},
		{[]string{"binary:Chrome"}, "Google Chrome"},
		{[]string{"jack:^Carla$"}, "Carla"},
		{[]string{"node:^fluidsynth$"}, "fluidsynth"},
		{[]string{"jack:^Google"}, ""},
		{[]string{"binary:java"}, "alsa_playback.java,fluidsynth"},
		{[]string{"flatpak:com.spotify.Client"}, ""},
		{[]string{"binary:nope", "jack:^fluidsynth$"}, "fluidsynth"},
	} {
		if got := names(MatchNodes(nodes, criteria(t, tc.match...))); got != tc.want {
			t.Errorf("MatchNodes(%v) = %q, want %q", tc.match, got, tc.want)
		}
	}
}

func TestSuggestMatch(t *testing.T) {
	nodes := sampleNodes(t)
	if got := SuggestMatch(nodeByName(t, nodes, "Carla")); got != "jack:^Carla$" {
		t.Errorf("Carla: %q", got)
	}
	if got := SuggestMatch(nodeByName(t, nodes, "Google Chrome")); got != "binary:chrome" {
		t.Errorf("Chrome: %q", got)
	}
	if got := SuggestMatch(OutputNode{Name: "My App (1)"}); got != `node:^My App \(1\)$` {
		t.Errorf("unknown binary: %q", got)
	}
}

// Port names are not unique: Chrome opens several streams all named
// "Google Chrome". Links are made by port object id instead.
func TestParseOutputNodesKeepsPortIDs(t *testing.T) {
	chrome := nodeByName(t, sampleNodes(t), "Google Chrome")
	if got := strings.Join(chrome.PortIDs, ","); got != "218,243" {
		t.Errorf("chrome.PortIDs = %q, want 218,243 (same order as Ports)", got)
	}
}
