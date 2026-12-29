package audio

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/util"
)

// PipeWireRecorder implements the Recorder interface using PipeWire/JACK
type PipeWireRecorder struct {
	cfg       *config.Config
	logWriter io.Writer

	// PipeWire components
	pipewire  *PipeWire
	listNodes func() ([]OutputNode, error) // playing output nodes (tests inject)
	links     linker                       // pw-link (tests inject)
	// connectInstruments links the instruments (linkInstruments; tests inject)
	connectInstruments func([]portLink, <-chan struct{})
	monitorInterval    time.Duration // how often their links are checked
	portTimeout        time.Duration // for the inputs of FFmpeg to appear
	breakReason        string        // why this recorder ended the take itself
	// levelsDir holds the per-channel level files of the signal lights ("" when
	// off) and meter reads them (nil when off); both guarded by mutex
	levelsDir string
	meter     *levelMeter

	// channels are the session's channels: the profile's, with instruments
	// recognised live resolved to their ports (guarded by mutex)
	channels []config.Channel
	// backing is the backing track's live state (guarded by backingMu, taken
	// before mutex, never while holding it)
	backingMu sync.Mutex
	backing   *backingState

	// Recording state
	mutex sync.RWMutex
	// lookPath finds a program in PATH: exec.LookPath, replaced in tests
	lookPath func(string) (string, error)
	// failure says why the recording started on its own (sources ready) failed
	failure     string
	status      Status
	session     *SessionInfo
	isRecording bool
	stopChan    chan struct{}

	// FFmpeg process
	ffmpeg   *ffmpegProcess
	onBroken func(Broken)
	letSleep func() // from keepAwake, during a take
	// stdoutBuf and stderrBuf are filled by the readOutput goroutines while
	// FFmpeg runs, and read when it stops: outputMu guards both.
	outputMu  sync.Mutex
	stdoutBuf strings.Builder
	stderrBuf strings.Builder
	xrunCount int32 // accessed atomically

	// Source monitoring
	sourceMonitorStop chan struct{}
	startedAt         time.Time     // of the recording
	recordAnyway      chan struct{} // tells it not to wait for the missing instruments

	// Channel status cache, guarded by its own mutex (not r.mutex) so that
	// scanning channel status never has to hold the state lock while shelling
	// out to pw-link.
	channelStatusMu        sync.RWMutex
	channelStatusCache     map[string]string
	channelStatusCacheTime time.Time
}

// NewPipeWireRecorder creates a new PipeWire-based recorder
func NewPipeWireRecorder(cfg *config.Config, logWriter io.Writer) *PipeWireRecorder {
	if logWriter == nil {
		logWriter = io.Discard
	}

	pw := NewPipeWire()
	r := &PipeWireRecorder{
		cfg:       cfg,
		logWriter: logWriter,
		pipewire:  pw,
		listNodes: ListOutputNodes,
		links:     pwLinker{pw},
		status:    StatusStandby,
		lookPath:  exec.LookPath,
	}
	r.connectInstruments = r.linkInstruments
	r.monitorInterval = 3 * time.Second
	r.portTimeout = 10 * time.Second
	return r
}

