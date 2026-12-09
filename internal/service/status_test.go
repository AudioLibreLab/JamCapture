package service

import (
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/audio"
)

// signalRecorder is recording and reports which channels have signal.
type signalRecorder struct{ fakeRecorder }

func (*signalRecorder) GetStatus() (audio.Status, *audio.SessionInfo) {
	return audio.StatusRecording, &audio.SessionInfo{SongName: "song",
		ChannelNames: []string{"guitar", "mic"}, Signal: map[string]bool{"guitar": true, "mic": false}}
}

func TestRecordingStatusCarriesSignal(t *testing.T) {
	jcs, _ := newSessionService(t)
	jcs.recorder = &signalRecorder{}
	status, session := jcs.GetRecordingStatus()
	if status != StatusRecording || session == nil {
		t.Fatalf("status %s, session %v", status, session)
	}
	if !session.Signal["guitar"] || session.Signal["mic"] {
		t.Fatalf("signal = %v, want guitar only", session.Signal)
	}
}
