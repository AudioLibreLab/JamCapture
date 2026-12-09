package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
	"github.com/audiolibrelab/jamcapture/internal/util"
	"github.com/audiolibrelab/jamcapture/web"
	"github.com/spf13/viper"
)

// Server represents the web server for controlling JamCapture
type Server struct {
	service    service.Service
	configFile string
	port       string

	// cfg and activeProfile are swapped by profile selection while other
	// handlers read them: always go through currentConfig/currentProfile/setProfile.
	stateMu       sync.RWMutex
	cfg           *config.Config
	activeProfile string

	// Profile locking mechanism
	profileLock   sync.RWMutex
	lockedProfile string
	lockTimestamp time.Time

	// HTTP server management
	httpServer *http.Server
	ctx        context.Context
	cancel     context.CancelFunc

	// Last local file storage
	lastLocalFile string
	fileLock      sync.RWMutex
}

// StatusResponse represents the JSON response for status endpoint
type StatusResponse struct {
	Status        string                    `json:"status"`
	Message       string                    `json:"message,omitempty"`
	Session       *service.RecordingSession `json:"session,omitempty"`
	Config        *ResolvedConfigInfo       `json:"resolved_config"`
	ActiveProfile string                    `json:"active_profile"`
	SuggestedSong string                    `json:"suggested_song"`
}

// ResolvedConfigInfo contains configuration information for the UI
type ResolvedConfigInfo struct {
	ActiveProfile string        `json:"active_profile"`
	OutputDir     string        `json:"output_dir"`
	Channels      []ChannelInfo `json:"channels"`
	SampleRate    int           `json:"sample_rate"`
	Format        string        `json:"format"`
	AutoMix       bool          `json:"auto_mix"`
	Mix           MixInfo       `json:"mix"`
}

// SourceInfo contains information about an audio source
type SourceInfo struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Type        string `json:"type"`
	Status      string `json:"status"` // "available", "unavailable", "unknown"
	LastChecked string `json:"last_checked"`
}

// SourcesResponse represents the JSON response for sources endpoint
type SourcesResponse struct {
	Sources []SourceInfo `json:"sources"`
}

// FileInfo contains information about an audio file
type FileInfo struct {
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	SizeHuman    string    `json:"size_human"`
	ModTime      time.Time `json:"mod_time"`
	ModTimeHuman string    `json:"mod_time_human"`
	Extension    string    `json:"extension"`
	StreamURL    string    `json:"stream_url"`
	DownloadURL  string    `json:"download_url"`
}

// FilesResponse represents the JSON response for files endpoint
type FilesResponse struct {
	Files               []FileInfo `json:"files"`
	TotalCount          int        `json:"total_count"`
	OutputDirectory     string     `json:"output_directory"`
	SupportedExtensions []string   `json:"supported_extensions"`
}

// JackPortInfo contains information about a JACK port
type JackPortInfo struct {
	Name      string `json:"name"`
	Type      string `json:"type"`      // "input", "output", "monitor"
	Device    string `json:"device"`    // device part before ":"
	Port      string `json:"port"`      // port part after ":"
	Available bool   `json:"available"` // whether port is currently available
}

// JackPortsResponse represents the JSON response for JACK ports endpoint
type JackPortsResponse struct {
	Ports []JackPortInfo `json:"ports"`
}

// BackingtracksResponse represents the JSON response for backing tracks endpoint
type BackingtracksResponse struct {
	Backingtracks          []service.BackingtrackInfo `json:"backingtracks"`
	TotalCount             int                        `json:"total_count"`
	BackingtracksDirectory string                     `json:"backingtracks_directory"`
	SelectedBackingtrack   string                     `json:"selected_backingtrack,omitempty"`
	SupportedExtensions    []string                   `json:"supported_extensions"`
}

// BackingtrackConvertRequest represents a request to convert a recording to backing track
type BackingtrackConvertRequest struct {
	RecordingName string `json:"recording_name"`
}

// BackingtrackSelectRequest represents a request to select a backing track
type BackingtrackSelectRequest struct {
	Name string `json:"name"`
}

// MixRenderRequest represents a request to render a custom mix
type MixRenderRequest struct {
	Filename     string             `json:"filename"`
	TrackVolumes map[string]float64 `json:"track_volumes"`
	GlobalVolume *float64           `json:"global_volume,omitempty"`
}

// MixFilesResponse represents the response for listing MKV files
type MixFilesResponse struct {
	Files      []service.MKVFileInfo `json:"files"`
	TotalCount int                   `json:"total_count"`
	Directory  string                `json:"directory"`
}

// ConfigCreateRequest represents a request to create a new configuration
type ConfigCreateRequest struct {
	Name        string         `json:"name"`
	BaseProfile string         `json:"base_profile"` // profile to clone from
	Config      *config.Config `json:"config"`       // complete config data
}

// ConfigUpdateRequest represents a request to update a configuration
type ConfigUpdateRequest struct {
	Config *config.Config `json:"config"`
}

// GenericResponse represents a generic API response
type GenericResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
}

// MixInfo contains mixing configuration for the UI
type MixInfo struct {
	Volumes map[string]float64 `json:"volumes"`
	DelayMs int                `json:"delay_ms"`
}

// ChannelInfo represents channel information for the UI
type ChannelInfo struct {
	Name        string   `json:"name"`
	Sources     []string `json:"sources"`
	AudioMode   string   `json:"audioMode"`
	Type        string   `json:"type"`
	Volume      float64  `json:"volume"`
	Delay       int      `json:"delay"`
	Match       []string `json:"match,omitempty"` // criteria of a software channel recognised live
	Role        string   `json:"role"`            // "instrument" or "backing"
	Inheritance string   `json:"inheritance"`     // "inherited" or "profile-specific"
}

// channelInfos describes cfg's channels for the UI.
func channelInfos(cfg *config.Config) []ChannelInfo {
	channels := make([]ChannelInfo, len(cfg.Channels))
	for i, ch := range cfg.Channels {
		inheritance := "profile-specific"
		if cfg.Inheritance != nil {
			if chInheritance, exists := cfg.Inheritance.Channels[ch.Name]; exists {
				if chInheritance.Source == "inherited" {
					inheritance = "inherited"
				}
			}
		}

		channels[i] = ChannelInfo{
			Name:        ch.Name,
			Sources:     ch.Sources,
			AudioMode:   ch.AudioMode,
			Type:        ch.Type,
			Volume:      ch.Volume,
			Delay:       ch.Delay,
			Match:       ch.Match,
			Role:        ch.Role,
			Inheritance: inheritance,
		}
	}
	return channels
}

// New creates a new web server instance
func New(configFile string, port string) (*Server, error) {
	// Load configuration with active profile from config file
	cfg, err := config.LoadWithProfile(configFile, "")
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	// Determine the actual active profile name
	activeProfileName := getActiveProfileName(configFile)

	// Create service
	svc := service.New(cfg, configFile, nil)

	// Create context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())

	return &Server{
		service:       svc,
		cfg:           cfg,
		configFile:    configFile,
		port:          port,
		activeProfile: activeProfileName,
		ctx:           ctx,
		cancel:        cancel,
	}, nil
}

// NewWithService creates a new web server instance using an existing service
func NewWithService(svc service.Service, configFile string, port string) (*Server, error) {
	// Get config from the existing service
	cfg := svc.GetConfig()

	// Determine the actual active profile name
	activeProfileName := getActiveProfileName(configFile)

	// Create context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())

	return &Server{
		service:       svc,
		cfg:           cfg,
		configFile:    configFile,
		port:          port,
		activeProfile: activeProfileName,
		ctx:           ctx,
		cancel:        cancel,
	}, nil
}

// GetService returns the underlying service instance for sharing with other components
func (s *Server) GetService() service.Service {
	return s.service
}