// StartReady transitions from STANDBY to READY state
func (r *PipeWireRecorder) StartReady(songName string) error {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.status != StatusStandby && r.status != StatusError {
		return fmt.Errorf("can only start ready from standby or error state, current: %s", r.status)
	}
	r.failure = ""
	r.breakReason = ""
	if err := r.missingProgram(); err != nil {
		return err
	}

	if songName == "" {
		return fmt.Errorf("song name is required")
	}
	if r.anotherRecords() {
		return fmt.Errorf("another JamCapture is already recording: stop it first. If you cannot find it, restart the computer")
	}
	if len(r.cfg.Channels) == 0 {
		return fmt.Errorf("nothing to record: this profile has no instrument, and its backing track is off")
	}

	// Create output directory
	if err := os.MkdirAll(r.cfg.Output.Directory, 0755); err != nil {
		r.status = StatusError
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// Prepare session info
	cleanName := util.CleanFileName(songName)
	outputFile := filepath.Join(r.cfg.Output.Directory, cleanName+".mkv")

	enabledChannels := r.cfg.Channels
	channelNames := make([]string, len(enabledChannels))
	for i, ch := range enabledChannels {
		channelNames[i] = fmt.Sprintf("%s:[%s]", ch.Name, strings.Join(ch.Sources, ","))
	}

	// Validate sources before transitioning to READY state
	if r.hasDuplicateSources() {
		r.status = StatusError
		// Start monitoring even in error state so we can auto-recover when duplicates are resolved
		r.startSourceMonitoring()
		return fmt.Errorf("duplicate audio sources detected - please close conflicting applications before starting recording")
	}

	r.channels = append([]config.Channel(nil), r.cfg.Channels...)
	r.session = &SessionInfo{
		SongName:     songName,
		StartTime:    time.Now(),
		OutputFile:   outputFile,
		ChannelCount: len(enabledChannels),
		ChannelNames: channelNames,
	}

	r.status = StatusReady

	// Start automatic source monitoring
	r.startSourceMonitoring()

	slog.Info("PipeWire ready state activated", "song", songName, "channels", len(enabledChannels))
	return nil
}

// anotherRecords reports whether FFmpeg already records for a JamCapture. The
// ports of a take just stopped may last a moment.
func (r *PipeWireRecorder) anotherRecords() bool {
	for try := 0; try < 4; try++ {
		if try > 0 {
			time.Sleep(250 * time.Millisecond)
		}
		if !r.pipewire.portExists(inputPort(1)) {
			return false
		}
	}
	return true
}

// StartRecording begins recording from READY state
func (r *PipeWireRecorder) StartRecording() error {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.status != StatusReady {
		return fmt.Errorf("can only start recording from ready state, current: %s", r.status)
	}

	if r.session == nil {
		return fmt.Errorf("no session prepared, call StartReady first")
	}

	// Update channel status cache before starting
	r.scanChannelStatus()

	// Remove existing output file
	os.Remove(r.session.OutputFile)

	// Build and start FFmpeg command
	enabledChannels := append([]config.Channel(nil), r.channels...)
	if len(enabledChannels) == 0 {
		enabledChannels = append(enabledChannels, r.cfg.Channels...)
	}
	if err := r.buildAndStartFFmpeg(enabledChannels, r.session.OutputFile); err != nil {
		r.status = StatusError
		return fmt.Errorf("failed to start FFmpeg: %w", err)
	}

	r.isRecording = true
	r.status = StatusRecording
	// Told from the first second; linkInstruments keeps it up to date.
	r.session.NotConnected, r.session.WaitingFor = r.session.WaitingFor, nil

	slog.Info("PipeWire recording started", "song", r.session.SongName, "channels", len(enabledChannels))

	// Start background goroutine to monitor FFmpeg and handle connections
	r.stopChan = make(chan struct{})
	go r.recordingWorker(enabledChannels, r.stopChan)
	r.startedAt = time.Now()
	go r.watchFFmpeg(r.ffmpeg, r.startedAt)
	r.letSleep = keepAwake()

	return nil
}

// recordingWorker handles the recording process in background
func (r *PipeWireRecorder) recordingWorker(enabledChannels []config.Channel, stop <-chan struct{}) {
	time.Sleep(1 * time.Second)

	// Wait for the single JACK client to register its first port
	firstPort := "jamcapture_rec:input_1"
	if err := r.waitForSpecificPort(firstPort, r.portTimeout); err != nil {
		slog.Error("FFmpeg JACK client did not appear", "port", firstPort, "error", err)
		r.giveUp("it could not reach the sound card", stop)
		return
	}

	r.linkAndMeter(enabledChannels, stop)

	// Wait for recording to be stopped
	<-stop
}

// ErrNothingRecorded is returned by a STOP that came before the first sound
// was written: the session is over, without a take.
var ErrNothingRecorded = errors.New("nothing was recorded yet")

// atOnce is how soon a STOP finds no file yet, on a slow computer too.
const atOnce = 3 * time.Second

// giveUp ends a take that records nothing: watchFFmpeg then sees it broken.
func (r *PipeWireRecorder) giveUp(reason string, stop <-chan struct{}) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if closed(stop) || r.ffmpeg == nil {
		return
	}
	r.breakReason = reason
	r.ffmpeg.cmd.Process.Kill()
}

