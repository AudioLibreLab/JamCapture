package audio

import (
	"log/slog"
	"os/exec"
	"syscall"
)

// keepAwake keeps the computer from going to sleep by itself: nobody touches
// the keyboard while playing. Closing the lid still works. It lasts until the
// returned function is called, or JamCapture ends, even by a crash: "cat" then
// loses its input.
func keepAwake() (release func()) {
	cmd := exec.Command("systemd-inhibit", "--what=idle:sleep", "--mode=block",
		"--who=JamCapture", "--why=Recording", "cat")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // not stopped by Ctrl+C before the take
	input, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		slog.Warn("The computer may go to sleep during the recording", "error", err)
		return func() {}
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			slog.Warn("The computer may go to sleep during the recording", "error", err)
		}
	}()
	return func() { input.Close() }
}
