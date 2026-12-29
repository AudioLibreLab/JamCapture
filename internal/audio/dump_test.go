package audio

import (
	"os"
	"path/filepath"
	"testing"
)

// pw-dump prints one more list for each change that happens while it runs: an
// app that starts or ends must not hide the others.
func TestDumpWithChanges(t *testing.T) {
	const (
		guitar  = `{"id": 40, "type": "PipeWire:Interface:Node", "info": {"props": {"node.name": "guitar"}}}`
		port    = `{"id": 41, "type": "PipeWire:Interface:Port", "info": {"props": {"port.direction": "out", "format.dsp": "32 bit float mono audio", "node.id": 40, "port.id": 0, "port.alias": "guitar:out_1"}}}`
		playing = `{"id": 40, "type": "PipeWire:Interface:Node", "info": {"state": "running", "props": {"node.name": "guitar"}}}`
	)
	for name, c := range map[string]struct {
		dump    string
		nodes   int
		running bool
	}{
		"one list":                    {"[" + guitar + "," + port + "]\n", 1, false},
		"another app ended before":    {`[{"id": 78, "info": null}]` + "\n[" + guitar + "," + port + "]\n", 1, false},
		"another app ended after":     {"[" + guitar + "," + port + "]\n" + `[{"id": 78, "info": null}]` + "\n", 1, false},
		"it started meanwhile":        {"[" + port + "]\n[" + guitar + "]\n", 1, false},
		"it ended meanwhile":          {"[" + guitar + "," + port + "]\n" + `[{"id": 40, "info": null}]` + "\n", 0, false},
		"it began to play meanwhile":  {"[" + guitar + "," + port + "]\n[" + playing + "]\n", 1, true},
		"cut short: nothing is known": {"[" + guitar + "," + port + "]\n[{", -1, false},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			file := filepath.Join(bin, "dump.json")
			for path, text := range map[string]string{file: c.dump, filepath.Join(bin, "pw-dump"): "#!/bin/sh\ncat '" + file + "'\n"} {
				if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			nodes, err := ListOutputNodes()
			if c.nodes < 0 {
				if err == nil {
					t.Errorf("nodes %+v, want an error", nodes)
				}
				return
			}
			if err != nil || len(nodes) != c.nodes {
				t.Fatalf("nodes %+v, %v, want %d", nodes, err, c.nodes)
			}
			if len(nodes) == 1 && nodes[0].Running != c.running {
				t.Errorf("running %v, want %v", nodes[0].Running, c.running)
			}
		})
	}
}