func closed(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

// linkAndMeter reads the signal lights' levels until stop is closed, then
// links the session's ports. The levels come first: an instrument whose links
// retry for seconds must not keep the lights of the others grey.
func (r *PipeWireRecorder) linkAndMeter(enabledChannels []config.Channel, stop <-chan struct{}) {
	r.mutex.RLock()
	meter := r.meter
	r.mutex.RUnlock()
	if meter != nil {
		go pollLevels(meter, stop)
	}

	r.linkSession(enabledChannels, stop)
}

// linkSession starts the live backing linking, then links the instruments.
// The backing goes first: an instrument whose links fail retries for
// seconds, and the backing track must not wait for it.
func (r *PipeWireRecorder) linkSession(enabledChannels []config.Channel, stop <-chan struct{}) {
	// Backing track: whatever known app plays, linked live
	for _, ch := range enabledChannels {
		if ch.Role == "backing" {
			go r.backingWorker(stop)
			break
		}
	}

	r.connectInstruments(r.buildConnectionMap(enabledChannels), stop)
}

// missesBeforeTelling is how many checks in a row must fail before the
// musician is told: a single one may only be a busy computer.
const missesBeforeTelling = 2

// linkInstruments links the instruments' fixed ports once, with retries,
// then watches them with connectionMonitor until stop.
// The ones known to be missing are left to the watch: retrying them would make
// the others wait, and lose their first seconds.
func (r *PipeWireRecorder) linkInstruments(connections []portLink, stop <-chan struct{}) {
	misses := make([]int, len(connections))
	var missing []string
	r.mutex.RLock()
	if r.session != nil {
		missing = append(missing, r.session.NotConnected...)
	}
	r.mutex.RUnlock()
	for i, c := range connections {
		if c.source == "" || slices.Contains(missing, c.channel) {
			misses[i] = missesBeforeTelling
		}
	}
	for i, c := range connections {
		if closed(stop) {
			return
		}
		if misses[i] > 0 {
			continue
		}
		if err := r.pipewire.ConnectPortsWithRetry(c.source, c.dest); err != nil {
			slog.Error("Failed to connect source", "source", c.source, "dest", c.dest, "error", err)
			misses[i] = missesBeforeTelling // it was tried several times
			r.tellNotConnected(connections, misses, stop)
		} else {
			slog.Info("Connected source", "source", c.source, "dest", c.dest)
		}
	}
	go r.connectionMonitor(connections, misses, stop)
}

// tellNotConnected gives the session the instruments that are not recorded.
func (r *PipeWireRecorder) tellNotConnected(connections []portLink, misses []int, stop <-chan struct{}) {
	var names []string
	for i, c := range connections {
		if misses[i] >= missesBeforeTelling && !slices.Contains(names, c.channel) {
			names = append(names, c.channel)
		}
	}
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.session != nil && !closed(stop) {
		r.session.NotConnected = names
	}
}

// Stop ends the current recording session
func (r *PipeWireRecorder) Stop() error {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.status != StatusRecording {
		return fmt.Errorf("no recording in progress")
	}

	slog.Debug("Stopping PipeWire recording...")

	// Stop source monitoring
	r.stopSourceMonitoring()

	r.isRecording = false
	if r.stopChan != nil {
		close(r.stopChan)
	}

	// Stop FFmpeg process
	err := r.stopFFmpeg()
	r.endOfTake()
	r.removeLevelsDir()
	if err != nil {
		r.status = StatusError
		return fmt.Errorf("failed to stop FFmpeg: %w", err)
	}

	// Validate output file
	if err := r.validateOutputFile(); err != nil {
		if time.Since(r.startedAt) < atOnce {
			os.Remove(r.session.OutputFile) // empty: it would be listed as a song
			r.status = StatusStandby
			r.session = nil
			return ErrNothingRecorded
		}
		r.status = StatusError
		return err
	}

	// Drop the session on the way back to STANDBY: leaving it behind makes the
	// web UI keep displaying the finished take as if it were still running.
	outputFile := r.session.OutputFile
	r.status = StatusStandby
	r.session = nil
	slog.Debug("PipeWire recording completed successfully", "output", outputFile)

	return nil
}

// CancelReady cancels ready state and returns to STANDBY
func (r *PipeWireRecorder) CancelReady() error {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.status != StatusReady {
		return fmt.Errorf("can only cancel from ready state, current: %s", r.status)
	}

	r.stopSourceMonitoring()

	r.status = StatusStandby
	r.session = nil
	slog.Debug("PipeWire ready state cancelled, returned to standby")

	return nil
}

// RecordAnyway starts the session that waits for instruments without them.
// Those that come during the take join it.
func (r *PipeWireRecorder) RecordAnyway() error {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.status != StatusReady {
		return fmt.Errorf("no recording is waiting to start")
	}
	select {
	case r.recordAnyway <- struct{}{}:
	default: // asked already
	}
	return nil
}

// GetStatus returns the current status and session info
func (r *PipeWireRecorder) GetStatus() (Status, *SessionInfo) {
	r.mutex.RLock()
	defer r.mutex.RUnlock()

	var sessionCopy *SessionInfo
	if r.session != nil {
		sessionCopy = &SessionInfo{
			SongName:     r.session.SongName,
			StartTime:    r.session.StartTime,
			OutputFile:   r.session.OutputFile,
			ChannelCount: r.session.ChannelCount,
			ChannelNames: append([]string(nil), r.session.ChannelNames...),
			BackingApps:  append([]string(nil), r.session.BackingApps...),
			WaitingFor:   append([]string(nil), r.session.WaitingFor...),
			NotConnected: append([]string(nil), r.session.NotConnected...),
		}
		if r.status == StatusRecording && r.meter != nil {
			sessionCopy.Signal = r.meter.signal(time.Now())
		}
	}

	return r.status, sessionCopy
}

// channelStatusTTL is how long a channel scan answers at rest. Each open
// page polls /sources every 2 s, and a scan runs pw-link per source.
const channelStatusTTL = 3 * time.Second

// GetChannelStatus returns the availability status of configured channels
func (r *PipeWireRecorder) GetChannelStatus() map[string]string {
	r.mutex.RLock()
	recording := r.status == StatusRecording
	r.mutex.RUnlock()

	// While recording, return the cached status rather than re-scanning
	// (which would shell out to pw-link mid-recording); at rest, a recent one.
	r.channelStatusMu.RLock()
	cache := r.channelStatusCache
	fresh := time.Since(r.channelStatusCacheTime) < channelStatusTTL
	r.channelStatusMu.RUnlock()
	if cache != nil && (recording || fresh) {
		return cache
	}

	return r.scanChannelStatus()
}

// scanChannelStatus scans and caches channel status
func (r *PipeWireRecorder) scanChannelStatus() map[string]string {
	status := make(map[string]string)

	var nodes []OutputNode
	nodesListed := false
	for _, channel := range r.cfg.Channels {
		channelAvailable := true
		channelHasDuplicates := false

		// The backing track is optional: never shown as missing
		if channel.Role == "backing" {
			status[channel.Name] = "available"
			continue
		}
		// An instrument recognised live is available when its app is there
		if len(channel.Match) > 0 {
			if !nodesListed {
				nodes, _ = r.listNodes()
				nodesListed = true
			}
			status[channel.Name] = "unavailable"
			if criteria, err := config.ParseCriteria(channel.Match); err == nil && len(MatchNodes(nodes, criteria)) > 0 {
				status[channel.Name] = "available"
			}
			continue
		}

		for _, source := range channel.Sources {
			if source != "" && source != "disabled" {
				if err := r.pipewire.ValidatePort(source); err != nil {
					channelAvailable = false
					// Check if error is due to duplicates
					if strings.Contains(err.Error(), "duplicate sources detected") {
						channelHasDuplicates = true
						slog.Error("Channel source has duplicates", "channel", channel.Name, "source", source, "error", err)
					} else {
						slog.Debug("Channel source unavailable", "channel", channel.Name, "source", source, "error", err)
					}
					break
				}
			}
		}

		if channelHasDuplicates {
			status[channel.Name] = "duplicate"
		} else if channelAvailable {
			status[channel.Name] = "available"
		} else {
			status[channel.Name] = "unavailable"
		}
	}

	r.channelStatusMu.Lock()
	r.channelStatusCache = status
	r.channelStatusCacheTime = time.Now()
	r.channelStatusMu.Unlock()

	return status
}

// Cleanup cleans up PipeWire resources
func (r *PipeWireRecorder) Cleanup() error {
	// Same lock as Stop, so FFmpeg is never killed and waited for twice.
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.ffmpeg != nil {
		r.ffmpeg.cmd.Process.Kill()
		<-r.ffmpeg.done
		r.ffmpeg = nil
	}
	r.endOfTake()

	r.removeLevelsDir()

	slog.Debug("PipeWire recorder cleaned up")
	return nil
}

// removeLevelsDir deletes the signal lights' level files once FFmpeg is gone.
func (r *PipeWireRecorder) removeLevelsDir() {
	if r.levelsDir != "" {
		os.RemoveAll(r.levelsDir)
		r.levelsDir = ""
	}
	r.meter = nil
}

// buildAndStartFFmpeg constructs and starts the FFmpeg command for PipeWire recording.
// Uses a single JACK client (jamcapture_rec) with all channels multiplexed to avoid
// xruns caused by multiple simultaneous JACK clients.
func (r *PipeWireRecorder) buildAndStartFFmpeg(channels []config.Channel, outputFile string) error {
	// FFmpeg's JACK input copies a fixed number of frames per cycle — the
	// buffer size seen at registration — and never follows a quantum change.
	// If the graph then runs at a larger quantum (e.g. a Chrome stream asking
	// for 512), only the first frames of each cycle are captured and the take
	// comes out chopped. Pinning the quantum for this client keeps the two
	// in sync for the whole recording.
	bufferSize := r.cfg.Audio.BufferSize
	if bufferSize <= 0 {
		bufferSize = defaultQuantum()
	}
	quantum := fmt.Sprintf("%d/%d", bufferSize, r.cfg.Audio.SampleRate)
	env := append(os.Environ(),
		"PIPEWIRE_QUANTUM="+quantum,
		"PIPEWIRE_LATENCY="+quantum,
	)
	slog.Debug("Pinning PipeWire quantum for FFmpeg", "quantum", quantum)

	args, levelsDir := r.recordingArgs(channels, outputFile)
	r.levelsDir = levelsDir
	r.meter = nil
	if levelsDir != "" {
		names := make([]string, len(channels))
		for i, ch := range channels {
			names[i] = ch.Name
		}
		r.meter = newLevelMeter(levelsDir, names)
	}

	slog.Info("Starting PipeWire FFmpeg", "command", strings.Join(args, " "))

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = env
	return r.startFFmpeg(cmd)
}

// ffmpegProcess is a running FFmpeg. Once done is closed, state and err tell
// how it ended; once read is closed, its output is all there.
type ffmpegProcess struct {
	cmd   *exec.Cmd
	done  chan struct{}
	read  chan struct{}
	state *os.ProcessState
	err   error
}

// startFFmpeg starts the process, reads its output and waits for its end.
// Ctrl+C or a closed terminal reach JamCapture only, which ends the take in
// order. If JamCapture dies, stopWithJamCapture ends the take instead.
func (r *PipeWireRecorder) startFFmpeg(cmd *exec.Cmd) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start FFmpeg: %w", err)
	}

	// What the FFmpeg of the last recording said is not about this one.
	r.outputMu.Lock()
	r.stdoutBuf.Reset()
	r.stderrBuf.Reset()
	r.outputMu.Unlock()
	p := &ffmpegProcess{cmd: cmd, done: make(chan struct{}), read: make(chan struct{})}
	r.ffmpeg = p
	stopWithJamCapture(p)
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		r.readOutput(stdout, &r.stdoutBuf, "stdout")
	}()
	go func() {
		defer readers.Done()
		r.readOutput(stderr, &r.stderrBuf, "stderr")
	}()
	go func() {
		readers.Wait()
		close(p.read)
	}()
	go func() {
		// Not cmd.Wait, which would close the pipes on the last messages.
		p.state, p.err = cmd.Process.Wait()
		close(p.done)
	}()
	return nil
}

