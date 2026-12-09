package service

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// writeProfileConfig writes a minimal configuration file holding one
// profile, with one software channel that is never linked.
func writeProfileConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "jamcapture.yaml")
	content := "version: 2\nactive_config: test\n" +
		"configs:\n" +
		"    test:\n" +
		"        output:\n" +
		"            directory: " + dir + "\n" +
		"            format: flac\n" +
		"        channels:\n" +
		"            - ref: test_ch\n" +
		"definitions:\n" +
		"    channels:\n" +
		"        - id: test_ch\n" +
		"          name: test\n" +
		"          type: software\n" +
		"          audiomode: mono\n" +
		"          volume: 1\n" +
		"          sources:\n" +
		"            - test:output_FL\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The /ready handler reloads the profile while the web UI polls the status
// and the source monitor reads the recorder: LoadProfile must not race with
// them.
func TestLoadProfileConcurrentWithStatusNoRace(t *testing.T) {
	cfgFile := writeProfileConfig(t)
	svc := New(newTestConfig(t), cfgFile, nil)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if err := svc.LoadProfile("test"); err != nil {
				t.Errorf("LoadProfile: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			svc.GetRecordingStatus()
			_ = svc.GetConfig().Output.Directory
		}
	}()
	wg.Wait()
}
