package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/links"
	"github.com/audiolibrelab/jamcapture/internal/mix"
	"github.com/audiolibrelab/jamcapture/internal/play"
	"github.com/audiolibrelab/jamcapture/internal/takes"
	"github.com/audiolibrelab/jamcapture/internal/util"
)

// defaultSongName is the name suggested when the musician types none.
const defaultSongName = "Jam"

// GenerateDefaultSongName returns the suggested song name. StartReady adds
// the date and time to it, so the file name stays unique.
func GenerateDefaultSongName() string {
	return defaultSongName
}

// Service represents the core JamCapture service interface
type Service interface {
	// Recording operations
	// StartReady returns the song name actually used, which differs from the
	// requested one when a recording already exists under that name.
	StartReady(songName string) (string, error)
	// StartReadySingle is StartReady for a backing track played by REC: the
	// session is one recording whatever the auto takes mode.
	StartReadySingle(songName string) (string, error)
	CancelReady() error
	// RecordAnyway starts the session without the instruments it waits for.
	RecordAnyway() error
	StopRecording() error
	// SetTakesMode sets the auto takes mode applied to the sessions started
	// from now on, whoever starts them (web, systray, CLI).
	SetTakesMode(autoTakes, keepFull bool)
	TakesMode() (autoTakes, keepFull bool)
	// StopSession stops the recording and, if the session was started with
	// auto takes on, splits it into takes.
	StopSession() (StopResult, error)
	// FinishSession ends the session under way, if any, because JamCapture is
	// closed: a take is kept, split and mixed as with STOP.
	FinishSession()
	// SplitTakes splits a stopped recording into takes on its backing track
	// silences and returns the take song names (none when fewer than two
	// takes are found). The full recording is kept if keepFull is true.
	SplitTakes(songName string, keepFull bool) ([]string, error)
	GetRecordingStatus() (RecordingStatus, *RecordingSession)
	CurrentSongName() string
	// SuggestedSongName is the name for the next take, saved by SetSongName.
	SuggestedSongName() string
	SetSongName(name string) error

	// Mixing operations
	Mix(songName string) error
	MixWithOptions(songName string, guitarVolume, backingVolume float64, delay int) error
	// MixCount is how many mixes were made since JamCapture started.
	MixCount() int64

	// Playback operations
	Play(songName string) error

	// Pipeline operations
	RunPipeline(songName string, steps string) error

	// Configuration operations
	LoadProfile(profile string) error

	// Backing sources and software instruments (Configuration tab)
	ListBackingSources() ([]BackingSourceStatus, error)
	SetBackingSourceEnabled(id string, enabled bool) error
	ListPlayingSources() ([]PlayingSource, error)
	AddSource(name, role, match, profile string) error
	GetConfig() *config.Config

	// Information operations
	GetSongInfo(songName string) (*SongInfo, error)
	GetChannelStatus() map[string]string
	GetLastError() string

	// Backing track operations
	ListBackingtracks() ([]BackingtrackInfo, error)
	GetSelectedBackingtrack() (*BackingtrackInfo, error)
	SetSelectedBackingtrack(name string) error
	SetTrackSettings(name string, set TrackSettings) error
	ForgetTrackSettings(name string) error
	ConvertRecordingToBackingtrack(recordingName string) error
	// AddBackingtrackFromLink starts the download of a link into the backing
	// tracks, one at a time; ctx ends it.
	AddBackingtrackFromLink(ctx context.Context, link string) error
	BackingLinkStatus() BackingLinkStatus
	// CancelBackingLink stops the download and waits until it has stopped.
	CancelBackingLink()
	// AddBackingtrackFile copies a file of the user into the backing tracks
	// and returns the name it got there.
	AddBackingtrackFile(ctx context.Context, file io.Reader, name string) (string, error)

	// MKV mixing operations
	ListMKVFiles() ([]MKVFileInfo, error)
	ListRecordings() ([]Recording, error)
	TrashRecording(name string) ([]string, error)
	RenameRecording(name, newName string) error
	TrashBackingtrack(name string) (string, error)
	AnalyzeMKVFile(filename string) (*MKVAnalysis, error)
	// SavedMix returns the volumes of the last mix made with
	// MixWithTrackAndGlobalVolumes, nil for none.
	SavedMix(filename string) *MixSettings
	MixWithTrackVolumes(filename string, trackVolumes map[string]float64) error
	MixWithTrackAndGlobalVolumes(filename string, trackVolumes map[string]float64, globalVolume float64) error
	GetLatestMixedFile() string
}

// RecordingStatus represents the current recording state
type RecordingStatus string

const (
	StatusStandby   RecordingStatus = "STANDBY"
	StatusReady     RecordingStatus = "READY"
	StatusRecording RecordingStatus = "RECORDING"
	StatusError     RecordingStatus = "ERROR"
)

// RecordingSession contains information about the current recording session
type RecordingSession struct {
	SongName     string    `json:"song_name"`
	StartTime    time.Time `json:"start_time"`
	OutputFile   string    `json:"output_file"`
	ChannelCount int       `json:"channel_count"`
	ChannelNames []string  `json:"channel_names"`
	BackingApps  []string  `json:"backing_apps"`  // ids of the backing apps linked now
	WaitingFor   []string  `json:"waiting_for"`   // instruments not ready yet (READY)
	NotConnected []string  `json:"not_connected"` // instruments not recorded now (RECORDING)
	// Signal tells, per channel name, whether sound came in during the last
	// second (RECORDING only; absent when the signal lights are off)
	Signal map[string]bool `json:"signal,omitempty"`
}