// stopWithJamCapture has FFmpeg stopped as STOP does if JamCapture dies, even
// by a crash: the file is complete, and nothing goes on recording unseen. A
// small shell waits for the end of its input, which only JamCapture holds.
// Not Pdeathsig: it can send several signals, one for each thread that ends,
// and from the second one FFmpeg leaves the file unfinished.
func stopWithJamCapture(p *ffmpegProcess) {
	watch := exec.Command("sh", "-c", `read -r _; kill -INT "$1"`, "sh", strconv.Itoa(p.cmd.Process.Pid))
	watch.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	_, err := watch.StdinPipe()
	if err == nil {
		err = watch.Start()
	}
	if err != nil {
		slog.Warn("The recording would go on after a crash of JamCapture", "error", err)
		return
	}
	go func() {
		<-p.done
		watch.Process.Kill() // before its input is closed: the number of FFmpeg may be taken again
		watch.Wait()
	}()
}

// recordingArgs builds the FFmpeg command line of a recording: one JACK client
// with every input, one MKV track per channel and, when FFmpeg accepts it, the
// metering branch of the signal lights. levelsDir is "" without metering.
func (r *PipeWireRecorder) recordingArgs(channels []config.Channel, outputFile string) (args []string, levelsDir string) {
	// Compute per-channel source counts and global offsets
	totalInputs := 0
	offsets := make([]int, len(channels))
	srcCounts := make([]int, len(channels))
	for i, ch := range channels {
		count := channelInputs(ch)
		offsets[i] = totalInputs
		srcCounts[i] = count
		totalInputs += count
	}

	args = []string{"pw-jack", "ffmpeg", "-nostats"} // no progress in its messages

	// Single JACK client with all inputs combined
	args = append(args,
		"-f", "jack",
		"-channels", strconv.Itoa(totalInputs),
		"-i", "jamcapture_rec",
	)
	args = append(args, "-ar", strconv.Itoa(r.cfg.Audio.SampleRate))

	// filter_complex: split N-channel input into individual streams, merge stereo pairs
	filterParts, mapLabels := buildFilterComplex(channels, offsets, srcCounts, totalInputs)

	var discarded []string // arguments of the output of the metering branches
	// Signal lights: a metering branch per channel, only if FFmpeg runs it
	if dir, err := os.MkdirTemp("", "jamcapture-levels-"); err != nil {
		slog.Warn("Signal lights off: no levels directory", "error", err)
	} else {
		meterParts, recLabels, meterLabels := meterFilters(mapLabels, dir, r.cfg.Audio.SampleRate)
		withMeter := append(append([]string(nil), filterParts...), meterParts...)
		if err := checkGraph(totalInputs, r.cfg.Audio.SampleRate, strings.Join(withMeter, ";"), slices.Concat(recLabels, meterLabels)); err != nil {
			slog.Warn("Signal lights off: FFmpeg refused the metering branch, recording without it", "error", err)
			os.RemoveAll(dir)
		} else {
			filterParts, mapLabels, levelsDir = withMeter, recLabels, dir
			discarded = nullOutput(meterLabels)
		}
	}

	if len(filterParts) > 0 {
		args = append(args, "-filter_complex", strings.Join(filterParts, ";"))
	}

	for i, channel := range channels {
		args = append(args, "-map", mapLabels[i])
		args = append(args, fmt.Sprintf("-metadata:s:a:%d", i), "title="+channel.Name)
	}

	// Always lossless: output.format is the format of the mix
	args = append(args, "-c:a", "flac",
		// Written every second, not when a buffer is full: a crash costs a second
		"-flush_packets", "1", "-cluster_time_limit", "1000",
		"-y", outputFile)
	return append(args, discarded...), levelsDir
}

