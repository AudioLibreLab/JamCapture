package audio

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The computer is held awake from the start of the take to its end, however it ends.
func TestComputerStaysAwakeDuringATake(t *testing.T) {
	record := `head -c 5000 /dev/zero > "$out"; trap 'exit 255' INT; while :; do sleep 0.05; done`
	for name, c := range map[string]struct {
		script string
		end    func(*PipeWireRecorder, chan Broken)
	}{
		"stop":   {record, func(r *PipeWireRecorder, _ chan Broken) { r.Stop() }},
		"breaks": {`head -c 5000 /dev/zero > "$out"; sleep 0.5; exit 1`, func(_ *PipeWireRecorder, broken chan Broken) { <-broken }},
	} {
		t.Run(name, func(t *testing.T) {
			state := filepath.Join(t.TempDir(), "state")
			t.Setenv("JC_TEST_STATE", state)
			r, broken, _ := recordWith(t, c.script)
			waitForState(t, state, "awake")
			c.end(r, broken)
			waitForState(t, state, "may sleep")
		})
	}
}

func waitForState(t *testing.T, file, want string) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if got, _ := os.ReadFile(file); string(got) == want {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("the computer: %q, want %q", got, want)
		}
	}
}