// Start starts the web server
func (s *Server) Start() error {
	// Create a new ServeMux for this server instance
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/config", s.handleConfigPage)
	mux.HandleFunc("/recordings", s.handleRecordingsPage)
	mux.HandleFunc("/static/", s.handleStaticAsset)
	mux.HandleFunc("/mix", s.handleMixPage)
	mux.HandleFunc("/ready", s.handleStartReady)
	mux.HandleFunc("/cancel", s.handleCancelReady)
	mux.HandleFunc("/stop", s.handleStopRecording)
	mux.HandleFunc("/status", s.handleStatus)
	mux.HandleFunc("/config/profiles", s.handleProfiles)
	mux.HandleFunc("/config/select", s.handleSelectProfile)
	mux.HandleFunc("/config/active", s.handleActiveProfile)
	mux.HandleFunc("/config/lock", s.handleLockProfile)
	mux.HandleFunc("/config/unlock", s.handleUnlockProfile)
	mux.HandleFunc("/config/details/", s.handleProfileDetails)
	mux.HandleFunc("/sources", s.handleSources)
	mux.HandleFunc("/api/files", s.handleFiles)
	mux.HandleFunc("/api/recordings", s.handleRecordings)
	mux.HandleFunc("/api/recordings/delete", s.handleDeleteRecording)
	mux.HandleFunc("/api/backingtracks/trash", s.handleTrashBackingtrack)
	mux.HandleFunc("/api/files/stream/", s.handleFileStream)
	mux.HandleFunc("/api/files/download/", s.handleFileDownload)
	mux.HandleFunc("/api/files/delete/", s.handleFileDelete)
	mux.HandleFunc("/api/config/create", s.handleCreateConfig)
	mux.HandleFunc("/api/config/update/", s.handleUpdateConfig)
	mux.HandleFunc("/api/config/delete/", s.handleDeleteConfig)
	mux.HandleFunc("/api/config/clone/", s.handleCloneConfig)
	mux.HandleFunc("/api/config/globals", s.handleGlobalSettings)
	// Audio player endpoints
	mux.HandleFunc("/api/latest-recording", s.handleLatestRecording)
	mux.HandleFunc("/api/takes-mode", s.handleTakesMode)
	mux.HandleFunc("/api/backing-sources", s.handleBackingSources)
	mux.HandleFunc("/api/backing-sources/toggle", s.handleBackingSourceToggle)
	mux.HandleFunc("/api/sources/playing", s.handlePlayingSources)
	mux.HandleFunc("/api/sources/add", s.handleAddSource)
	mux.HandleFunc("/api/recording/", s.handleRecordingStream)
	mux.HandleFunc("/api/set-local-file", s.handleSetLocalFile)
	mux.HandleFunc("/api/get-local-file", s.handleGetLocalFile)
	mux.HandleFunc("/api/upload-local-file", s.handleUploadLocalFile)
	mux.HandleFunc("/api/backingtrack/", s.handleBackingtrackStream)
	// Backing tracks API
	mux.HandleFunc("/api/backingtracks", s.handleBackingtracks)
	mux.HandleFunc("/api/backingtracks/selected", s.handleSelectedBackingtrack)
	mux.HandleFunc("/api/backingtracks/select", s.handleSelectBackingtrack)
	mux.HandleFunc("/api/backingtracks/convert", s.handleConvertToBackingtrack)
	mux.HandleFunc("/api/backingtracks/stream/", s.handleBackingtrackStreamNew)
	mux.HandleFunc("/api/backingtracks/download/", s.handleBackingtrackDownload)
	mux.HandleFunc("/api/backingtracks/delete/", s.handleDeleteBackingtrack)
	// Mix API
	mux.HandleFunc("/api/mix/files", s.handleMixFiles)
	mux.HandleFunc("/api/mix/analyze/", s.handleMixAnalyze)
	mux.HandleFunc("/api/mix/render", s.handleMixRender)
	mux.HandleFunc("/api/mix/stream/", s.handleMixStream)
	mux.HandleFunc("/api/mix/latest-mixed", s.handleLatestMixed)

	// Get local IP address
	localIP := getLocalIP()

	// Create HTTP server with graceful shutdown
	s.httpServer = &http.Server{
		Addr:    ":" + s.port,
		Handler: mux,
	}

	slog.Info("Starting JamCapture Web Server",
		"port", s.port,
		"local_url", fmt.Sprintf("http://%s:%s", localIP, s.port),
		"localhost_url", fmt.Sprintf("http://localhost:%s", s.port))

	// Start server in a goroutine and handle shutdown
	errChan := make(chan error, 1)
	go func() {
		errChan <- s.httpServer.ListenAndServe()
	}()

	// Wait for context cancellation or server error
	select {
	case <-s.ctx.Done():
		slog.Info("Shutting down web server...")
		// Create a timeout context for shutdown
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()

		if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("Web server shutdown error", "error", err)
			return err
		}
		slog.Info("Web server shut down gracefully")
		return nil
	case err := <-errChan:
		if err != http.ErrServerClosed {
			return err
		}
		return nil
	}
}

// Shutdown gracefully shuts down the web server
func (s *Server) Shutdown() error {
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}

// readWebPage returns a page of the web UI. The copy on disk wins when the
// server runs from the repository — handy while editing the UI — otherwise
// the page embedded in the binary is served.
func readWebPage(name string) ([]byte, error) {
	if content, err := os.ReadFile(filepath.Join("web", name)); err == nil {
		return content, nil
	}
	return web.Static.ReadFile(name)
}

// staticAssetTypes lists the shared assets served under /static/ with their
// content type; pages are served by their own routes.
var staticAssetTypes = map[string]string{
	"theme.css":     "text/css; charset=utf-8",
	"jc.css":        "text/css; charset=utf-8",
	"theme.js":      "text/javascript; charset=utf-8",
	"record.js":     "text/javascript; charset=utf-8",
	"settings.js":   "text/javascript; charset=utf-8",
	"recordings.js": "text/javascript; charset=utf-8",
}