// buildFilterComplex generates the -filter_complex string and per-channel map labels
// for a single N-channel JACK input.
//
// Strategy: asplit=N duplicates the stream N times (one copy per source port);
// pan=mono|c0=cN extracts channel N from each copy by position, which works
// regardless of the channel layout name (avoids the '20c' layout parse error in
// FFmpeg 6.1). Stereo pairs are extracted as two mono streams then amerge'd.
func buildFilterComplex(channels []config.Channel, offsets, srcCounts []int, total int) (parts []string, mapLabels []string) {
	// One split copy per source port
	splitLabels := make([]string, total)
	for i := 0; i < total; i++ {
		splitLabels[i] = fmt.Sprintf("[s%d]", i)
	}
	parts = append(parts, fmt.Sprintf("[0:a]asplit=%d%s", total, strings.Join(splitLabels, "")))

	stereoIdx := 0
	for i := range channels {
		if srcCounts[i] == 2 {
			lLabel := fmt.Sprintf("[l%d]", stereoIdx)
			rLabel := fmt.Sprintf("[r%d]", stereoIdx)
			mergeLabel := fmt.Sprintf("[stereo_%d]", stereoIdx)
			parts = append(parts, fmt.Sprintf("%span=mono|c0=c%d%s", splitLabels[offsets[i]], offsets[i], lLabel))
			parts = append(parts, fmt.Sprintf("%span=mono|c0=c%d%s", splitLabels[offsets[i]+1], offsets[i]+1, rLabel))
			parts = append(parts, fmt.Sprintf("%s%samerge=inputs=2%s", lLabel, rLabel, mergeLabel))
			mapLabels = append(mapLabels, mergeLabel)
			stereoIdx++
		} else {
			outLabel := fmt.Sprintf("[ch%d]", offsets[i])
			parts = append(parts, fmt.Sprintf("%span=mono|c0=c%d%s", splitLabels[offsets[i]], offsets[i], outLabel))
			mapLabels = append(mapLabels, outLabel)
		}
	}
	return
}