// SongInfo contains file path information for a song
type SongInfo struct {
	OutputMKV   string `json:"output_mkv"`
	OutputMixed string `json:"output_mixed"`
	CleanName   string `json:"clean_name"`
}

// BackingtrackInfo contains information about a backing track file
type BackingtrackInfo struct {
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	SizeHuman    string    `json:"size_human"`
	ModTime      time.Time `json:"mod_time"`
	ModTimeHuman string    `json:"mod_time_human"`
	Extension    string    `json:"extension"`
	IsSelected   bool      `json:"is_selected"`
	StreamURL    string    `json:"stream_url"`
	DownloadURL  string    `json:"download_url"`

	Settings TrackSettings `json:"settings"`
}

// MKVFileInfo contains information about an MKV file for mixing
type MKVFileInfo struct {
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	SizeHuman    string    `json:"size_human"`
	ModTime      time.Time `json:"mod_time"`
	ModTimeHuman string    `json:"mod_time_human"`
	StreamURL    string    `json:"stream_url"`
	AnalyzeURL   string    `json:"analyze_url"`
	DownloadURL  string    `json:"download_url"`
}

// MKVAnalysis contains track information extracted from an MKV file
type MKVAnalysis = config.MKVAnalysis

// TrackInfo contains information about a single track within an MKV file
type TrackInfo = config.TrackInfo

// MixOptions contains mixing configuration
type MixOptions struct {
	GuitarVolume  float64
	BackingVolume float64
	Delay         int
}

// BackingtrackConfig represents the backing track configuration stored in conf.yaml
type BackingtrackConfig struct {
	SelectedBackingtrack string                   `yaml:"selected_backingtrack"`
	LastUpdated          string                   `yaml:"last_updated"`
	Tracks               map[string]TrackSettings `yaml:"tracks,omitempty"` // by file name
	// Of the backing tracks that were turned off or deleted, for when they are back.
	Removed map[string]TrackSettings `yaml:"removed,omitempty"`
}

// settingsOf returns the settings of a backing track: a file added again under
// the same name has those it was deleted with.
func (c *BackingtrackConfig) settingsOf(name string) (TrackSettings, bool) {
	if set, known := c.Tracks[name]; known {
		return set, true
	}
	set, known := c.Removed[name]
	return set, known
}

// JamCaptureService is the main service implementation
// StopResult describes a stopped session. Takes is empty when the session was
// not split; TakesErr is set when the split failed (full recording kept).
type StopResult struct {
	Song     string
	Takes    []string
	TakesErr error
}

type JamCaptureService struct {
	cfg        *config.Config
	configFile string
	recorder   audio.Recorder
	logWriter  io.Writer

	// Configuration management
	configMutex sync.RWMutex
	// lifecycleMu makes a session start and a configuration change (write or
	// profile load) exclusive: a change never lands while a REC is starting
	lifecycleMu sync.Mutex

	// Backing track management
	backingtrackMutex sync.RWMutex

	// mixSettingsMu protects mixes.yaml; taken last
	mixSettingsMu sync.Mutex

	// Download of a backing track from a link
	links      linkDownloader
	linkMu     sync.Mutex
	link       BackingLinkStatus
	linkCancel context.CancelFunc
	linkDone   chan struct{}

	// Error tracking
	lastError      string
	lastErrorMutex sync.RWMutex

	// Auto takes: the mode, and its snapshot for the current session
	takesMu                  sync.Mutex
	modeAuto, modeKeepFull   bool
	armedAuto, armedKeepFull bool

	// Current song name shared between server and systray
	songMu      sync.RWMutex
	currentSong string
	// stoppingSong is the song StopSession is stopping and splitting.
	stoppingSong string
	// savedSong is the name the musician typed last ("" for none).
	savedSong string
	// saveSongMu serializes SetSongName; taken before songMu.
	saveSongMu sync.Mutex
	// mixCount is how many mixes were made since the start.
	mixCount atomic.Int64
	// mixes counts the mixes running, per song.
	mixes map[string]int
}

// New creates a new JamCapture service instance
func New(cfg *config.Config, configFile string, logWriter io.Writer) Service {
	if logWriter == nil {
		logWriter = io.Discard
	}

	s := &JamCaptureService{
		cfg:        cfg,
		configFile: configFile,
		recorder:   audio.NewRecorder(cfg, logWriter),
		logWriter:  logWriter,
		savedSong:  loadSongName(configFile),
		links:      links.New(),
	}
	s.watch(s.recorder)
	return s
}

// brokenTeller is a recorder that tells when a recording breaks.
type brokenTeller interface{ OnBroken(func(audio.Broken)) }

func (s *JamCaptureService) watch(recorder audio.Recorder) {
	if r, ok := recorder.(brokenTeller); ok {
		r.OnBroken(s.recordingBroken)
	}
}

// recordingBroken ends the session of a recording that stopped by itself: what
// was recorded is mixed, whole. The status says what happened until the next REC.
func (s *JamCaptureService) recordingBroken(b audio.Broken) {
	s.lifecycleMu.Lock()
	s.songMu.Lock()
	mine := s.currentSong == b.Song // else a new session has begun
	if mine {
		s.currentSong = ""
	}
	s.songMu.Unlock()
	if mine {
		s.takesMu.Lock()
		s.armedAuto, s.armedKeepFull = false, false
		s.takesMu.Unlock()
	}
	s.lifecycleMu.Unlock()
	if !b.Kept || !s.GetConfig().AutoMix {
		return
	}
	if err := s.Mix(b.Song); err != nil {
		slog.Error("Cannot mix what was kept of a broken recording", "song", b.Song, "error", err)
	}
}