// handleStaticAsset serves the shared CSS and JavaScript of the web UI.
func (s *Server) handleStaticAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/static/")
	contentType, ok := staticAssetTypes[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	content, err := readWebPage("static/" + name)
	if err != nil {
		slog.Warn("Static asset not found", "asset", name, "error", err)
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(content)
}

// handleRecordingsPage serves the Recordings page: every song and its takes
// (play, download, delete to the trash).
func (s *Server) handleRecordingsPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	content, err := readWebPage("static/recordings.html")
	if err != nil {
		http.Error(w, "Recordings page not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(content)
}

// handleIndex serves the main web UI
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	htmlContent, err := readWebPage("static/index.html")
	if err != nil {
		slog.Warn("Falling back to the built-in page", "page", "index.html", "error", err)
		// Fallback to inline HTML if file not found
		htmlContent = []byte(getDefaultHTML())
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(htmlContent)
}

// getDefaultHTML provides a fallback HTML interface
func getDefaultHTML() string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>JamCapture</title>
    <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/@picocss/pico@2/css/pico.min.css">
    <script src="https://unpkg.com/htmx.org@1.9.10"></script>
</head>
<body>
    <div class="container">
        <h1>🎸 JamCapture</h1>
        <p>Web UI loaded successfully! The HTML file could not be read from disk, but the server is working.</p>
        <h2>API Endpoints:</h2>
        <ul>
            <li>POST /record - Start recording</li>
            <li>POST /stop - Stop recording</li>
            <li>GET /status - Get status</li>
            <li>GET /config/profiles - List profiles</li>
        </ul>
    </div>
</body>
</html>`
}

// handleStartReady transitions to READY state (STANDBY -> READY)
func (s *Server) handleStartReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Parse form data
	if err := r.ParseForm(); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Failed to parse form",
		})
		return
	}

	songName := r.FormValue("song")
	profile := r.FormValue("profile")
	autoMixValue := r.FormValue("auto_mix")

	slog.Debug("Ready request received", "song", songName, "profile", profile, "auto_mix", autoMixValue)

	if songName == "" {
		s.sendErrorResponse(w, http.StatusBadRequest, "Song name is required", "operation", "start_ready")
		return
	}

	// Reload config if profile is specified and different
	if profile != "" {
		if err := s.service.LoadProfile(profile); err != nil {
			s.sendErrorResponse(w, http.StatusBadRequest,
				fmt.Sprintf("Failed to load profile '%s': %v", profile, err),
				"profile", profile, "operation", "profile_load_for_ready")
			return
		}
		s.setProfile(s.service.GetConfig(), profile)
	}

	// The switches, when sent, set the application's auto takes mode; the
	// session snapshots it when it starts (service).
	if _, sent := r.Form["auto_takes"]; sent {
		autoTakes := r.FormValue("auto_takes") == "true"
		s.service.SetTakesMode(autoTakes, autoTakes && r.FormValue("keep_full") == "true")
	}

	// Transition to READY state
	slog.Info("Server: Starting READY state", "song_name", songName, "profile", profile)
	effectiveName, err := s.service.StartReady(songName)
	if err != nil {
		slog.Error("Server: StartReady failed", "error", err, "song_name", songName)
		s.sendErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("Failed to start ready: %v", err),
			"song_name", songName, "profile", profile, "operation", "start_ready")
		return
	}
	slog.Info("Server: StartReady completed successfully", "song_name", effectiveName)

	// Return success. "song" carries the name actually used, which differs from
	// the requested one when a recording already existed under that name.
	w.Header().Set("Content-Type", "application/json")
	response := map[string]interface{}{
		"success": true,
		"message": "Ready state activated",
		"song":    effectiveName,
		"profile": profile,
	}
	json.NewEncoder(w).Encode(response)
}

// handleCancelReady cancels READY state (READY -> STANDBY)
func (s *Server) handleCancelReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Cancel ready state
	if err := s.service.CancelReady(); err != nil {
		s.sendErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("Failed to cancel ready: %v", err),
			"operation", "cancel_ready")
		return
	}

	// Return success
	w.Header().Set("Content-Type", "application/json")
	response := map[string]interface{}{
		"success": true,
		"message": "Ready state cancelled",
	}
	json.NewEncoder(w).Encode(response)
}

// handleStopRecording stops the current recording session
func (s *Server) handleStopRecording(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Stop recording; the service splits it if the session was armed for auto takes
	res, err := s.service.StopSession()
	if err != nil {
		s.sendErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("Failed to stop recording: %v", err),
			"operation", "stop_recording")
		return
	}
	songToMix := res.Song

	message := "Recording stopped"
	var mixError string
	response := map[string]interface{}{"success": true}

	// Auto takes: mix each take instead of the original
	toMix := []string{songToMix}
	if res.TakesErr != nil {
		response["takes_error"] = fmt.Sprintf("Auto takes failed: %v", res.TakesErr)
		slog.Error("Auto takes failed", "song", songToMix, "error", res.TakesErr)
	} else if res.Takes != nil {
		response["takes"] = res.Takes
		if len(res.Takes) > 0 {
			toMix = res.Takes
			message = fmt.Sprintf("Recording stopped and split into %d takes", len(res.Takes))
		}
	}

	// Auto-mix if enabled in configuration
	if s.currentConfig().AutoMix && songToMix != "" {
		var failed []string
		for _, song := range toMix {
			slog.Info("Starting automatic mixing", "song", song)
			if err := s.service.Mix(song); err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", song, err))
				slog.Error("Mixing failed", "song", song, "error", err)
			}
		}
		if len(failed) > 0 {
			mixError = "Mixing failed: " + strings.Join(failed, "; ")
		} else {
			message += ", mixed successfully"
			slog.Info("Mixing completed successfully", "songs", len(toMix))
		}
	}

	// Return success
	w.Header().Set("Content-Type", "application/json")
	response["message"] = message

	if mixError != "" {
		response["mix_error"] = mixError
	}

	json.NewEncoder(w).Encode(response)
}

// handleStatus returns the current status and session info
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Get current status
	status, session := s.service.GetRecordingStatus()

	// Auto-unlock profile if status returned to STANDBY but profile is still locked
	// This handles cases where the recorder automatically transitions to STANDBY
	// (e.g., duplicate sources detected) without going through the normal unlock process
	if status == service.StatusStandby {
		if isLocked, lockedProfile := s.isProfileLocked(); isLocked {
			slog.Info("Auto-unlocking profile after automatic return to STANDBY", "profile", lockedProfile, "reason", "status_became_standby")
			s.profileLock.Lock()
			s.lockedProfile = ""
			s.lockTimestamp = time.Time{}
			s.profileLock.Unlock()
			slog.Debug("Profile auto-unlocked", "profile", lockedProfile)
		}
	}

	// Get resolved config info
	resolvedConfig := s.getResolvedConfigInfo()

	// Generate status message
	message := s.generateStatusMessage(status, session)

	// Prepare response
	response := StatusResponse{
		Status:        string(status),
		Message:       message,
		Session:       session,
		Config:        resolvedConfig,
		ActiveProfile: s.currentProfile(),
		SuggestedSong: s.service.CurrentSongName(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// handleProfiles returns available configuration profiles
func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Get profiles from config file (simplified implementation)
	profiles := s.getAvailableProfiles()

	w.Header().Set("Content-Type", "application/json")
	response := map[string]interface{}{
		"profiles": profiles,
	}
	json.NewEncoder(w).Encode(response)
}

// handleTakesMode reads (GET) or sets (POST auto_takes, keep_full) the auto
// takes mode, shared by every client: web UI, systray, CLI.
func (s *Server) handleTakesMode(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			s.sendErrorResponse(w, http.StatusBadRequest, "Failed to parse form", "operation", "takes_mode")
			return
		}
		autoTakes := r.FormValue("auto_takes") == "true"
		s.service.SetTakesMode(autoTakes, autoTakes && r.FormValue("keep_full") == "true")
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	autoTakes, keepFull := s.service.TakesMode()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":    true,
		"auto_takes": autoTakes,
		"keep_full":  keepFull,
	})
}

// currentConfig returns the config of the active profile.
func (s *Server) currentConfig() *config.Config {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.cfg
}

// currentProfile returns the name of the active profile.
func (s *Server) currentProfile() string {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.activeProfile
}

// setProfile switches the active profile and its config together.
func (s *Server) setProfile(cfg *config.Config, profile string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.cfg = cfg
	s.activeProfile = profile
}

// getResolvedConfigInfo builds configuration information for the UI
func (s *Server) getResolvedConfigInfo() *ResolvedConfigInfo {
	cfg := s.currentConfig()
	// Build channel info with inheritance information
	channels := channelInfos(cfg)

	return &ResolvedConfigInfo{
		ActiveProfile: "current", // Could be enhanced to track actual active profile
		OutputDir:     cfg.Output.Directory,
		Channels:      channels,
		SampleRate:    cfg.Audio.SampleRate,
		Format:        cfg.Output.Format,
		AutoMix:       cfg.AutoMix,
		Mix:           s.buildMixInfoFromConfig(cfg),
	}
}

// buildMixInfo builds MixInfo from current server config for API compatibility
func (s *Server) buildMixInfo() MixInfo {
	return s.buildMixInfoFromConfig(s.currentConfig())
}

// buildMixInfoFromConfig builds MixInfo from any config for API compatibility
func (s *Server) buildMixInfoFromConfig(cfg *config.Config) MixInfo {
	volumes := make(map[string]float64)

	// Convert unified channel config to legacy volumes map for API
	for _, channel := range cfg.Channels {
		if channel.Volume > 0 {
			volumes[channel.Name] = channel.Volume
		}
	}

	// Get the first delay value as DelayMs (for backward compatibility)
	delayMs := 0
	if len(cfg.Channels) > 0 {
		for _, channel := range cfg.Channels {
			if channel.Delay > 0 {
				delayMs = channel.Delay
				break
			}
		}
	}

	return MixInfo{
		Volumes: volumes,
		DelayMs: delayMs,
	}
}

// getAvailableProfiles returns a list of available configuration profiles
func (s *Server) getAvailableProfiles() []string {
	profiles := []string{}

	// Read actual profiles from config file
	if s.configFile != "" {
		if _, err := os.Stat(s.configFile); err == nil {
			// Create a new viper instance to avoid interfering with global config
			v := viper.New()
			v.SetConfigFile(s.configFile)

			if err := v.ReadInConfig(); err == nil {
				// Parse the root config to get available profiles
				var rootConfig config.RootConfig
				if err := v.Unmarshal(&rootConfig); err == nil {
					// Add all available profile names from the configs section
					for profileName := range rootConfig.Configs {
						profiles = append(profiles, profileName)
					}
				} else {
					slog.Debug("Failed to unmarshal config for profiles", "error", err)
				}
			} else {
				slog.Debug("Failed to read config file for profiles", "error", err)
			}
		}
	}

	slog.Debug("Available profiles loaded", "profiles", profiles, "config_file", s.configFile)
	return profiles
}

// handleSources returns the status of all configured audio sources
func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	sources := make([]SourceInfo, 0)

	// Get channel status from service (uses recorder's shared cache)
	channelStatus := s.service.GetChannelStatus()

	// Build sources response from configured channels
	if cfg := s.currentConfig(); cfg != nil && cfg.Channels != nil {
		for _, ch := range cfg.Channels {
			status, exists := channelStatus[ch.Name]
			if !exists {
				status = "unknown"
			}

			slog.Debug("Channel status", "channel", ch.Name, "sources", ch.Sources, "status", status)

			// Create a source info entry for this channel
			sourceDesc := strings.Join(ch.Sources, ", ")
			sources = append(sources, SourceInfo{
				Name:        ch.Name,
				Source:      sourceDesc,
				Type:        ch.Type,
				Status:      status,
				LastChecked: time.Now().Format(time.RFC3339),
			})
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(SourcesResponse{Sources: sources})
}

// getLocalIP returns the local IP address for network access
// handleConfigPage serves the configuration page
func (s *Server) handleConfigPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	htmlContent, err := readWebPage("static/config.html")
	if err != nil {
		slog.Warn("Falling back to the built-in page", "page", "config.html", "error", err)
		// Fallback to basic HTML if file not found
		htmlContent = []byte(getDefaultConfigHTML())
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(htmlContent)
}

// getDefaultConfigHTML provides a fallback configuration interface
func getDefaultConfigHTML() string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>JamCapture - Configuration</title>
    <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/@picocss/pico@2/css/pico.min.css">
</head>
<body>
    <div class="container">
        <h1>🎸 JamCapture - Configuration</h1>
        <p>Config page loaded! The HTML file could not be read from disk, but the server is working.</p>
        <a href="/">Back to main page</a>
    </div>
</body>
</html>`
}

// handleSelectProfile handles profile selection
func (s *Server) handleSelectProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Parse form data
	if err := r.ParseForm(); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Failed to parse form",
		})
		return
	}

	profile := r.FormValue("profile")
	slog.Debug("Profile selection request", "profile", profile)

	// Check if current profile is locked
	if isLocked, lockedProfile := s.isProfileLocked(); isLocked {
		s.sendErrorResponse(w, http.StatusConflict,
			fmt.Sprintf("Profile '%s' is locked by another recording session", lockedProfile),
			"profile", lockedProfile, "operation", "profile_selection")
		return
	}

	// Load new configuration
	newCfg, err := config.LoadWithProfile(s.configFile, profile)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("Failed to load profile '%s': %v", profile, err),
		})
		return
	}

	// Update server configuration
	s.setProfile(newCfg, profile)

	// Update the active_config in the config file
	if err := config.UpdateActiveConfig(s.configFile, profile); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("Failed to save profile selection to config file: %v", err),
		})
		return
	}

	slog.Info("Profile changed", "profile", profile)

	// Return success
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Profile changed to %s", profile),
		"profile": profile,
	})
}