// readOutput reads from a pipe and buffers output
func (r *PipeWireRecorder) readOutput(pipe io.ReadCloser, buffer *strings.Builder, label string) {
	scanner := bufio.NewScanner(pipe)
	scanner.Split(splitMessages)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		r.outputMu.Lock()
		buffer.WriteString(line + "\n")
		r.outputMu.Unlock()
		if strings.Contains(strings.ToLower(line), "xrun") {
			count := atomic.AddInt32(&r.xrunCount, 1)
			slog.Error("Audio xrun detected", "count", count, "detail", line)
		} else {
			slog.Debug("FFmpeg output", "stream", label, "line", line)
		}
	}
	io.Copy(io.Discard, pipe) // after a line too long for the scanner
	pipe.Close()
}

// splitMessages cuts at the end of a line, and at the carriage return FFmpeg
// writes between two progress reports.
func splitMessages(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// endOfTake lets the computer sleep again. The caller holds r.mutex.
func (r *PipeWireRecorder) endOfTake() {
	if r.letSleep != nil {
		r.letSleep()
		r.letSleep = nil
	}
}

// stopFFmpeg stops the FFmpeg process. The caller holds r.mutex.
func (r *PipeWireRecorder) stopFFmpeg() error {
	p := r.ffmpeg
	if p == nil {
		return nil
	}
	r.ffmpeg = nil

	slog.Debug("Sending SIGINT to FFmpeg process")
	if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
		slog.Debug("Failed to send interrupt to FFmpeg, falling back to SIGKILL", "error", err)
		p.cmd.Process.Kill()
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		slog.Warn("FFmpeg did not exit within timeout, force killing")
		p.cmd.Process.Kill()
		<-p.done
		return nil
	}
	if p.err != nil {
		return fmt.Errorf("FFmpeg process failed: %w", p.err)
	}
	// 255: interrupted, the file is complete.
	switch text := p.state.String(); {
	case p.state.Success(), p.state.ExitCode() == 255, text == "signal: interrupt", text == "signal: killed":
		slog.Debug("FFmpeg exited", "state", text)
		return nil
	default:
		r.outputMu.Lock()
		slog.Debug("FFmpeg stderr", "output", r.stderrBuf.String())
		r.outputMu.Unlock()
		return fmt.Errorf("FFmpeg process failed: %s", text)
	}
}

// Broken tells about a recording that stopped without being asked.
type Broken struct {
	Song string
	Kept bool // there is a file with what was recorded
}

// OnBroken sets what to call, without any lock, when a recording breaks.
func (r *PipeWireRecorder) OnBroken(f func(Broken)) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.onBroken = f
}

// watchFFmpeg waits for the end of FFmpeg: unless STOP asked for it, the
// recording is broken. It ends in ERROR, with what was recorded kept.
func (r *PipeWireRecorder) watchFFmpeg(p *ffmpegProcess, started time.Time) {
	<-p.done
	lasted := time.Since(started)
	select { // its last words say why
	case <-p.read:
	case <-time.After(time.Second):
	}

	r.mutex.Lock()
	if r.ffmpeg != p || r.status != StatusRecording {
		r.mutex.Unlock()
		return
	}
	r.ffmpeg = nil
	r.endOfTake()
	r.stopSourceMonitoring()
	r.isRecording = false
	if r.stopChan != nil {
		close(r.stopChan)
	}
	r.removeLevelsDir()
	broken := Broken{Song: r.session.SongName, Kept: r.validateOutputFile() == nil}
	if !broken.Kept {
		os.Remove(r.session.OutputFile) // empty: it would be listed as a song
	}
	r.outputMu.Lock()
	output := r.stderrBuf.String()
	r.outputMu.Unlock()
	r.failure = breakText(lasted, r.breakReason, output, broken.Kept)
	r.status = StatusError
	r.session = nil
	tell := r.onBroken
	slog.Error("The recording broke", "song", broken.Song, "kept", broken.Kept, "state", p.state, "error", p.err, "ffmpeg", lastLines(output, 5))
	r.mutex.Unlock()

	if tell != nil {
		tell(broken)
	}
}

// breakText says what happened to a recording, for a musician.
func breakText(lasted time.Duration, reason, output string, kept bool) string {
	seconds := int(lasted.Seconds())
	text := fmt.Sprintf("it stopped by itself after %d:%02d", seconds/60, seconds%60)
	if reason != "" {
		text = reason
	}
	if strings.Contains(output, "No space left on device") {
		text += ", the disk is full"
	}
	if kept {
		return text + ". What was recorded is kept."
	}
	return text + ". Nothing could be kept."
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], " | ")
}