// CurrentSongName returns the active song name, or a freshly generated default if none is set.
func (s *JamCaptureService) CurrentSongName() string {
	s.songMu.RLock()
	name := s.currentSong
	s.songMu.RUnlock()
	if name != "" {
		return name
	}
	return GenerateDefaultSongName()
}

// recordingExists reports whether a recording already exists for songName,
// either the full recording or takes split from it (auto takes), or a backing
// track: the copy of a deleted song may be all that is left of it, and the mix
// of a new song with its name would replace it.
func (s *JamCaptureService) recordingExists(songName string) bool {
	dir := s.GetConfig().Output.Directory
	name := util.CleanFileName(songName)
	if _, err := os.Stat(filepath.Join(dir, name+".mkv")); err == nil {
		return true
	}
	copies, _ := os.ReadDir(s.getBackingtracksDirectory()) // missing: no backing track yet
	for _, e := range copies {
		ext := filepath.Ext(e.Name())
		if !e.IsDir() && mixedExts[strings.ToLower(ext)] && songOf(strings.TrimSuffix(e.Name(), ext)) == name {
			return true
		}
	}
	// The name stays taken while any of its takes remains
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if takeFileRe.MatchString(e.Name()) && takeFileRe.ReplaceAllString(e.Name(), "") == name {
			return true
		}
	}
	return false
}

// takeFileRe matches the "-takeNN.mkv" suffix of a take written by SplitTakes.
var takeFileRe = regexp.MustCompile(`-take\d{2}\.mkv$`)

// uniqueSongName returns songName when no recording uses it yet, otherwise the
// first free "<songName>_takeN" variant. FFmpeg records with -y, so without this
// a second READY on an already-used name would silently destroy the previous take.
func (s *JamCaptureService) uniqueSongName(songName string) string {
	if !s.recordingExists(songName) {
		return songName
	}

	for take := 2; take <= 99; take++ {
		candidate := fmt.Sprintf("%s_take%d", songName, take)
		if !s.recordingExists(candidate) {
			slog.Info("Recording already exists, renaming to preserve the previous take",
				"requested", songName, "effective", candidate)
			return candidate
		}
	}

	// 99 takes of the same name: fall back to a name unique by construction.
	candidate := fmt.Sprintf("%s_%s", songName, time.Now().Format("150405"))
	slog.Info("Recording already exists, renaming to preserve the previous take",
		"requested", songName, "effective", candidate)
	return candidate
}

// StartReady prepares for recording (STANDBY -> READY).
// It returns the song name actually used, which differs from songName when a
// recording already exists under that name.
func (s *JamCaptureService) StartReady(songName string) (string, error) {
	return s.startReady(songName, false)
}

// StartReadySingle implements Service.
func (s *JamCaptureService) StartReadySingle(songName string) (string, error) {
	return s.startReady(songName, true)
}

func (s *JamCaptureService) startReady(songName string, single bool) (string, error) {
	slog.Debug("Service.StartReady called", "song_name", songName)
	s.clearLastError() // Clear any previous errors when starting a new operation

	// Validate song name
	if errMsg := validateFileName(songName); errMsg != "" {
		err := fmt.Errorf("invalid song name: %s", errMsg)
		slog.Error("Service.StartReady validation failed", "error", err)
		s.setLastError(err.Error())
		return "", err
	}

	// The session has the name of its files, or they are not recognised as in use.
	songName = util.CleanFileName(songName)
	if songName == defaultSongName {
		songName += "_" + time.Now().Format("20060102_150405")
	}

	// The name is chosen under the lock: a rename could take it meanwhile.
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	effectiveName := s.uniqueSongName(songName)
	if err := s.getRecorder().StartReady(effectiveName); err != nil {
		slog.Error("Service.StartReady failed", "error", err)
		s.setLastError(fmt.Sprintf("Failed to start recording: %v", err))
		return "", err
	}

	s.songMu.Lock()
	s.currentSong = effectiveName
	s.songMu.Unlock()
	s.takesMu.Lock()
	s.armedAuto = s.modeAuto && !single
	s.armedKeepFull = s.armedAuto && s.modeKeepFull
	s.takesMu.Unlock()
	slog.Debug("Service.StartReady completed successfully", "song_name", effectiveName)
	return effectiveName, nil
}

// CancelReady cancels ready state (READY -> STANDBY)
func (s *JamCaptureService) CancelReady() error {
	if err := s.getRecorder().CancelReady(); err != nil {
		// Refused (e.g. already recording): the session keeps its mode
		return err
	}
	s.takesMu.Lock()
	s.armedAuto, s.armedKeepFull = false, false
	s.takesMu.Unlock()
	return nil
}

// RecordAnyway implements Service.
func (s *JamCaptureService) RecordAnyway() error { return s.getRecorder().RecordAnyway() }

// SetTakesMode implements Service.
func (s *JamCaptureService) SetTakesMode(autoTakes, keepFull bool) {
	s.takesMu.Lock()
	defer s.takesMu.Unlock()
	s.modeAuto, s.modeKeepFull = autoTakes, keepFull
}

// TakesMode implements Service.
func (s *JamCaptureService) TakesMode() (bool, bool) {
	s.takesMu.Lock()
	defer s.takesMu.Unlock()
	return s.modeAuto, s.modeKeepFull
}