// handleActiveProfile returns the currently active profile
func (s *Server) handleActiveProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"active_profile": s.currentProfile(),
		"success":        true,
	})
}

// handleLockProfile locks the current active profile
func (s *Server) handleLockProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	s.profileLock.Lock()
	defer s.profileLock.Unlock()

	// Check if profile is already locked
	if s.lockedProfile != "" {
		s.sendErrorResponse(w, http.StatusConflict,
			fmt.Sprintf("Profile '%s' is locked by another recording session", s.lockedProfile),
			"current_locked_profile", s.lockedProfile, "operation", "lock_profile")
		return
	}

	// Lock the current active profile
	s.lockedProfile = s.currentProfile()
	s.lockTimestamp = time.Now()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":        true,
		"locked_profile": s.lockedProfile,
		"message":        fmt.Sprintf("Profile '%s' locked successfully", s.lockedProfile),
	})

	slog.Debug("Profile locked", "profile", s.lockedProfile)
}

// handleUnlockProfile unlocks the current profile
func (s *Server) handleUnlockProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	s.profileLock.Lock()
	defer s.profileLock.Unlock()

	if s.lockedProfile == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"message": "No profile was locked",
		})
		return
	}

	unlockedProfile := s.lockedProfile
	s.lockedProfile = ""
	s.lockTimestamp = time.Time{}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Profile '%s' unlocked successfully", unlockedProfile),
	})

	slog.Debug("Profile unlocked", "profile", unlockedProfile)
}

// isProfileLocked checks if the current profile is locked (thread-safe)
func (s *Server) isProfileLocked() (bool, string) {
	s.profileLock.RLock()
	defer s.profileLock.RUnlock()
	return s.lockedProfile != "", s.lockedProfile
}

// handleProfileDetails returns details about a specific profile
func (s *Server) handleProfileDetails(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Extract profile name from URL path
	profileName := r.URL.Path[len("/config/details/"):]
	if profileName == "" {
		// Return 400 Bad Request if no profile name specified
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Profile name is required",
		})
		return
	}

	slog.Debug("Profile details request", "profile", profileName)

	// Load configuration for the specified profile
	cfg, err := config.LoadWithProfile(s.configFile, profileName)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("Failed to load profile '%s': %v", profileName, err),
		})
		return
	}

	// Build channel info
	channels := channelInfos(cfg)

	profileInfo := &ResolvedConfigInfo{
		OutputDir:  cfg.Output.Directory,
		Channels:   channels,
		SampleRate: cfg.Audio.SampleRate,
		Format:     cfg.Output.Format,
		AutoMix:    cfg.AutoMix,
		Mix:        s.buildMixInfoFromConfig(cfg),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"profile": profileName,
		"config":  profileInfo,
	})
}

// handleFiles returns the list of audio files
func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Method not allowed",
		})
		return
	}

	// Get output directory from current config
	outputDir := s.currentConfig().Output.Directory
	if outputDir == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "No output directory configured",
		})
		return
	}

	// Get supported extensions
	supportedExts := config.GetSupportedAudioExtensions(s.configFile)

	// Create extensions map for quick lookup
	extMap := make(map[string]bool)
	for _, ext := range supportedExts {
		extMap[strings.ToLower(ext)] = true
	}

	// Read directory
	files, err := os.ReadDir(outputDir)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("Failed to read output directory: %v", err),
		})
		return
	}

	var audioFiles []FileInfo
	for _, file := range files {
		if file.IsDir() {
			continue
		}

		// Check if file has supported extension
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Name())), ".")
		if !extMap[ext] {
			continue
		}

		// Get file info
		filePath := filepath.Join(outputDir, file.Name())
		info, err := file.Info()
		if err != nil {
			slog.Warn("Failed to get file info", "file", file.Name(), "error", err)
			continue
		}

		// Format size in human readable format
		sizeHuman := util.FormatBytes(info.Size())

		// Format modification time
		modTimeHuman := info.ModTime().Format("2006-01-02 15:04:05")

		fileInfo := FileInfo{
			Name:         file.Name(),
			Path:         filePath,
			Size:         info.Size(),
			SizeHuman:    sizeHuman,
			ModTime:      info.ModTime(),
			ModTimeHuman: modTimeHuman,
			Extension:    ext,
			StreamURL:    fmt.Sprintf("/api/files/stream/%s", file.Name()),
			DownloadURL:  fmt.Sprintf("/api/files/download/%s", file.Name()),
		}

		audioFiles = append(audioFiles, fileInfo)
	}

	// Sort files by modification time (newest first)
	sort.Slice(audioFiles, func(i, j int) bool {
		return audioFiles[i].ModTime.After(audioFiles[j].ModTime)
	})

	response := FilesResponse{
		Files:               audioFiles,
		TotalCount:          len(audioFiles),
		OutputDirectory:     outputDir,
		SupportedExtensions: supportedExts,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// handleFileStream streams an audio file
func (s *Server) handleFileStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL
	filename := r.URL.Path[len("/api/files/stream/"):]
	if filename == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// Validate filename (prevent path traversal)
	if strings.Contains(filename, "..") || strings.Contains(filename, "/") || strings.Contains(filename, "\\") {
		http.Error(w, "Invalid filename", http.StatusBadRequest)
		return
	}

	// Construct file path
	filePath := filepath.Join(s.currentConfig().Output.Directory, filename)

	// Check if file exists
	info, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "File not found", http.StatusNotFound)
		} else {
			http.Error(w, "Error accessing file", http.StatusInternalServerError)
		}
		return
	}

	// Verify file extension is supported
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	supportedExts := config.GetSupportedAudioExtensions(s.configFile)
	supported := false
	for _, supportedExt := range supportedExts {
		if ext == strings.ToLower(supportedExt) {
			supported = true
			break
		}
	}

	if !supported {
		http.Error(w, "File type not supported", http.StatusForbidden)
		return
	}

	// Set headers for audio streaming
	contentType := mime.TypeByExtension("." + ext)
	if contentType == "" {
		contentType = "audio/mpeg" // Default fallback
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))

	// Open and serve the file
	file, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "Error opening file", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	// Stream the file
	http.ServeContent(w, r, filename, info.ModTime(), file)
}

