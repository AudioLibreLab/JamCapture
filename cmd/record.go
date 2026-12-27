package cmd

import (
	"errors"
	"fmt"
	"github.com/audiolibrelab/jamcapture/internal/service"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

var recordCmd = &cobra.Command{
	Use:   "record [song-name]",
	Short: "Record guitar input and system audio",
	Long: `Record audio from guitar input and system audio monitor simultaneously.
The recording will be saved as an MKV file with separate tracks for guitar and backing audio.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		songName := args[0]
		autoTakes, _ := cmd.Flags().GetBool("auto-takes")
		keepFull, _ := cmd.Flags().GetBool("keep-full")
		if keepFull && !autoTakes {
			return fmt.Errorf("--keep-full requires --auto-takes")
		}
		slog.Info("Record command started", "song_name", songName)

		// Create log writer based on verbose level
		var logWriter *os.File
		if verboseLevel >= 1 {
			logWriter = os.Stderr
		}

		// Create service instance
		slog.Debug("Creating service instance")
		svc := service.New(cfg, cfgFile, logWriter)

		svc.SetTakesMode(autoTakes, keepFull)

		// Start ready state - recording will start automatically when sources are available
		slog.Info("Calling StartReady to begin source monitoring")
		effectiveName, err := svc.StartReady(songName)
		if err != nil {
			slog.Error("StartReady failed", "error", err)
			return fmt.Errorf("failed to start ready: %w", err)
		}
		// Follow the rename when the requested name was already taken, so the
		// auto-mix below operates on the file we just recorded.
		songName = effectiveName

		slog.Info("Waiting for audio sources... Recording will start automatically - Press Ctrl+C to stop")

		// Handle interruption
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

		// Wait for interrupt signal, or for a recording that stops by itself
		check := time.NewTicker(500 * time.Millisecond)
		defer check.Stop()
	wait:
		for {
			select {
			case <-sigChan:
				break wait
			case <-check.C:
				if status, _ := svc.GetRecordingStatus(); status == service.StatusError {
					if err := svc.Mix(songName); err != nil { // the file may not be there
						slog.Debug("Nothing to mix", "song", songName, "error", err)
					}
					return errors.New(svc.GetLastError())
				}
			}
		}
		slog.Info("Stopping recording...")

		// Check current status and stop appropriately
		status, _ := svc.GetRecordingStatus()
		switch status {
		case service.StatusRecording:
			// Recording in progress, stop recording (split if --auto-takes)
			res, err := svc.StopSession()
			if err != nil {
				return fmt.Errorf("failed to stop recording: %w", err)
			}
			slog.Info("Recording stopped successfully")

			// Auto takes: mix each take instead of the original
			toMix := []string{songName}
			switch {
			case res.TakesErr != nil:
				slog.Error("Auto takes failed, full recording kept", "song", songName, "error", res.TakesErr)
			case autoTakes && len(res.Takes) == 0:
				slog.Info("Auto takes: fewer than two takes found, full recording kept", "song", songName)
			case len(res.Takes) > 0:
				slog.Info("Auto takes: recording split", "song", songName, "takes", res.Takes)
				toMix = res.Takes
				// Later pipeline steps work on the last take
				songName = res.Takes[len(res.Takes)-1]
			}

			// Auto-mix the recording
			for _, song := range toMix {
				slog.Info("Auto-mixing recording...", "song", song)
				if err := svc.Mix(song); err != nil {
					slog.Error("Auto-mix failed", "song", song, "error", err)
					// Don't return error, the recording was saved successfully
				} else {
					slog.Info("Auto-mix completed successfully", "song", song)
				}
			}

		case service.StatusReady:
			// Ready state (waiting for sources), cancel ready
			if err := svc.CancelReady(); err != nil {
				return fmt.Errorf("failed to cancel ready state: %w", err)
			}
			slog.Info("Ready state cancelled, returned to standby")

		default:
			slog.Info("No recording in progress, nothing to stop")
		}

		// Execute pipeline if specified
		return executePipeline(songName, 'r')
	},
}

func init() {
	recordCmd.Flags().StringP("output", "o", "", "output directory (overrides config)")
	recordCmd.Flags().Bool("auto-takes", false, "at stop, split the recording into takes on the backing track silences (later pipeline steps use the last take)")
	recordCmd.Flags().Bool("keep-full", false, "with --auto-takes, keep the full recording next to the takes")
}