// ErrNothingRecorded is returned by a STOP right after the start: the session
// is over, without a take.
var ErrNothingRecorded = audio.ErrNothingRecorded

// StopSession implements Service.
func (s *JamCaptureService) StopSession() (StopResult, error) {
	res := StopResult{Song: s.CurrentSongName()}
	s.songMu.Lock()
	s.stoppingSong = res.Song
	s.songMu.Unlock()
	defer func() {
		s.songMu.Lock()
		s.stoppingSong = ""
		s.songMu.Unlock()
	}()
	// Retire the session's mode before stopping: once the recorder is in
	// STANDBY a new session may start and arm its own mode.
	s.takesMu.Lock()
	armed, keepFull := s.armedAuto, s.armedKeepFull
	s.armedAuto, s.armedKeepFull = false, false
	s.takesMu.Unlock()
	if err := s.StopRecording(); errors.Is(err, ErrNothingRecorded) {
		return res, err
	} else if err != nil {
		// Still recording: the session keeps its mode
		s.takesMu.Lock()
		s.armedAuto, s.armedKeepFull = armed, keepFull
		s.takesMu.Unlock()
		return res, err
	}
	if armed && res.Song != "" {
		res.Takes, res.TakesErr = s.SplitTakes(res.Song, keepFull)
	}
	return res, nil
}

// FinishSession implements Service.
func (s *JamCaptureService) FinishSession() {
	switch status, _ := s.getRecorder().GetStatus(); status {
	case audio.StatusReady:
		if err := s.CancelReady(); err != nil {
			slog.Error("Cannot cancel the session before closing", "error", err)
		}
	case audio.StatusRecording:
		slog.Info("JamCapture is closed during a take: ending it", "song", s.CurrentSongName())
		res, err := s.StopSession()
		if err != nil {
			slog.Error("Cannot end the take before closing", "error", err)
			return
		}
		if !s.GetConfig().AutoMix {
			return
		}
		songs := res.Takes
		if len(songs) == 0 {
			songs = []string{res.Song}
		}
		for _, song := range songs {
			if err := s.Mix(song); err != nil {
				slog.Error("Cannot mix before closing", "song", song, "error", err)
			}
		}
	}
}

// StopRecording stops the current recording session
func (s *JamCaptureService) StopRecording() error {
	err := s.getRecorder().Stop()
	if err != nil && !errors.Is(err, ErrNothingRecorded) {
		s.setLastError(fmt.Sprintf("Failed to stop recording: %v", err))
	} else {
		s.clearLastError()
		s.songMu.Lock()
		s.currentSong = ""
		s.songMu.Unlock()
	}
	return err
}

// SplitTakes implements Service. Backing tracks are the MKV tracks whose
// title matches a "software" channel of the current configuration.
func (s *JamCaptureService) SplitTakes(songName string, keepFull bool) ([]string, error) {
	names, err := s.splitTakes(songName, keepFull)
	if err != nil {
		s.setLastError(fmt.Sprintf("Auto takes failed: %v", err))
	}
	return names, err
}

func (s *JamCaptureService) splitTakes(songName string, keepFull bool) ([]string, error) {
	cleanName := util.CleanFileName(songName)
	if err := validateSafeFilename(cleanName + ".mkv"); err != nil {
		return nil, err
	}
	cfg := s.GetConfig()
	inputFile := filepath.Join(cfg.Output.Directory, cleanName+".mkv")

	analysis, err := mix.AnalyzeMKVFile(inputFile)
	if err != nil {
		return nil, err
	}
	// Songs are found on the backing track only: a software instrument
	// (Carla) plays through the silence between them
	var backing []int
	for i, track := range analysis.Tracks {
		if track.Title == config.BackingTrackName {
			backing = append(backing, i)
		}
	}
	if len(backing) == 0 {
		return nil, fmt.Errorf("no backing track in this recording")
	}

	files, err := takes.Split(inputFile, backing, true)
	if err != nil {
		return nil, err
	}
	// The takes leave out what was played between the songs: never deleted for good.
	if len(files) > 0 && !keepFull {
		if _, err := moveToTrash(cfg.Output.Directory, cleanName+".mkv"); err != nil {
			slog.Warn("Auto takes: the full recording stays next to the takes", "file", inputFile, "error", err)
		}
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimSuffix(filepath.Base(f), ".mkv")
	}
	return names, nil
}

// GetRecordingStatus returns the current recording status and session info
func (s *JamCaptureService) GetRecordingStatus() (RecordingStatus, *RecordingSession) {
	status, session := s.getRecorder().GetStatus()

	// Convert from audio.Status to service.RecordingStatus
	var svcStatus RecordingStatus
	switch status {
	case audio.StatusStandby:
		svcStatus = StatusStandby
		// Auto-clear any previous errors when returning to STANDBY
		s.clearLastError()
	case audio.StatusReady:
		svcStatus = StatusReady
		// Auto-clear any previous errors when successfully reaching READY
		s.clearLastError()
	case audio.StatusRecording:
		svcStatus = StatusRecording
		// Auto-clear any previous errors when successfully recording
		s.clearLastError()
	case audio.StatusError:
		svcStatus = StatusError
		// The recorder failed on its own (the recording starts when the
		// sources are ready): show its reason rather than a generic error.
		if f, ok := s.getRecorder().(interface{ LastFailure() string }); ok && s.GetLastError() == "" {
			if reason := f.LastFailure(); reason != "" {
				s.setLastError("Recording failed: " + reason)
			}
		}
	}

	// Convert session if present
	var svcSession *RecordingSession
	if session != nil {
		svcSession = &RecordingSession{
			SongName:     session.SongName,
			StartTime:    session.StartTime,
			OutputFile:   session.OutputFile,
			ChannelCount: session.ChannelCount,
			ChannelNames: session.ChannelNames,
			BackingApps:  session.BackingApps,
			WaitingFor:   session.WaitingFor,
			NotConnected: session.NotConnected,
			Signal:       session.Signal,
		}
	}

	return svcStatus, svcSession
}