// handleFileDownload serves a file for download
func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL
	filename := r.URL.Path[len("/api/files/download/"):]
	if filename == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// Validate filename (prevent path traversal)
	if strings.Contains(filename, "..") || strings.Contains(filename, "/") || strings.Contains(filename, "\\") {
		http.Error(w, "Invalid filename", http.StatusBadRequest)
		return
	}

	// Construct file path
	filePath := filepath.Join(s.currentConfig().Output.Directory, filename)

	// Check if file exists
	info, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "File not found", http.StatusNotFound)
		} else {
			http.Error(w, "Error accessing file", http.StatusInternalServerError)
		}
		return
	}

	// Verify file extension is supported
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	supportedExts := config.GetSupportedAudioExtensions(s.configFile)
	supported := ext == "mkv" // raw multitrack takes, offered by the Mix page
	for _, supportedExt := range supportedExts {
		if ext == strings.ToLower(supportedExt) {
			supported = true
			break
		}
	}

	if !supported {
		http.Error(w, "File type not supported", http.StatusForbidden)
		return
	}

	// Set headers for download
	contentType := mime.TypeByExtension("." + ext)
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))

	// Open and serve the file
	file, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "Error opening file", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	// Copy file to response
	_, err = io.Copy(w, file)
	if err != nil {
		slog.Error("Error serving file download", "file", filename, "error", err)
	}
}

// handleFileDelete deletes a recording file
func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Extract filename from URL
	filename := r.URL.Path[len("/api/files/delete/"):]
	if filename == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Filename required",
		})
		return
	}

	// URL decode the filename
	decodedFilename, err := url.QueryUnescape(filename)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid filename encoding",
		})
		return
	}

	// Validate filename (prevent path traversal)
	if strings.Contains(decodedFilename, "..") || strings.Contains(decodedFilename, "/") || strings.Contains(decodedFilename, "\\") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid filename",
		})
		return
	}

	// Construct file path using output directory
	outputDir := s.currentConfig().Output.Directory
	filePath := filepath.Join(outputDir, decodedFilename)

	// Check if file exists
	if _, err := os.Stat(filePath); err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(GenericResponse{
				Success: false,
				Error:   "File not found",
			})
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(GenericResponse{
				Success: false,
				Error:   "Error accessing file",
			})
		}
		return
	}

	// Verify file extension is supported (audio extensions + mkv for recordings)
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(decodedFilename)), ".")
	supportedExts := config.GetSupportedAudioExtensions(s.configFile)

	// Add mkv as supported extension for recording files
	allSupportedExts := append(supportedExts, "mkv")

	supported := false
	for _, supportedExt := range allSupportedExts {
		if ext == strings.ToLower(supportedExt) {
			supported = true
			break
		}
	}

	if !supported {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "File type not supported",
		})
		return
	}

	// Delete the file
	if err := os.Remove(filePath); err != nil {
		slog.Error("Failed to delete recording file", "file", decodedFilename, "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to delete file: %v", err),
		})
		return
	}

	slog.Info("Recording file deleted", "file", decodedFilename)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(GenericResponse{
		Success: true,
		Message: fmt.Sprintf("Successfully deleted recording: %s", decodedFilename),
	})
}

// getActiveProfileName returns the active profile name from config file
func getActiveProfileName(configFile string) string {
	if configFile == "" {
		return ""
	}

	v := viper.New()
	v.SetConfigFile(configFile)
	if err := v.ReadInConfig(); err != nil {
		slog.Warn("Failed to read config file for active profile", "error", err)
		return ""
	}

	var rootConfig config.RootConfig
	if err := v.Unmarshal(&rootConfig); err != nil {
		slog.Warn("Failed to unmarshal config for active profile", "error", err)
		return ""
	}

	if rootConfig.ActiveConfig == "" {
		// If no active config is set, try to return the first available config
		for configName := range rootConfig.Configs {
			return configName
		}
		return ""
	}

	return rootConfig.ActiveConfig
}

// isPathWithinDir reports whether path is dir itself or a descendant of dir.
// Both arguments must already be cleaned, absolute paths. Unlike a plain
// strings.HasPrefix check, this is not fooled by sibling directories that
// share a name prefix (e.g. dir "/a/Backing" and path "/a/BackingEvil/x").
func isPathWithinDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

// handleCreateConfig creates a new configuration profile
func (s *Server) handleCreateConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	var req ConfigCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid JSON payload",
		})
		return
	}

	// Validate request
	if req.Name == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Configuration name is required",
		})
		return
	}

	// TODO: Implement YAML manipulation
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(GenericResponse{
		Success: false,
		Error:   "Configuration creation not yet implemented",
	})
}

// handleUpdateConfig updates an existing configuration profile
func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Extract profile name from URL
	profileName := r.URL.Path[len("/api/config/update/"):]
	if profileName == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Profile name is required",
		})
		return
	}

	var req ConfigUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid JSON payload",
		})
		return
	}

	// TODO: Implement YAML manipulation
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(GenericResponse{
		Success: false,
		Error:   "Configuration update not yet implemented",
	})
}

// handleDeleteConfig deletes a configuration profile
func (s *Server) handleDeleteConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Extract profile name from URL
	profileName := r.URL.Path[len("/api/config/delete/"):]
	if profileName == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Profile name is required",
		})
		return
	}

	// Prevent deletion of active profile
	if profileName == s.currentProfile() {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Cannot delete the currently active profile",
		})
		return
	}

	// TODO: Implement YAML manipulation
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(GenericResponse{
		Success: false,
		Error:   "Configuration deletion not yet implemented",
	})
}

// handleCloneConfig clones an existing configuration profile
func (s *Server) handleCloneConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Extract profile name from URL
	sourceProfile := r.URL.Path[len("/api/config/clone/"):]
	if sourceProfile == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Source profile name is required",
		})
		return
	}

	var req struct {
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid JSON payload",
		})
		return
	}

	if req.NewName == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "New profile name is required",
		})
		return
	}

	// TODO: Implement YAML manipulation
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(GenericResponse{
		Success: false,
		Error:   "Configuration cloning not yet implemented",
	})
}

// RecordingInfo represents information about a recording file
type RecordingInfo struct {
	Success   bool    `json:"success"`
	FileName  string  `json:"file_name"`
	FilePath  string  `json:"file_path"`
	FileSize  int64   `json:"file_size"`
	Duration  float64 `json:"duration,omitempty"`
	CreatedAt string  `json:"created_at"`
	Error     string  `json:"error,omitempty"`
	// Files lists every file of the latest session: one file, or every take
	// of an auto takes session, in order.
	Files []SessionFile `json:"files,omitempty"`
}

// SessionFile is one playable file of the latest session.
type SessionFile struct {
	FileName  string `json:"file_name"`
	FileSize  int64  `json:"file_size"`
	CreatedAt string `json:"created_at"`
}

var takeNameRe = regexp.MustCompile(`^(.+)-take\d{2}$`)

// sessionFiles returns latestFile, or, when it is a take (<song>-takeNN), every
// take of the same session with the same extension, in take order.
func sessionFiles(latestFile string) []string {
	dir, base := filepath.Split(latestFile)
	ext := filepath.Ext(base)
	m := takeNameRe.FindStringSubmatch(strings.TrimSuffix(base, ext))
	if m == nil {
		return []string{latestFile}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{latestFile}
	}
	var files []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ext {
			continue
		}
		if tm := takeNameRe.FindStringSubmatch(strings.TrimSuffix(name, ext)); tm != nil && tm[1] == m[1] {
			files = append(files, filepath.Join(dir, name))
		}
	}
	sort.Strings(files)
	return files
}

