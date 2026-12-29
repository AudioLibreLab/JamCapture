package audio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// recordWith starts a recording whose "FFmpeg" is this shell script; $out is
// the file to record.
func recordWith(t *testing.T, script string, options ...func(*PipeWireRecorder)) (*PipeWireRecorder, chan Broken, string) {
	t.Helper()
	bin := t.TempDir()
	for name, text := range map[string]string{
		"pw-jack": `for a; do [ "$prev" = -y ] && out=$a; prev=$a; done` + "\n" + script,
		"pw-link": "exit 0", "pw-dump": "echo '[]'", "pw-metadata": "exit 1", "ffmpeg": "exit 1",
		// as the real one: holds for as long as its command lasts
		"systemd-inhibit": `[ -n "$JC_TEST_STATE" ] || exec cat; printf awake > "$JC_TEST_STATE"; cat; printf "may sleep" > "$JC_TEST_STATE"`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	dir := t.TempDir()
	r := NewPipeWireRecorder(&config.Config{
		Audio:    config.AudioConfig{SampleRate: 48000},
		Output:   config.OutputConfig{Directory: dir},
		Channels: []config.Channel{{Name: "guitar", Type: "hardware", AudioMode: "mono", Sources: []string{"card:capture_1"}}},
	}, nil)
	for _, option := range options {
		option(r)
	}
	broken := make(chan Broken, 1)
	r.OnBroken(func(b Broken) { broken <- b })
	if err := r.StartReady("song"); err != nil {
		t.Fatal(err)
	}
	if err := r.StartRecording(); err != nil {
		t.Fatal(err)
	}
	return r, broken, filepath.Join(dir, "song.mkv")
}

const writeSome = `head -c 5000 /dev/zero > "$out"; `

func TestRecordingThatBreaksIsNoticed(t *testing.T) {
	for _, c := range []struct {
		name, script string
		kept         bool
		says         []string
	}{
		{"full disk", writeSome + `echo "av_interleaved_write_frame(): No space left on device" >&2; exit 1`, true, []string{"the disk is full", "What was recorded is kept"}},
		{"killed", writeSome + `kill -9 $$`, true, []string{"stopped by itself", "What was recorded is kept"}},
		{"ends without an error", writeSome + `exit 0`, true, []string{"stopped by itself"}},
		{"nothing recorded", `: > "$out"; exit 1`, false, []string{"Nothing could be kept"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, broken, file := recordWith(t, c.script)
			select {
			case b := <-broken:
				if b.Song != "song" || b.Kept != c.kept {
					t.Errorf("told %+v", b)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("nobody is told")
			}
			if status, session := r.GetStatus(); status != StatusError || session != nil {
				t.Errorf("status %s, session %v", status, session)
			}
			if _, err := os.Stat(file); (err == nil) != c.kept {
				t.Errorf("file kept: %v, want %v (an empty one would be listed as a song)", err == nil, c.kept)
			}
			for _, want := range c.says {
				if got := r.LastFailure(); !strings.Contains(got, want) {
					t.Errorf("says %q, want %q in it", got, want)
				}
			}
			if err := r.Stop(); err == nil {
				t.Error("STOP says that it stopped a recording")
			}
			if err := r.StartReady("next"); err != nil { // REC again
				t.Fatal(err)
			}
			if got := r.LastFailure(); got != "" {
				t.Errorf("still says %q", got)
			}
			r.CancelReady()
		})
	}
}

// Another JamCapture, or what a closed one left, already records: this one
// would record silence, as its sound would go there.
func TestRefusesWhileAnotherOneRecords(t *testing.T) {
	bin := t.TempDir()
	for name, text := range map[string]string{"pw-jack": "exit 1", "ffmpeg": "exit 1", "pw-link": "echo jamcapture_rec:input_1"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	r := NewPipeWireRecorder(&config.Config{Output: config.OutputConfig{Directory: t.TempDir()}}, nil)
	err := r.StartReady("song")
	if err == nil || !strings.Contains(err.Error(), "already recording") {
		t.Errorf("StartReady = %v", err)
	}
	if status, _ := r.GetStatus(); status != StatusStandby {
		t.Errorf("status %s", status)
	}
}

// Ctrl+C in a terminal reaches every program of its group: FFmpeg must only
// listen to JamCapture, which ends the take in order.
func TestFFmpegHasItsOwnGroup(t *testing.T) {
	r, _, _ := recordWith(t, writeSome+`trap 'exit 255' INT; while :; do sleep 0.05; done`)
	defer r.Stop()
	r.mutex.RLock()
	pid := r.ffmpeg.cmd.Process.Pid
	r.mutex.RUnlock()
	if group, err := syscall.Getpgid(pid); err != nil || group != pid {
		t.Errorf("group %d of process %d, %v", group, pid, err)
	}
}

func TestStopIsNotABreak(t *testing.T) {
	r, broken, file := recordWith(t, writeSome+`trap 'exit 255' INT; while :; do sleep 0.05; done`)
	time.Sleep(300 * time.Millisecond)
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-broken:
		t.Errorf("STOP taken for a break: %+v", b)
	case <-time.After(1500 * time.Millisecond):
	}
	if status, _ := r.GetStatus(); status != StatusStandby {
		t.Errorf("status %s", status)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error(err)
	}
}

// STOP before FFmpeg has written anything: not a failure, there is no take.
func TestStopRightAfterTheStart(t *testing.T) {
	for name, script := range map[string]string{
		"no file":     `trap 'exit 255' INT; while :; do sleep 0.05; done`,
		"empty file":  `: > "$out"; trap 'exit 255' INT; while :; do sleep 0.05; done`,
		"not started": `exec sleep 5`,
	} {
		t.Run(name, func(t *testing.T) {
			r, _, file := recordWith(t, script)
			time.Sleep(200 * time.Millisecond)
			if err := r.Stop(); !errors.Is(err, ErrNothingRecorded) {
				t.Errorf("Stop = %v", err)
			}
			if status, session := r.GetStatus(); status != StatusStandby || session != nil {
				t.Errorf("status %s, session %v", status, session)
			}
			if _, err := os.Stat(file); err == nil {
				t.Error("an empty file is left: it would be listed as a song")
			}
		})
	}
	t.Run("after a while", func(t *testing.T) {
		r, _, _ := recordWith(t, `trap 'exit 255' INT; while :; do sleep 0.05; done`)
		r.mutex.Lock()
		r.startedAt = r.startedAt.Add(-time.Minute)
		r.mutex.Unlock()
		if err := r.Stop(); err == nil || errors.Is(err, ErrNothingRecorded) {
			t.Errorf("a minute is lost, Stop = %v", err)
		}
	})
}