// mixed follows every successful mix of a song: its file is the last one mixed,
// and the backing track copied from the song becomes the new mix.
func (s *JamCaptureService) mixed(songName string) {
	file := util.SongName(s.GetConfig().Output.Directory, songName, ".mkv") + "." + s.getOutputExtension()
	if err := s.updateLastMixedFile(file); err != nil {
		slog.Error("Failed to update last mixed file", "error", err, "filename", file)
	}
	if err := s.refreshBackingCopy(file); err != nil {
		slog.Warn("Cannot update the backing track with the new mix", "error", err, "filename", file)
	}
	s.mixCount.Add(1) // last: the pages then read what is above
}

// MixCount implements Service.
func (s *JamCaptureService) MixCount() int64 { return s.mixCount.Load() }

// Mix mixes recorded tracks using configuration defaults
func (s *JamCaptureService) Mix(songName string) error {
	defer s.mixing(songName)()
	mixer := mix.New(s.GetConfig())
	if err := mixer.Mix(songName); err != nil {
		return err
	}

	s.mixed(songName)
	return nil
}

// MixWithOptions mixes recorded tracks with custom options
func (s *JamCaptureService) MixWithOptions(songName string, guitarVolume, backingVolume float64, delay int) error {
	defer s.mixing(songName)()
	mixer := mix.New(s.GetConfig())
	if err := mixer.MixWithOptions(songName, guitarVolume, backingVolume, delay); err != nil {
		return err
	}

	s.mixed(songName)
	return nil
}

// Play plays the mixed audio file
func (s *JamCaptureService) Play(songName string) error {
	player := play.New(s.GetConfig())
	return player.Play(songName)
}

// RunPipeline executes a sequence of operations (r=record, m=mix, p=play)
func (s *JamCaptureService) RunPipeline(songName string, steps string) error {
	for _, step := range steps {
		switch step {
		case 'r':
			// Start ready - recording will start automatically when sources are available
			effectiveName, err := s.StartReady(songName)
			if err != nil {
				return fmt.Errorf("pipeline ready start failed: %w", err)
			}
			// Follow the rename when the requested name was already taken, so the
			// later mix/play steps operate on the file we just recorded.
			songName = effectiveName
			// Note: Recording will start automatically when all sources are available.
			// In pipeline mode, the caller should wait for recording to start and then
			// handle the recording duration and call StopRecording() when appropriate
		case 'm':
			if err := s.Mix(songName); err != nil {
				return fmt.Errorf("pipeline mix failed: %w", err)
			}
		case 'p':
			if err := s.Play(songName); err != nil {
				return fmt.Errorf("pipeline play failed: %w", err)
			}
		default:
			return fmt.Errorf("unknown pipeline step: '%c' (valid: r=record, m=mix, p=play)", step)
		}
	}
	return nil
}

// LoadProfile loads a new configuration profile. It is refused while a
// session is active: it would replace and clean up the session's recorder.
func (s *JamCaptureService) LoadProfile(profile string) error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.sessionActive() {
		return ErrSessionActive
	}
	return s.loadProfile(profile)
}

// sessionActive reports whether a session is READY or RECORDING.
func (s *JamCaptureService) sessionActive() bool {
	status, _ := s.getRecorder().GetStatus()
	return status == audio.StatusReady || status == audio.StatusRecording
}

// loadProfile replaces the configuration and the recorder; the caller holds
// lifecycleMu and has checked that no session is active.
func (s *JamCaptureService) loadProfile(profile string) error {
	newCfg, err := config.LoadWithProfile(s.configFile, profile)
	if err != nil {
		return fmt.Errorf("failed to load profile '%s': %w", profile, err)
	}

	newRecorder := audio.NewRecorder(newCfg, s.logWriter)
	s.watch(newRecorder)

	s.configMutex.Lock()
	oldRecorder := s.recorder
	s.cfg = newCfg
	s.recorder = newRecorder
	s.configMutex.Unlock()

	// Clean up old recorder
	if oldRecorder != nil {
		oldRecorder.Cleanup()
	}
	return nil
}

// GetConfig returns the current configuration
func (s *JamCaptureService) GetConfig() *config.Config {
	s.configMutex.RLock()
	defer s.configMutex.RUnlock()
	return s.cfg
}

// getRecorder returns the recorder of the current profile.
func (s *JamCaptureService) getRecorder() audio.Recorder {
	s.configMutex.RLock()
	defer s.configMutex.RUnlock()
	return s.recorder
}

// GetSongInfo returns file path information for a song
func (s *JamCaptureService) GetSongInfo(songName string) (*SongInfo, error) {
	// This is a simplified implementation - you might want to move
	// the actual path resolution logic from cmd/info.go here
	cleanName := util.CleanFileName(songName)

	return &SongInfo{
		OutputMKV:   fmt.Sprintf("%s/%s.mkv", s.GetConfig().Output.Directory, cleanName),
		OutputMixed: fmt.Sprintf("%s/%s.%s", s.GetConfig().Output.Directory, cleanName, s.getOutputExtension()),
		CleanName:   cleanName,
	}, nil
}