// LocalFileInfo represents information about the last local file
type LocalFileInfo struct {
	Success  bool   `json:"success"`
	FileName string `json:"file_name"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

// UploadFileResponse represents the response for file upload
type UploadFileResponse struct {
	Success  bool   `json:"success"`
	FileName string `json:"file_name"`
	FileSize int64  `json:"file_size"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

// handleLatestRecording returns information about the latest recording
func (s *Server) handleLatestRecording(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get the output directory from current config
	outputDir := s.currentConfig().Output.Directory

	// Expand tilde
	if strings.HasPrefix(outputDir, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			outputDir = filepath.Join(home, outputDir[2:])
		}
	}

	// Find the latest recording file
	latestFile, err := findLatestRecording(outputDir)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(RecordingInfo{
			Success: false,
			Error:   "No recordings found",
		})
		return
	}

	// Get file info
	info, err := os.Stat(latestFile)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(RecordingInfo{
			Success: false,
			Error:   "Failed to get file info",
		})
		return
	}

	fileName := filepath.Base(latestFile)

	var files []SessionFile
	for _, f := range sessionFiles(latestFile) {
		fi, err := os.Stat(f)
		if err != nil {
			continue
		}
		files = append(files, SessionFile{
			FileName:  filepath.Base(f),
			FileSize:  fi.Size(),
			CreatedAt: fi.ModTime().Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(RecordingInfo{
		Success:   true,
		FileName:  fileName,
		FilePath:  latestFile,
		FileSize:  info.Size(),
		CreatedAt: info.ModTime().Format(time.RFC3339),
		Files:     files,
	})
}

// handleRecordingStream serves audio files for streaming
func (s *Server) handleRecordingStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL path
	path := strings.TrimPrefix(r.URL.Path, "/api/recording/")
	if path == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// URL decode the filename
	fileName, err := url.QueryUnescape(path)
	if err != nil {
		http.Error(w, "Invalid filename encoding", http.StatusBadRequest)
		return
	}

	// Get the output directory from current config
	outputDir := s.currentConfig().Output.Directory

	// Expand tilde
	if strings.HasPrefix(outputDir, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			outputDir = filepath.Join(home, outputDir[2:])
		}
	}

	filePath := filepath.Join(outputDir, fileName)

	// Security check: ensure the file is within the output directory
	cleanPath, err := filepath.Abs(filePath)
	if err != nil {
		http.Error(w, "Invalid file path", http.StatusBadRequest)
		return
	}

	cleanOutputDir, err := filepath.Abs(outputDir)
	if err != nil {
		http.Error(w, "Invalid output directory", http.StatusInternalServerError)
		return
	}

	if !isPathWithinDir(cleanPath, cleanOutputDir) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	// Check if file exists
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	// Determine content type
	ext := strings.ToLower(filepath.Ext(fileName))
	contentType := mime.TypeByExtension(ext)

	// Handle FLAC files specifically since some systems don't have the MIME type registered
	switch ext {
	case ".flac":
		contentType = "audio/flac"
	case ".wav":
		contentType = "audio/wav"
	case ".mp3":
		contentType = "audio/mpeg"
	case ".mkv":
		contentType = "video/x-matroska"
	}

	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Set headers for audio streaming
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "public, max-age=31536000")

	// Serve the file
	http.ServeFile(w, r, filePath)
}

// findLatestRecording finds the most recent recording file in the output directory
// Prioritizes HTML5-compatible formats (FLAC, WAV, MP3) over MKV
func findLatestRecording(outputDir string) (string, error) {
	// Priority order: HTML5-compatible formats first
	priorityExts := []string{".flac", ".wav", ".mp3"}
	fallbackExts := []string{".mkv"}

	allExts := append(priorityExts, fallbackExts...)

	var latestFile string
	var latestTime time.Time
	var latestPriority int = -1

	err := filepath.Walk(outputDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip files with errors
		}

		if info.IsDir() {
			if path != outputDir {
				return filepath.SkipDir // recordings sit at the top; .trash holds deleted ones
			}
			return nil
		}

		ext := strings.ToLower(filepath.Ext(path))

		// Find extension priority
		priority := -1
		for i, validExt := range allExts {
			if ext == validExt {
				priority = i
				break
			}
		}

		if priority == -1 {
			return nil // Skip non-audio files
		}

		// Prefer files with higher priority (lower index), or newer files with same priority
		if priority < latestPriority || (priority == latestPriority && info.ModTime().After(latestTime)) || latestFile == "" {
			// Special case: if we find a FLAC file that might be the mixed version of an MKV
			if ext == ".flac" {
				baseName := strings.TrimSuffix(filepath.Base(path), ".flac")
				mkvFile := filepath.Join(outputDir, baseName+".mkv")
				if _, err := os.Stat(mkvFile); err == nil {
					// This FLAC file has a corresponding MKV, it's likely the mixed version
					latestTime = info.ModTime()
					latestFile = path
					latestPriority = priority
					return nil
				}
			}

			// For other cases, check if this is newer or higher priority
			if priority < latestPriority || info.ModTime().After(latestTime) || latestFile == "" {
				latestTime = info.ModTime()
				latestFile = path
				latestPriority = priority
			}
		}

		return nil
	})

	if err != nil {
		return "", err
	}

	if latestFile == "" {
		return "", fmt.Errorf("no audio files found")
	}

	return latestFile, nil
}

// handleSetLocalFile saves the name of the last local file selected by the user
func (s *Server) handleSetLocalFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(LocalFileInfo{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Parse form data
	if err := r.ParseForm(); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(LocalFileInfo{
			Success: false,
			Error:   "Failed to parse form",
		})
		return
	}

	fileName := r.FormValue("filename")
	if fileName == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(LocalFileInfo{
			Success: false,
			Error:   "Filename is required",
		})
		return
	}

	// Store the filename (thread-safe)
	s.fileLock.Lock()
	s.lastLocalFile = fileName
	s.fileLock.Unlock()

	slog.Debug("Saved last local file", "filename", fileName)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(LocalFileInfo{
		Success:  true,
		FileName: fileName,
		Message:  "Local file preference saved",
	})
}

// handleGetLocalFile returns the name of the last local file selected by the user
func (s *Server) handleGetLocalFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(LocalFileInfo{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Get the filename (thread-safe)
	s.fileLock.RLock()
	fileName := s.lastLocalFile
	s.fileLock.RUnlock()

	if fileName == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(LocalFileInfo{
			Success: false,
			Error:   "No local file preference saved",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(LocalFileInfo{
		Success:  true,
		FileName: fileName,
		Message:  "Local file preference retrieved",
	})
}

// handleUploadLocalFile handles file upload for local audio files
func (s *Server) handleUploadLocalFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Parse multipart form (32MB max)
	err := r.ParseMultipartForm(32 << 20)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "Failed to parse multipart form",
		})
		return
	}

	// Get the uploaded file
	file, handler, err := r.FormFile("audio_file")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "No audio file provided",
		})
		return
	}
	defer file.Close()

	// Validate file type by extension
	ext := strings.ToLower(filepath.Ext(handler.Filename))
	validExts := []string{".flac", ".wav", ".mp3", ".m4a", ".ogg"}
	isValid := false
	for _, validExt := range validExts {
		if ext == validExt {
			isValid = true
			break
		}
	}

	if !isValid {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "Invalid audio file format. Supported: FLAC, WAV, MP3, M4A, OGG",
		})
		return
	}

	// Use temporary uploads directory for user-uploaded files
	tempDir := filepath.Join(os.TempDir(), "jamcapture_uploads")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "Failed to create upload directory",
		})
		return
	}

	// Create safe filename to prevent path traversal
	safeFilename := filepath.Base(handler.Filename)
	destPath := filepath.Join(tempDir, safeFilename)

	// If file already exists, add timestamp to make it unique
	if _, err := os.Stat(destPath); err == nil {
		name := strings.TrimSuffix(safeFilename, ext)
		timestamp := time.Now().Format("20060102_150405")
		safeFilename = fmt.Sprintf("%s_%s%s", name, timestamp, ext)
		destPath = filepath.Join(tempDir, safeFilename)
	}

	// Create destination file
	destFile, err := os.Create(destPath)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "Failed to create destination file",
		})
		return
	}
	defer destFile.Close()

	// Copy file content
	fileSize, err := io.Copy(destFile, file)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(UploadFileResponse{
			Success: false,
			Error:   "Failed to save file",
		})
		return
	}

	// Save this as the last local file
	s.fileLock.Lock()
	s.lastLocalFile = safeFilename
	s.fileLock.Unlock()

	slog.Info("File uploaded successfully", "filename", safeFilename, "size", fileSize)

	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(UploadFileResponse{
		Success:  true,
		FileName: safeFilename,
		FileSize: fileSize,
		Message:  "File uploaded successfully to temporary directory",
	})
}

