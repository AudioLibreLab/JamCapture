package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// twoProfileConfig has two profiles with different channel counts ("small" = 1,
// "big" = 3) so that a torn read of s.cfg across a concurrent reassignment is
// both detectable by -race and logically observable (mismatched slice sizes).
const twoProfileConfig = `
version: 2
active_config: small
definitions:
    channels:
        - id: guitar
          name: guitar
          sources: ["system:capture_1"]
          type: hardware
          volume: 4.0
          delay: 0
        - id: mic
          name: mic
          sources: ["system:capture_2"]
          type: hardware
          volume: 3.0
          delay: 0
        - id: drums
          name: drums
          sources: ["system:capture_3"]
          type: hardware
          volume: 2.0
          delay: 0
configs:
    small:
        channels:
            - ref: guitar
        output:
            directory: %s
            format: flac
    big:
        channels:
            - ref: guitar
            - ref: mic
            - ref: drums
        output:
            directory: %s
            format: flac
`

func newTestServerWithProfiles(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "jamcapture.yaml")
	content := strings.Replace(twoProfileConfig, "%s", dir, -1)
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadWithProfile(configPath, "small")
	if err != nil {
		t.Fatalf("LoadWithProfile failed: %v", err)
	}

	return &Server{
		service:       service.New(cfg, configPath, nil),
		cfg:           cfg,
		configFile:    configPath,
		activeProfile: "small",
	}
}

// TestProfileSelectStatusConcurrentNoRace drives the real handlers: writers POST
// /config/select (alternating profiles, which reassigns s.cfg/s.activeProfile)
// while readers GET /status (which reads s.cfg.Channels and s.activeProfile).
// Neither access is synchronized -> data race. Run with -race; must stay clean
// once s.cfg/s.activeProfile are guarded.
func TestProfileSelectStatusConcurrentNoRace(t *testing.T) {
	srv := newTestServerWithProfiles(t)

	const writers, readers, iters = 4, 4, 300
	profiles := []string{"small", "big"}

	var wg sync.WaitGroup

	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				body := strings.NewReader("profile=" + profiles[i%len(profiles)])
				req := httptest.NewRequest(http.MethodPost, "/config/select", body)
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				srv.handleSelectProfile(httptest.NewRecorder(), req)
			}
		}()
	}

	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				req := httptest.NewRequest(http.MethodGet, "/status", nil)
				srv.handleStatus(httptest.NewRecorder(), req)
			}
		}()
	}

	wg.Wait()
}