// GetChannelStatus returns the availability status of configured channels
func (s *JamCaptureService) GetChannelStatus() map[string]string {
	return s.getRecorder().GetChannelStatus()
}

// Helper functions

// validateSafeFilename rejects filenames that could escape their base directory
// via path traversal (e.g. "..", "/", "\\").
func validateSafeFilename(name string) error {
	if strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return fmt.Errorf("invalid filename: %s", name)
	}
	return nil
}

// validateFileName checks if a filename contains only allowed characters
// Returns an error message if invalid, empty string if valid
func validateFileName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "Song name cannot be empty"
	}

	for _, r := range name {
		if !util.InFileName(r) {
			return fmt.Sprintf("Song name contains invalid character '%c'. Only letters, numbers, spaces, hyphens (-), underscores (_) and apostrophes (') are allowed.", r)
		}
	}

	if utf8.RuneCountInString(name) > maxSongName || len(name) > maxSongBytes {
		return "Song name is too long"
	}

	return ""
}

// updateLastMixedFile updates the last mixed file in configuration
func (s *JamCaptureService) updateLastMixedFile(filename string) error {
	s.configMutex.Lock()
	defer s.configMutex.Unlock()

	// Update the configuration
	s.cfg.Output.LastMixedFile = filename
	slog.Debug("Updated last mixed file", "filename", filename)
	return nil
}

// GetLatestMixedFile scans the recordings directory and returns the basename of
// the most recently modified audio file. Always scans so it reflects recordings
// made via the web GUI or any other client since the last restart.
func (s *JamCaptureService) GetLatestMixedFile() string {
	s.configMutex.RLock()
	dir := s.cfg.Output.Directory
	s.configMutex.RUnlock()

	if strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[2:])
		}
	}
	if dir == "" {
		return ""
	}
	latest, err := LatestAudioFile(dir)
	if err != nil {
		return ""
	}
	return filepath.Base(latest)
}

// LatestAudioFile returns the path of the newest mix in dir, whatever its
// format, or of the newest MKV when there is no mix. Subdirectories (the trash,
// a mix being written) are not searched.
func LatestAudioFile(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var latest string
	var latestTime time.Time
	var latestMixed bool
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		mixed := mixedExts[ext]
		if e.IsDir() || (!mixed && ext != ".mkv") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed meanwhile
		}
		if latest == "" || (mixed && !latestMixed) || (mixed == latestMixed && info.ModTime().After(latestTime)) {
			latest, latestTime, latestMixed = e.Name(), info.ModTime(), mixed
		}
	}
	if latest == "" {
		return "", fmt.Errorf("no audio files found in %s", dir)
	}
	return filepath.Join(dir, latest), nil
}

func (s *JamCaptureService) getOutputExtension() string {
	switch s.GetConfig().Output.Format {
	case "flac":
		return "flac"
	case "wav":
		return "wav"
	case "mp3":
		return "mp3"
	default:
		return "flac"
	}
}

// ===== BACKING TRACK SERVICE METHODS =====

// getBackingtracksDirectory returns the resolved backing tracks directory path
func (s *JamCaptureService) getBackingtracksDirectory() string {
	return s.GetConfig().BackingtracksDir()
}

// backingtrackExts are the formats a backing track can have.
var backingtrackExts = map[string]bool{".flac": true, ".wav": true, ".mp3": true}

func lowerExt(name string) string { return strings.ToLower(filepath.Ext(name)) }

// ListBackingtracks returns all backing tracks in the backingtracks directory
func (s *JamCaptureService) ListBackingtracks() ([]BackingtrackInfo, error) {
	s.backingtrackMutex.RLock()
	defer s.backingtrackMutex.RUnlock()
	return s.listBackingtracksLocked()
}

// listBackingtracksLocked is ListBackingtracks for a caller that holds
// backingtrackMutex.
func (s *JamCaptureService) listBackingtracksLocked() ([]BackingtrackInfo, error) {
	backingDir := s.getBackingtracksDirectory()

	// Create directory if it doesn't exist
	if err := os.MkdirAll(backingDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create backingtracks directory: %w", err)
	}

	// Read directory contents
	files, err := os.ReadDir(backingDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read backingtracks directory: %w", err)
	}

	config, err := s.readBackingtrackConfig()
	if err != nil {
		slog.Warn("Backing track settings ignored", "error", err)
		config = &BackingtrackConfig{}
	}

	var backingtracks []BackingtrackInfo

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		ext := lowerExt(file.Name())
		if !backingtrackExts[ext] {
			continue
		}
		settings, known := config.settingsOf(file.Name())
		link := settings.Link
		if !known || settings.validate() != nil { // edited by hand
			settings = defaultTrackSettings
		}
		if links.Check(link) != nil {
			link = "" // none, or one that must not reach a page
		}
		settings.Link = link

		filePath := filepath.Join(backingDir, file.Name())
		info, err := file.Info()
		if err != nil {
			slog.Warn("Failed to get file info", "file", file.Name(), "error", err)
			continue
		}

		backing := BackingtrackInfo{
			Name:         file.Name(),
			Path:         filePath,
			Size:         info.Size(),
			SizeHuman:    util.FormatBytes(info.Size()),
			ModTime:      info.ModTime(),
			ModTimeHuman: info.ModTime().Format("2006-01-02 15:04:05"),
			Extension:    strings.TrimPrefix(ext, "."),
			IsSelected:   file.Name() == config.SelectedBackingtrack,
			// The date makes another address for another content under the
			// same name (remix): an open page must not go on with the old one.
			StreamURL:   fmt.Sprintf("/api/backingtracks/stream/%s?v=%d", url.PathEscape(file.Name()), info.ModTime().UnixNano()),
			DownloadURL: "/api/backingtracks/download/" + url.PathEscape(file.Name()),
			Settings:    settings,
		}

		backingtracks = append(backingtracks, backing)
	}

	// Sort by modification time (newest first), but selected one goes to top
	sort.Slice(backingtracks, func(i, j int) bool {
		if backingtracks[i].IsSelected {
			return true
		}
		if backingtracks[j].IsSelected {
			return false
		}
		return backingtracks[i].ModTime.After(backingtracks[j].ModTime)
	})

	return backingtracks, nil
}

