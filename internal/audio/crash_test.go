package audio

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

// JamCapture is killed during a take: nobody can press STOP any more. FFmpeg
// ends the file by itself, instead of recording unseen and blocking the next take.
func TestFFmpegEndsWithJamCapture(t *testing.T) {
	if file := os.Getenv("JAMCAPTURE_TEST_RECORD_TO"); file != "" { // the one that is killed
		r := NewPipeWireRecorder(&config.Config{}, nil)
		cmd := exec.Command("ffmpeg", "-nostats", "-re", "-f", "lavfi", "-i", "sine=f=440:r=48000", "-c:a", "flac", "-y", file)
		if err := r.startFFmpeg(cmd); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("ffmpeg", cmd.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(1)
	}
	testutil.RequireFFmpeg(t)
	// Several times: how the threads of JamCapture die is never the same.
	for i := range 8 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			crash(t)
		})
	}
}

func crash(t *testing.T) {
	file := filepath.Join(t.TempDir(), "take.mkv")
	jamcapture := exec.Command(os.Args[0], "-test.run", "^TestFFmpegEndsWithJamCapture$")
	jamcapture.Env = append(os.Environ(), "JAMCAPTURE_TEST_RECORD_TO="+file)
	out, err := jamcapture.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := jamcapture.Start(); err != nil {
		t.Fatal(err)
	}
	said := make([]byte, 200)
	n, _ := out.Read(said)
	pid, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(string(said[:n])), "ffmpeg "))
	if err != nil {
		t.Fatalf("no FFmpeg: %s", said[:n])
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(2500 * time.Millisecond)
	if syscall.Kill(pid, 0) != nil {
		t.Fatal("FFmpeg ended before JamCapture")
	}
	jamcapture.Process.Kill()
	jamcapture.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for running(pid) {
		if time.Now().After(deadline) {
			t.Fatal("FFmpeg still records without JamCapture")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Ended in order: the length is written at the end of the file.
	length, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", file).Output()
	if seconds, _ := strconv.ParseFloat(strings.TrimSpace(string(length)), 64); err != nil || seconds < 1.5 {
		t.Errorf("length %q, %v", length, err)
	}
}

// running is false for a program that ended, even if nobody has read how yet.
func running(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	_, after, _ := strings.Cut(string(stat), ") ")
	return !strings.HasPrefix(after, "Z")
}
