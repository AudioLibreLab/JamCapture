package audio

import (
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// FFmpeg writes its progress on one endless line, without a newline: after
// some minutes it is too long for a scanner, and a dropout must still be seen.
func TestXrunSeenLateInARecording(t *testing.T) {
	progress := strings.Repeat("size=    1024KiB time=00:06:00.42 bitrate= 814.6kbits/s speed=   1x    \r", 3000)
	r := &PipeWireRecorder{}
	r.readOutput(io.NopCloser(strings.NewReader(progress+"[jack @ 0x1] JACK xrun\n")), &r.stderrBuf, "stderr")
	if n := atomic.LoadInt32(&r.xrunCount); n != 1 {
		t.Errorf("%d dropouts seen, want 1", n)
	}
	// A line no FFmpeg should write: the pipe is still emptied.
	rest := strings.NewReader(strings.Repeat("x", 1<<20))
	r.readOutput(io.NopCloser(rest), &r.stderrBuf, "stderr")
	if rest.Len() != 0 {
		t.Errorf("%d bytes left unread: FFmpeg would block or lose its output", rest.Len())
	}
}

func TestRecordingWritesNoProgress(t *testing.T) {
	r := NewPipeWireRecorder(&config.Config{Audio: config.AudioConfig{SampleRate: 48000}}, nil)
	args, _ := r.recordingArgs([]config.Channel{{Name: "guitar", AudioMode: "mono", Sources: []string{"in"}}}, "/tmp/out.mkv")
	if !slices.Contains(args, "-nostats") {
		t.Errorf("no -nostats in %v", args)
	}
	// Written every second, not when a buffer is full: a crash costs a second.
	file := slices.Index(args, "/tmp/out.mkv")
	if got := strings.Join(args[max(0, file-7):file], " "); got != "flac -flush_packets 1 -cluster_time_limit 1000 -y" && !strings.HasSuffix(got, "-flush_packets 1 -cluster_time_limit 1000 -y") {
		t.Errorf("before the file: %s", got)
	}
}