// GetSelectedBackingtrack returns the currently selected backing track
func (s *JamCaptureService) GetSelectedBackingtrack() (*BackingtrackInfo, error) {
	backingtracks, err := s.ListBackingtracks()
	if err != nil {
		return nil, err
	}

	for _, bt := range backingtracks {
		if bt.IsSelected {
			return &bt, nil
		}
	}

	return nil, nil // No backing track selected
}

// SetSelectedBackingtrack sets the selected backing track
func (s *JamCaptureService) SetSelectedBackingtrack(name string) error {
	if err := validateSafeFilename(name); err != nil {
		return err
	}

	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()

	backingDir := s.getBackingtracksDirectory()

	// Verify the file exists
	filePath := filepath.Join(backingDir, name)
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("backing track file not found: %s", name)
	}

	// Update configuration
	return s.selectBackingtrackLocked(name)
}

// selectBackingtrackLocked remembers the track REC plays, "" for none. The
// caller holds backingtrackMutex.
func (s *JamCaptureService) selectBackingtrackLocked(name string) error {
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) { c.SelectedBackingtrack = name })
}

// ConvertRecordingToBackingtrack copies a recording file to the backingtracks
// directory (the song keeps it) and selects it.
func (s *JamCaptureService) ConvertRecordingToBackingtrack(recordingName string) error {
	if err := validateSafeFilename(recordingName); err != nil {
		return err
	}

	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()

	// Source path (recording)
	srcPath := filepath.Join(s.GetConfig().Output.Directory, recordingName)

	// Verify source exists
	if _, err := os.Stat(srcPath); err != nil {
		return fmt.Errorf("recording file not found: %s", recordingName)
	}

	// Destination directory
	backingDir := s.getBackingtracksDirectory()

	// Create directory if it doesn't exist
	if err := os.MkdirAll(backingDir, 0755); err != nil {
		return fmt.Errorf("failed to create backingtracks directory: %w", err)
	}

	// Destination path (keep original filename)
	destPath := filepath.Join(backingDir, recordingName)

	if err := copyFile(srcPath, destPath); err != nil {
		return fmt.Errorf("failed to copy recording to backingtracks: %w", err)
	}

	slog.Info("Converted recording to backing track", "recording", recordingName, "dest", destPath)

	// Set as selected backing track, with the settings it had before it was turned off
	return s.updateBackingtrackConfig(func(c *BackingtrackConfig) {
		c.SelectedBackingtrack = recordingName
		if set, known := c.Removed[recordingName]; known {
			if _, has := c.Tracks[recordingName]; !has {
				c.Tracks[recordingName] = set
			}
			delete(c.Removed, recordingName)
		}
	})
}

// refreshBackingCopy replaces the backing track copied from a recording by its
// new mix, if there is one. The song stays the current backing track if it was.
func (s *JamCaptureService) refreshBackingCopy(mixed string) error {
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	dir, recordings := s.getBackingtracksDirectory(), s.GetConfig().Output.Directory
	exists := func(dir, file string) bool {
		_, err := os.Stat(filepath.Join(dir, file))
		return err == nil
	}
	newMix := filepath.Join(recordings, mixed)
	if exists(dir, mixed) {
		return copyFile(newMix, filepath.Join(dir, mixed))
	}
	// Mixed in another format before: the copy has the name of that older mix.
	base := strings.TrimSuffix(mixed, filepath.Ext(mixed))
	for ext := range mixedExts {
		old := base + ext
		if old == mixed || !exists(dir, old) || !exists(recordings, old) {
			continue
		}
		if err := copyFile(newMix, filepath.Join(dir, mixed)); err != nil {
			return err
		}
		if err := s.renameInBackingtrackConfig(map[string]string{old: mixed}); err != nil {
			return err
		}
		if _, err := moveToTrash(dir, old); err != nil {
			return err
		}
	}
	return nil
}

// copyFile copies src to dst through a temp file, so a failed copy never
// leaves a truncated backing track.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// Helper methods for backing track configuration

func (s *JamCaptureService) getBackingtrackConfigPath() string {
	backingDir := s.getBackingtracksDirectory()
	return filepath.Join(backingDir, "conf.yaml")
}

func (s *JamCaptureService) getSelectedBackingtrackName() (string, error) {
	config, err := s.readBackingtrackConfig()
	if err != nil {
		return "", err
	}
	return config.SelectedBackingtrack, nil // "" without a config file
}

