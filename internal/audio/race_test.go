package audio

import (
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// TestGetChannelStatusConcurrentNoRace exercises GetChannelStatus from multiple
// goroutines at once. GetChannelStatus only takes an RLock, but the
// scanChannelStatus it calls writes the shared r.channelStatusCache and
// r.channelStatusCacheTime fields. Concurrent readers therefore write those
// fields under a shared (read) lock -> data race.
//
// The config has no channels, so scanChannelStatus performs no pw-link calls:
// the test is hardware-free, fast, and deterministic. Run with -race to detect
// the bug; it must stay clean once the locking is fixed.
func TestGetChannelStatusConcurrentNoRace(t *testing.T) {
	cfg := &config.Config{} // no channels -> scanChannelStatus shells out to nothing
	r := NewPipeWireRecorder(cfg, nil)

	const goroutines = 8
	const iterations = 200

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				_ = r.GetChannelStatus()
			}
		}()
	}
	wg.Wait()
}

// startFakeFFmpeg starts a shell standing in for FFmpeg, wired to the
// recorder's output readers exactly as buildAndStartFFmpeg does.
func startFakeFFmpeg(t *testing.T, r *PipeWireRecorder, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.ffmpegCmd = cmd
	go r.readOutput(stdout, &r.stdoutBuf, "stdout")
	go r.readOutput(stderr, &r.stderrBuf, "stderr")
}

// When FFmpeg fails, stopFFmpeg logs its stderr while the reader goroutine
// may still be appending to it.
func TestStopFFmpegReadsStderrWhileReaderWritesNoRace(t *testing.T) {
	for i := 0; i < 20; i++ {
		r := NewPipeWireRecorder(&config.Config{}, nil)
		startFakeFFmpeg(t, r, `trap "" INT; sleep 0.05; i=0; while [ $i -lt 3000 ]; do echo "line $i ........................................................................................." >&2; i=$((i+1)); done; exit 3`)
		time.Sleep(20 * time.Millisecond) // let the shell install its trap
		if err := r.stopFFmpeg(); err == nil {
			t.Fatal("stopFFmpeg: expected an error for exit status 3")
		}
	}
}

// Changing profile cleans up the previous recorder, possibly while a Stop
// request is shutting its FFmpeg down.
func TestCleanupConcurrentWithStopNoRace(t *testing.T) {
	r := NewPipeWireRecorder(&config.Config{}, nil)
	startFakeFFmpeg(t, r, "sleep 5")
	r.mutex.Lock()
	r.status = StatusRecording
	r.mutex.Unlock()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r.Stop()
	}()
	go func() {
		defer wg.Done()
		r.Cleanup()
	}()
	wg.Wait()
}
