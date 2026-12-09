package audio

import (
	"testing"
	"time"
)

// The level reader runs while HTTP handlers read the status.
func TestLevelMeterConcurrentNoRace(t *testing.T) {
	dir := t.TempDir()
	writeLevel(t, dir, 0, "lavfi.astats.Overall.RMS_level=-20.0\n")
	r, _ := backingRecorder(t, nil)
	m := newLevelMeter(dir, []string{"guitar", "mic", "backingtrack"})
	r.mutex.Lock()
	r.status = StatusRecording
	r.meter = m
	r.mutex.Unlock()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			m.poll(time.Now())
		}
		close(done)
	}()
	for i := 0; i < 100; i++ {
		r.GetStatus()
		m.signal(time.Now())
	}
	<-done
	if _, s := r.GetStatus(); s == nil || !s.Signal["guitar"] {
		t.Fatalf("session signal = %+v, want guitar green", s)
	}
}