// GetLastError returns the last error message (thread-safe)
func (s *JamCaptureService) GetLastError() string {
	s.lastErrorMutex.RLock()
	defer s.lastErrorMutex.RUnlock()
	return s.lastError
}

// setLastError sets the last error message (thread-safe)
func (s *JamCaptureService) setLastError(err string) {
	s.lastErrorMutex.Lock()
	defer s.lastErrorMutex.Unlock()
	s.lastError = err

	// Log all errors for debugging and monitoring
	slog.Error("Service error occurred", "error_message", err)
}

// clearLastError clears the last error message (thread-safe)
func (s *JamCaptureService) clearLastError() {
	s.lastErrorMutex.Lock()
	defer s.lastErrorMutex.Unlock()
	s.lastError = ""
}

// ===== MKV MIXING SERVICE METHODS =====

// ListMKVFiles returns a list of MKV files available for mixing
func (s *JamCaptureService) ListMKVFiles() ([]MKVFileInfo, error) {
	// Look for MKV files in the recordings directory where they are created
	recordingDir := s.GetConfig().Output.Directory

	// Create directory if it doesn't exist
	if err := os.MkdirAll(recordingDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create recordings directory: %w", err)
	}

	// Read directory
	files, err := os.ReadDir(recordingDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read recordings directory: %w", err)
	}

	var mkvFiles []MKVFileInfo
	for _, file := range files {
		if file.IsDir() {
			continue
		}

		// Only include MKV files
		ext := strings.ToLower(filepath.Ext(file.Name()))
		if ext != ".mkv" {
			continue
		}

		// Get file info
		filePath := filepath.Join(recordingDir, file.Name())
		info, err := file.Info()
		if err != nil {
			slog.Warn("Failed to get file info for MKV", "file", file.Name(), "error", err)
			continue
		}

		mkvInfo := MKVFileInfo{
			Name:         file.Name(),
			Path:         filePath,
			Size:         info.Size(),
			SizeHuman:    util.FormatBytes(info.Size()),
			ModTime:      info.ModTime(),
			ModTimeHuman: info.ModTime().Format("2006-01-02 15:04:05"),
			StreamURL:    "/api/backingtracks/stream/" + url.PathEscape(file.Name()),
			AnalyzeURL:   "/api/mix/analyze/" + url.PathEscape(file.Name()),
			DownloadURL:  "/api/files/download/" + url.PathEscape(file.Name()),
		}

		mkvFiles = append(mkvFiles, mkvInfo)
	}

	// Sort by modification time (newest first)
	sort.Slice(mkvFiles, func(i, j int) bool {
		return mkvFiles[i].ModTime.After(mkvFiles[j].ModTime)
	})

	return mkvFiles, nil
}

// AnalyzeMKVFile extracts track information from an MKV file using ffprobe
func (s *JamCaptureService) AnalyzeMKVFile(filename string) (*MKVAnalysis, error) {
	if err := validateSafeFilename(filename); err != nil {
		return nil, err
	}

	// Look for MKV files in the recordings directory where they are created
	recordingDir := s.GetConfig().Output.Directory
	filePath := filepath.Join(recordingDir, filename)

	return mix.AnalyzeMKVFile(filePath)
}

// MixWithTrackVolumes creates a custom mix using the specified track volumes
func (s *JamCaptureService) MixWithTrackVolumes(filename string, trackVolumes map[string]float64) error {
	// Remove .mkv extension to get the song name
	songName := strings.TrimSuffix(filename, ".mkv")
	if s.songInSession(songName) { // its file is not finished
		return ErrSongInSession
	}
	defer s.mixing(songName)()

	// Create mixer with current config
	mixer := mix.New(s.GetConfig())

	slog.Info("Starting custom mix", "filename", filename, "song_name", songName, "volumes", trackVolumes)

	// Use the new MixWithChannelVolumes method
	if err := mixer.MixWithChannelVolumes(songName, trackVolumes); err != nil {
		s.setLastError(fmt.Sprintf("Custom mix failed for %s: %v", filename, err))
		return fmt.Errorf("custom mix failed for %s: %w", filename, err)
	}

	slog.Info("Custom mix completed successfully", "filename", filename, "song_name", songName)

	s.mixed(songName)
	return nil
}

// MixWithTrackAndGlobalVolumes creates a custom mix using the specified track volumes and global volume
func (s *JamCaptureService) MixWithTrackAndGlobalVolumes(filename string, trackVolumes map[string]float64, globalVolume float64) error {
	// Remove .mkv extension to get the song name
	songName := strings.TrimSuffix(filename, ".mkv")
	if s.songInSession(songName) { // its file is not finished
		return ErrSongInSession
	}
	defer s.mixing(songName)()

	// Create mixer with current config
	mixer := mix.New(s.GetConfig())

	slog.Info("Starting custom mix with global volume", "filename", filename, "song_name", songName, "volumes", trackVolumes, "global_volume", globalVolume)

	// Use the new MixWithChannelAndGlobalVolumes method
	if err := mixer.MixWithChannelAndGlobalVolumes(songName, trackVolumes, globalVolume); err != nil {
		s.setLastError(fmt.Sprintf("Custom mix with global volume failed for %s: %v", filename, err))
		return fmt.Errorf("custom mix with global volume failed for %s: %w", filename, err)
	}

	slog.Info("Custom mix with global volume completed successfully", "filename", filename, "song_name", songName)
	s.saveMix(filename, MixSettings{Tracks: trackVolumes, Global: globalVolume})

	s.mixed(songName)
	return nil
}