// validateOutputFile validates the created output file
func (r *PipeWireRecorder) validateOutputFile() error {
	if r.session == nil {
		return fmt.Errorf("no session info available")
	}

	fileInfo, err := os.Stat(r.session.OutputFile)
	if err != nil {
		return fmt.Errorf("recording file not found: %s", r.session.OutputFile)
	}

	if fileInfo.Size() < 1024 {
		return fmt.Errorf("recording failed: file too small (%d bytes)", fileInfo.Size())
	}

	slog.Debug("PipeWire output file validated", "size", fileInfo.Size())
	return nil
}

// startSourceMonitoring monitors source availability and auto-transitions to RECORDING
func (r *PipeWireRecorder) startSourceMonitoring() {
	r.stopSourceMonitoring() // the one of a session that failed
	stop := make(chan struct{})
	r.sourceMonitorStop = stop
	recordAnyway := make(chan struct{}, 1)
	r.recordAnyway = recordAnyway
	// A check takes time: its session may be over, and another one begun.
	over := func() bool {
		select {
		case <-stop:
			return true
		default:
			return false
		}
	}

	go func() {
		r.mutex.RLock()
		currentStatus := r.status
		r.mutex.RUnlock()
		slog.Debug("PipeWire source monitoring started", "current_status", currentStatus)

		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()

		// The musician may take a while to plug in or to answer: check less often then.
		slowDown := time.After(30 * time.Second)

		for {
			anyway := false
			select {
			case <-stop:
				slog.Info("PipeWire source monitoring stopped")
				return

			case <-slowDown:
				ticker.Reset(2 * time.Second)
				r.mutex.Lock()
				failed := !over() && r.status == StatusError
				if failed {
					r.status = StatusStandby
					r.session = nil
				}
				r.mutex.Unlock()
				if failed {
					return
				}
				continue

			case <-recordAnyway:
				anyway = true

			case <-ticker.C:
			}

			r.mutex.RLock()
			currentStatus := r.status
			r.mutex.RUnlock()

			if currentStatus == StatusError {
				if r.hasDuplicateSources() {
					slog.Debug("PipeWire duplicates still detected while in ERROR state - continuing monitoring")
					continue
				}
				slog.Info("PipeWire duplicate sources resolved - recovering from ERROR to STANDBY")
				r.mutex.Lock()
				if !over() {
					r.status = StatusStandby
					r.session = nil
				}
				r.mutex.Unlock()
				return
			}

			if !r.checkAllSourcesAvailable() && !anyway {
				continue
			}
			r.mutex.RLock()
			ready := r.status == StatusReady && !over()
			r.mutex.RUnlock()
			if !ready {
				return // cancelled, or recording already
			}
			slog.Info("Starting the recording", "without_missing_instruments", anyway)
			if err := r.StartRecording(); err != nil {
				slog.Error("Failed to auto-start PipeWire recording", "error", err)
				r.mutex.Lock()
				if !over() { // not cancelled meanwhile
					r.status = StatusError
					r.failure = err.Error()
				}
				r.mutex.Unlock()
			}
			return
		}
	}()
}

// requiredPrograms are the programs a recording runs, with the packages that
// provide them on each distribution.
var requiredPrograms = []struct{ name, packages string }{
	{"pw-jack", "PipeWire's JACK support: pipewire-jack on Ubuntu, Debian and Arch, pipewire-jack-audio-connection-kit on Fedora"},
	{"ffmpeg", "ffmpeg (ffmpeg-free on Fedora)"},
	{"pw-link", "the PipeWire tools: pipewire-bin on Ubuntu and Debian, pipewire-utils on Fedora, pipewire on Arch"},
}

// missingProgram explains which program a recording needs is not installed, or returns nil.
func (r *PipeWireRecorder) missingProgram() error {
	for _, p := range requiredPrograms {
		if _, err := r.lookPath(p.name); err != nil {
			return fmt.Errorf("%s is not installed. Install %s, then press REC again (https://github.com/AudioLibreLab/JamCapture#install)", p.name, p.packages)
		}
	}
	return nil
}

// LastFailure says why the recording that started on its own failed, "" if it did not.
func (r *PipeWireRecorder) LastFailure() string {
	r.mutex.RLock()
	defer r.mutex.RUnlock()
	return r.failure
}

// stopSourceMonitoring tells the source monitoring goroutine to end. It does
// not wait for it: the caller holds r.mutex, which a check under way needs.
func (r *PipeWireRecorder) stopSourceMonitoring() {
	if r.sourceMonitorStop != nil {
		close(r.sourceMonitorStop)
		r.sourceMonitorStop = nil
	}
}

