package audio

import (
	"time"
)

// Status represents the current state of the recorder
type Status string

const (
	StatusStandby   Status = "STANDBY"
	StatusReady     Status = "READY"
	StatusRecording Status = "RECORDING"
	StatusError     Status = "ERROR"
)

// SessionInfo contains information about the current recording session
type SessionInfo struct {
	SongName     string    `json:"song_name"`
	StartTime    time.Time `json:"start_time"`
	OutputFile   string    `json:"output_file"`
	ChannelCount int       `json:"channel_count"`
	ChannelNames []string  `json:"channel_names"`
	BackingApps  []string  `json:"backing_apps"`  // ids of the backing apps linked now
	WaitingFor   []string  `json:"waiting_for"`   // instruments not found yet (READY)
	NotConnected []string  `json:"not_connected"` // instruments not recorded now (RECORDING)
	// Signal tells, per channel name, whether sound came in during the last
	// second (RECORDING only; nil when the signal lights are off)
	Signal map[string]bool `json:"signal,omitempty"`
}

// Recorder defines the interface that all audio recorders must implement
type Recorder interface {
	StartReady(songName string) error
	StartRecording() error
	CancelReady() error
	// RecordAnyway starts the READY session without the instruments it waits for
	RecordAnyway() error
	Stop() error

	// Status and information
	GetStatus() (Status, *SessionInfo)
	GetChannelStatus() map[string]string

	// Cleanup
	Cleanup() error
}