// handleBackingtrackStream serves temporary uploaded audio files (backing tracks)
func (s *Server) handleBackingtrackStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL path
	path := strings.TrimPrefix(r.URL.Path, "/api/backingtrack/")
	if path == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// URL decode the filename
	fileName, err := url.QueryUnescape(path)
	if err != nil {
		http.Error(w, "Invalid filename encoding", http.StatusBadRequest)
		return
	}

	// Use temporary uploads directory
	tempDir := filepath.Join(os.TempDir(), "jamcapture_uploads")
	filePath := filepath.Join(tempDir, fileName)

	// Security check: ensure the file is within the temp directory
	cleanPath, err := filepath.Abs(filePath)
	if err != nil {
		http.Error(w, "Invalid file path", http.StatusBadRequest)
		return
	}

	cleanTempDir, err := filepath.Abs(tempDir)
	if err != nil {
		http.Error(w, "Invalid temp directory", http.StatusInternalServerError)
		return
	}

	if !isPathWithinDir(cleanPath, cleanTempDir) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	// Check if file exists
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		http.Error(w, "Backingtrack file not found", http.StatusNotFound)
		return
	}

	// Determine content type
	ext := strings.ToLower(filepath.Ext(fileName))
	contentType := mime.TypeByExtension(ext)

	// Handle specific audio formats
	switch ext {
	case ".flac":
		contentType = "audio/flac"
	case ".wav":
		contentType = "audio/wav"
	case ".mp3":
		contentType = "audio/mpeg"
	case ".m4a":
		contentType = "audio/mp4"
	case ".ogg":
		contentType = "audio/ogg"
	case ".mkv":
		contentType = "video/x-matroska"
	}

	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Set headers for audio streaming
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "public, max-age=3600") // 1 hour cache for backing tracks

	// Serve the file
	http.ServeFile(w, r, filePath)
}

// ===== BACKING TRACKS API HANDLERS =====

// handleBackingtracks returns the list of backing tracks
func (s *Server) handleBackingtracks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Get backing tracks from service
	backingtracks, err := s.service.ListBackingtracks()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to load backing tracks: %v", err),
		})
		return
	}

	// Get directory path
	backingDir := s.getBackingtracksDirectory()

	// Get selected backing track
	selectedName := ""
	if selected, err := s.service.GetSelectedBackingtrack(); err == nil && selected != nil {
		selectedName = selected.Name
	}

	// Supported extensions
	supportedExts := []string{"flac", "wav", "mp3"}

	response := BackingtracksResponse{
		Backingtracks:          backingtracks,
		TotalCount:             len(backingtracks),
		BackingtracksDirectory: backingDir,
		SelectedBackingtrack:   selectedName,
		SupportedExtensions:    supportedExts,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// handleSelectedBackingtrack returns the currently selected backing track
func (s *Server) handleSelectedBackingtrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	selected, err := s.service.GetSelectedBackingtrack()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to get selected backing track: %v", err),
		})
		return
	}

	if selected == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":               true,
			"selected_backingtrack": nil,
			"message":               "No backing track selected",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":               true,
		"selected_backingtrack": selected,
	})
}

// handleSelectBackingtrack sets the selected backing track
func (s *Server) handleSelectBackingtrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	var req BackingtrackSelectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid JSON payload",
		})
		return
	}

	if req.Name == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Backing track name is required",
		})
		return
	}

	if err := s.service.SetSelectedBackingtrack(req.Name); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to select backing track: %v", err),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(GenericResponse{
		Success: true,
		Message: fmt.Sprintf("Selected backing track: %s", req.Name),
	})
}

// handleConvertToBackingtrack converts a recording to a backing track
func (s *Server) handleConvertToBackingtrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	var req BackingtrackConvertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid JSON payload",
		})
		return
	}

	if req.RecordingName == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Recording name is required",
		})
		return
	}

	if err := s.service.ConvertRecordingToBackingtrack(req.RecordingName); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to convert recording: %v", err),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(GenericResponse{
		Success: true,
		Message: fmt.Sprintf("Successfully converted '%s' to backing track", req.RecordingName),
	})
}

// handleBackingtrackStreamNew streams a backing track file from the backingtracks directory
func (s *Server) handleBackingtrackStreamNew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL path
	path := strings.TrimPrefix(r.URL.Path, "/api/backingtracks/stream/")
	if path == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// URL decode the filename
	fileName, err := url.QueryUnescape(path)
	if err != nil {
		http.Error(w, "Invalid filename encoding", http.StatusBadRequest)
		return
	}

	// Get the backingtracks directory
	backingDir := s.getBackingtracksDirectory()

	filePath := filepath.Join(backingDir, fileName)

	// Security check: ensure the file is within the backingtracks directory
	cleanPath, err := filepath.Abs(filePath)
	if err != nil {
		http.Error(w, "Invalid file path", http.StatusBadRequest)
		return
	}

	cleanBackingDir, err := filepath.Abs(backingDir)
	if err != nil {
		http.Error(w, "Invalid backingtracks directory", http.StatusInternalServerError)
		return
	}

	if !isPathWithinDir(cleanPath, cleanBackingDir) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	// Check if file exists
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		http.Error(w, "Backing track not found", http.StatusNotFound)
		return
	}

	// Determine content type
	ext := strings.ToLower(filepath.Ext(fileName))
	contentType := mime.TypeByExtension(ext)

	// Handle specific audio formats
	switch ext {
	case ".flac":
		contentType = "audio/flac"
	case ".wav":
		contentType = "audio/wav"
	case ".mp3":
		contentType = "audio/mpeg"
	}

	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Set headers for audio streaming
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "public, max-age=3600") // 1 hour cache for backing tracks

	// Serve the file
	http.ServeFile(w, r, filePath)
}

// handleBackingtrackDownload serves a backing track file for download
func (s *Server) handleBackingtrackDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL
	filename := r.URL.Path[len("/api/backingtracks/download/"):]
	if filename == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// URL decode the filename
	fileName, err := url.QueryUnescape(filename)
	if err != nil {
		http.Error(w, "Invalid filename encoding", http.StatusBadRequest)
		return
	}

	// Validate filename (prevent path traversal)
	if strings.Contains(fileName, "..") || strings.Contains(fileName, "/") || strings.Contains(fileName, "\\") {
		http.Error(w, "Invalid filename", http.StatusBadRequest)
		return
	}

	// Get the backingtracks directory
	backingDir := s.getBackingtracksDirectory()

	// Construct file path
	filePath := filepath.Join(backingDir, fileName)

	// Check if file exists
	info, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "File not found", http.StatusNotFound)
		} else {
			http.Error(w, "Error accessing file", http.StatusInternalServerError)
		}
		return
	}

	// Verify file extension is supported
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(fileName)), ".")
	supportedExts := []string{"flac", "wav", "mp3"}
	supported := false
	for _, supportedExt := range supportedExts {
		if ext == strings.ToLower(supportedExt) {
			supported = true
			break
		}
	}

	if !supported {
		http.Error(w, "File type not supported", http.StatusForbidden)
		return
	}

	// Set headers for download
	contentType := mime.TypeByExtension("." + ext)
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))

	// Open and serve the file
	file, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "Error opening file", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	// Copy file to response
	_, err = io.Copy(w, file)
	if err != nil {
		slog.Error("Error serving backing track download", "file", fileName, "error", err)
	}
}

// handleDeleteBackingtrack deletes a backing track file
func (s *Server) handleDeleteBackingtrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Extract filename from URL
	filename := r.URL.Path[len("/api/backingtracks/delete/"):]
	if filename == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Filename required",
		})
		return
	}

	// URL decode the filename
	fileName, err := url.QueryUnescape(filename)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid filename encoding",
		})
		return
	}

	// Validate filename (prevent path traversal)
	if strings.Contains(fileName, "..") || strings.Contains(fileName, "/") || strings.Contains(fileName, "\\") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid filename",
		})
		return
	}

	// Get the backingtracks directory
	backingDir := s.getBackingtracksDirectory()
	filePath := filepath.Join(backingDir, fileName)

	// Check if file exists
	if _, err := os.Stat(filePath); err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(GenericResponse{
				Success: false,
				Error:   "File not found",
			})
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(GenericResponse{
				Success: false,
				Error:   "Error accessing file",
			})
		}
		return
	}

	// Delete the file
	if err := os.Remove(filePath); err != nil {
		slog.Error("Failed to delete backing track", "file", fileName, "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to delete file: %v", err),
		})
		return
	}

	slog.Info("Backing track deleted", "file", fileName)

	// If this was the selected backing track, clear the selection
	if selectedBt, _ := s.service.GetSelectedBackingtrack(); selectedBt != nil && selectedBt.Name == fileName {
		if err := s.service.SetSelectedBackingtrack(""); err != nil {
			slog.Warn("Failed to clear selected backing track after deletion", "error", err)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(GenericResponse{
		Success: true,
		Message: fmt.Sprintf("Successfully deleted backing track: %s", fileName),
	})
}

// getBackingtracksDirectory returns the resolved backing tracks directory path
func (s *Server) getBackingtracksDirectory() string {
	return s.currentConfig().BackingtracksDir()
}

// generateStatusMessage creates appropriate status messages based on current state
func (s *Server) generateStatusMessage(status service.RecordingStatus, session *service.RecordingSession) string {
	switch status {
	case service.StatusStandby:
		return ""
	case service.StatusReady:
		if session != nil && len(session.WaitingFor) > 0 {
			return fmt.Sprintf("Waiting for %s…", strings.Join(session.WaitingFor, ", "))
		}
		return "Waiting for audio sources - Please start audio playback"
	case service.StatusRecording:
		if session != nil {
			return fmt.Sprintf("Recording in progress - %s", session.SongName)
		}
		return "Recording in progress"
	case service.StatusError:
		// Get detailed error information from service
		if errorDetails := s.service.GetLastError(); errorDetails != "" {
			slog.Error("Displaying error status to user", "error_details", errorDetails)
			return errorDetails
		}
		genericError := "An error occurred during the operation"
		slog.Error("Displaying generic error status to user", "message", genericError)
		return genericError
	default:
		return ""
	}
}

// sendErrorResponse logs the error and sends a JSON error response to the client
func (s *Server) sendErrorResponse(w http.ResponseWriter, statusCode int, errorMsg string, logContext ...interface{}) {
	// Log the error with structured context
	logFields := []interface{}{"error_message", errorMsg, "status_code", statusCode}
	if len(logContext) > 0 {
		logFields = append(logFields, logContext...)
	}
	slog.Error("Sending error response to client", logFields...)

	// Send JSON error response
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": false,
		"error":   errorMsg,
	})
}