// checkAllSourcesAvailable resolves the instruments recognised live and
// validates every instrument's sources; the names of the instruments not
// ready yet go to the session's WaitingFor. The backing track never blocks:
// without any instrument, only what the computer plays is recorded.
func (r *PipeWireRecorder) checkAllSourcesAvailable() bool {
	channels, missing := r.resolveInstruments()
	waiting := append([]string(nil), missing...)
	hasDuplicates := false

	for _, channel := range channels {
		if channel.Role == "backing" {
			continue
		}
		if len(channel.Match) > 0 {
			continue // resolved from the live node list, or already missing
		}
		hasSources := false
		ok := true
		for _, source := range channel.Sources {
			if source == "" || source == "disabled" {
				continue
			}
			hasSources = true
			if err := r.pipewire.ValidatePort(source); err != nil {
				if strings.Contains(err.Error(), "duplicate sources detected") {
					hasDuplicates = true
					slog.Debug("PipeWire duplicate sources detected", "channel", channel.Name, "source", source, "error", err)
				} else {
					slog.Debug("PipeWire source validation failed", "channel", channel.Name, "source", source, "error", err)
				}
				ok = false
			}
		}
		if !hasSources {
			continue
		}
		if !ok {
			waiting = append(waiting, channel.Name)
		}
	}

	r.mutex.Lock()
	if r.session != nil && r.status != StatusRecording {
		if len(waiting) > 0 && !slices.Equal(waiting, r.session.WaitingFor) {
			slog.Warn("Not recording yet: instruments are not connected. The recording starts once they are", "instruments", waiting)
		}
		r.session.WaitingFor = waiting
	}
	r.mutex.Unlock()

	// Block transition if duplicates are detected
	if hasDuplicates {
		slog.Info("PipeWire duplicate sources detected - blocking READY→RECORDING transition")
		return false
	}

	// ALL instruments must be ready, not just some
	result := len(waiting) == 0
	slog.Debug("PipeWire source availability check", "waiting", waiting, "result", result)
	return result
}

// hasDuplicateSources checks if any configured sources have duplicates
func (r *PipeWireRecorder) hasDuplicateSources() bool {
	for _, channel := range r.cfg.Channels {
		for _, source := range channel.Sources {
			if source != "" && source != "disabled" {
				if err := r.pipewire.ValidatePort(source); err != nil {
					if strings.Contains(err.Error(), "duplicate sources detected") {
						return true
					}
				}
			}
		}
	}
	return false
}

// portLink is one link from a source port to a jamcapture_rec input. source is
// "" for an app that is not there yet.
type portLink struct{ channel, source, dest string }

// buildConnectionMap returns the links of the instruments, in input order:
// each channel takes channelInputs inputs of jamcapture_rec, and a stereo
// channel with a single source port feeds it to both. The backing track is
// linked live by backingWorker instead.
func (r *PipeWireRecorder) buildConnectionMap(channels []config.Channel) []portLink {
	var links []portLink
	input := 1
	for _, channel := range channels {
		n := channelInputs(channel)
		if len(channel.Match) > 0 && len(channel.Sources) == 0 && channel.Role != "backing" {
			for i := 0; i < n; i++ {
				links = append(links, portLink{channel.Name, "", inputPort(input + i)})
			}
		} else if channel.Role != "backing" {
			for i := 0; i < n && len(channel.Sources) > 0; i++ {
				src := channel.Sources[min(i, len(channel.Sources)-1)]
				if src != "" && src != "disabled" {
					links = append(links, portLink{channel.Name, src, inputPort(input + i)})
				}
			}
		}
		input += n
	}
	return links
}

// connectionMonitor links again what came back, unlinks the apps at rest, and
// tells which instruments are not connected, until stop.
func (r *PipeWireRecorder) connectionMonitor(connections []portLink, misses []int, stop <-chan struct{}) {
	ticker := time.NewTicker(r.monitorInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if slices.ContainsFunc(misses, func(n int) bool { return n > 0 }) {
				// Same channels, same inputs: only the ports found are new. An
				// app that restarts may come back with other port names.
				channels, _ := r.matchInstruments(r.sessionChannels())
				for i, found := range r.buildConnectionMap(channels) {
					if misses[i] > 0 && found.source != "" {
						connections[i] = found
					}
				}
			}
			for i, c := range connections {
				if closed(stop) {
					return
				}
				if r.keepLinked(c) {
					misses[i] = 0
				} else {
					misses[i]++
				}
			}
			r.tellNotConnected(connections, misses, stop)
		}
	}
}

// keepLinked checks one link and reports whether all is well with it. An app at
// rest is: it is unlinked, and linked again when it plays.
func (r *PipeWireRecorder) keepLinked(c portLink) bool {
	if c.source == "" {
		return false
	}
	if r.pipewire.isEphemeralPort(c.source) && !r.pipewire.isPortNodeRunning(c.source) {
		if err := r.pipewire.DisconnectPorts(c.source, c.dest); err != nil {
			slog.Debug("Connection monitor: disconnect idle source", "source", c.source, "dest", c.dest, "error", err)
		} else {
			slog.Info("Connection monitor: disconnected idle software source", "source", c.source)
		}
		return true
	}
	if !r.pipewire.portExists(c.source) {
		return false
	}
	if err := r.pipewire.ensureConnected(c.source, c.dest); err != nil {
		slog.Debug("Connection monitor: reconnect failed", "source", c.source, "dest", c.dest, "error", err)
		return false
	}
	return true
}

// waitForSpecificPort waits for a specific JACK port to appear
func (r *PipeWireRecorder) waitForSpecificPort(portName string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		if err := r.pipewire.ValidatePort(portName); err == nil {
			slog.Debug("JACK port found", "port", portName)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}

	return fmt.Errorf("timeout waiting for JACK port: %s", portName)
}