// ===== MIX PAGE AND API HANDLERS =====

// handleMixPage serves the mix interface page
func (s *Server) handleMixPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	htmlContent, err := readWebPage("static/mix.html")
	if err != nil {
		slog.Warn("Falling back to the built-in page", "page", "mix.html", "error", err)
		// Fallback to basic HTML if file not found
		htmlContent = []byte(getDefaultMixHTML())
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(htmlContent)
}

// getDefaultMixHTML provides a fallback mix interface
func getDefaultMixHTML() string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>JamCapture - Mix</title>
    <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/@picocss/pico@2/css/pico.min.css">
</head>
<body>
    <div class="container">
        <h1>🎛️ JamCapture - Mix</h1>
        <p>Mix page loaded! The HTML file could not be read from disk, but the server is working.</p>
        <a href="/">Back to main page</a>
    </div>
</body>
</html>`
}

// handleMixFiles returns the list of MKV files available for mixing
func (s *Server) handleMixFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Get MKV files from service
	files, err := s.service.ListMKVFiles()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to load MKV files: %v", err),
		})
		return
	}

	// Get directory path (recordings directory where MKV files are created)
	recordingDir := s.currentConfig().Output.Directory

	response := MixFilesResponse{
		Files:      files,
		TotalCount: len(files),
		Directory:  recordingDir,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// handleMixAnalyze analyzes an MKV file and returns track information
func (s *Server) handleMixAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	// Extract filename from URL path
	filename := r.URL.Path[len("/api/mix/analyze/"):]
	if filename == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Filename required",
		})
		return
	}

	// URL decode the filename
	decodedFilename, err := url.QueryUnescape(filename)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid filename encoding",
		})
		return
	}

	// Analyze MKV file
	analysis, err := s.service.AnalyzeMKVFile(decodedFilename)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to analyze MKV file: %v", err),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"analysis": analysis,
	})
}

// handleMixRender creates a custom mix with specified track volumes
func (s *Server) handleMixRender(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	var req MixRenderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Invalid JSON payload",
		})
		return
	}

	if req.Filename == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Filename is required",
		})
		return
	}

	if len(req.TrackVolumes) == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{
			Success: false,
			Error:   "Track volumes are required",
		})
		return
	}

	// Perform the mix with global volume if provided
	if req.GlobalVolume != nil {
		slog.Debug("Received mix request with global volume", "filename", req.Filename, "global_volume", *req.GlobalVolume, "track_volumes", req.TrackVolumes)
		if err := s.service.MixWithTrackAndGlobalVolumes(req.Filename, req.TrackVolumes, *req.GlobalVolume); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(GenericResponse{
				Success: false,
				Error:   fmt.Sprintf("Failed to create mix: %v", err),
			})
			return
		}
	} else {
		// Fallback to original method if no global volume specified
		if err := s.service.MixWithTrackVolumes(req.Filename, req.TrackVolumes); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(GenericResponse{
				Success: false,
				Error:   fmt.Sprintf("Failed to create mix: %v", err),
			})
			return
		}
	}

	// Return success with information about the generated file
	songName := strings.TrimSuffix(req.Filename, ".mkv")
	outputFile := fmt.Sprintf("%s.%s", songName, s.currentConfig().Output.Format)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":     true,
		"message":     fmt.Sprintf("Mix created successfully for %s", req.Filename),
		"output_file": outputFile,
		"stream_url":  fmt.Sprintf("/api/mix/stream/%s", outputFile),
	})
}

// handleMixStream streams generated FLAC mix files
func (s *Server) handleMixStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract filename from URL path
	filename := r.URL.Path[len("/api/mix/stream/"):]
	if filename == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	// URL decode the filename
	decodedFilename, err := url.QueryUnescape(filename)
	if err != nil {
		http.Error(w, "Invalid filename encoding", http.StatusBadRequest)
		return
	}

	// Use the recordings directory as the source for generated mixes (where they are actually saved)
	recordingDir := s.currentConfig().Output.Directory
	filePath := filepath.Join(recordingDir, decodedFilename)

	// Security check: ensure the file is within the recordings directory
	cleanPath, err := filepath.Abs(filePath)
	if err != nil {
		http.Error(w, "Invalid file path", http.StatusBadRequest)
		return
	}

	cleanRecordingDir, err := filepath.Abs(recordingDir)
	if err != nil {
		http.Error(w, "Invalid directory", http.StatusInternalServerError)
		return
	}

	if !isPathWithinDir(cleanPath, cleanRecordingDir) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	// Check if file exists
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		http.Error(w, "Mix file not found", http.StatusNotFound)
		return
	}

	// Determine content type
	ext := strings.ToLower(filepath.Ext(decodedFilename))
	contentType := mime.TypeByExtension(ext)

	// Handle specific audio formats
	switch ext {
	case ".flac":
		contentType = "audio/flac"
	case ".wav":
		contentType = "audio/wav"
	case ".mp3":
		contentType = "audio/mpeg"
	}

	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Set headers for audio streaming
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	// Mixes change frequently, so use shorter cache time
	w.Header().Set("Cache-Control", "public, max-age=60") // 1 minute cache for mixes

	// Serve the file
	http.ServeFile(w, r, filePath)
}

// handleLatestMixed returns information about the latest mixed file
func (s *Server) handleLatestMixed(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	latestMixed := s.service.GetLatestMixedFile()

	response := map[string]interface{}{
		"success":           true,
		"latest_mixed_file": latestMixed,
	}

	if latestMixed != "" {
		recordingDir := s.currentConfig().Output.Directory
		filePath := filepath.Join(recordingDir, latestMixed)

		if stat, err := os.Stat(filePath); err == nil {
			response["exists"] = true
			response["size"] = stat.Size()
			response["size_human"] = util.FormatBytes(stat.Size())
			response["mod_time"] = stat.ModTime().Format("2006-01-02 15:04:05")
		} else {
			response["exists"] = false
		}
	} else {
		response["exists"] = false
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error("Failed to encode latest mixed response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

func getLocalIP() string {
	// Try to connect to a remote address to determine local IP
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "localhost"
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String()
}

// handleGlobalSettings reads or updates global settings (GET / POST).
// Currently exposes: audio_player, recordings_directory, backingtracks_directory.
func (s *Server) handleGlobalSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch r.Method {
	case http.MethodGet:
		root, err := config.ValidateConfigurationFormat(s.configFile)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		player := ""
		recDir := ""
		btDir := ""
		if root.Globals != nil {
			player = root.Globals.AudioPlayer
			recDir = root.Globals.Output.RecordingsDirectory
			btDir = root.Globals.Output.BackingtracksDirectory
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":                 true,
			"audio_player":            player,
			"recordings_directory":    recDir,
			"backingtracks_directory": btDir,
		})

	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "failed to parse form"})
			return
		}
		player := r.FormValue("audio_player")
		if err := config.UpdateGlobalAudioPlayer(s.configFile, player); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "audio_player": player})

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "method not allowed"})
	}
}
