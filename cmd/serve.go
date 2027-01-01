package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/server"
	"github.com/audiolibrelab/jamcapture/internal/systray"
	"github.com/spf13/cobra"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the web server with optional system tray",
	Long: `Start the JamCapture web server to control recording via a web interface.
By default it listens on this computer only. Use --lan (or set lan: true under
globals in the configuration) to control recording from a phone or tablet on the same
network: the server then prints the local network URL to open on it.

By default, if system tray is supported, it will also start a system tray icon for
desktop control. Use --no-tray to disable the system tray and run in headless mode.`,
	RunE: runServe,
}

func init() {
	serveCmd.Flags().String("port", "8080", "port for the web server")
	serveCmd.Flags().Bool("no-tray", false, "disable system tray (run in headless mode)")
	serveCmd.Flags().Bool("lan", false, "open the web server to the network, to control it from a phone (default: this computer only)")
}

func runServe(cmd *cobra.Command, args []string) error {
	port, _ := cmd.Flags().GetString("port")
	noTray, _ := cmd.Flags().GetBool("no-tray")
	lan, _ := cmd.Flags().GetBool("lan")
	lanGiven := cmd.Flags().Changed("lan")

	// Handle config file path - use default if not specified
	configPath := cfgFile
	if configPath == "" {
		configPath = os.ExpandEnv("$HOME/.config/jamcapture.yaml")
	}

	// Check system tray support
	traySupported := systray.IsSupportedVerbose()
	enableTray := traySupported && !noTray

	if noTray {
		slog.Info("System tray disabled by user request")
	} else if !traySupported {
		slog.Info("System tray not supported on this system, running in headless mode")
	}

	// Auto-generate config if absent or invalid
	if err := ensureValidConfig(configPath); err != nil {
		return err
	}

	// Convert port to int for system tray
	portInt, err := strconv.Atoi(port)
	if err != nil {
		return fmt.Errorf("invalid port number: %s", port)
	}

	// Start server with optional system tray
	return startServer(configPath, portInt, enableTray, lan, lanGiven)
}

// closing are the signals that close JamCapture: Ctrl+C, a log out or a shut
// down, a closed terminal.
var closing = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}

// startServer starts the web server with optional system tray integration
// lan, when given on the command line (lanGiven), overrides the config's globals.lan.
func startServer(configPath string, port int, enableTray, lan, lanGiven bool) error {
	portStr := fmt.Sprintf("%d", port)

	if enableTray {
		slog.Info("Starting JamCapture with system tray and web server", "port", port, "config", configPath)

		// Create web server first (it owns the service)
		portStr := fmt.Sprintf("%d", port)
		srv, err := server.New(configPath, portStr)
		if err != nil {
			return fmt.Errorf("failed to create server: %w", err)
		}
		srv.ApplyLANFlag(lan, lanGiven)

		// Get the service instance from the server
		svc := srv.GetService()

		var wg sync.WaitGroup
		_, cancel := context.WithCancel(context.Background())
		defer cancel()

		// Start web server in background
		wg.Add(1)
		go func() {
			defer wg.Done()
			slog.Info("Starting web server", "port", port)
			if err := srv.Start(); err != nil {
				slog.Error("Web server error", "error", err)
			}
		}()

		// Wait a moment for web server to start
		time.Sleep(500 * time.Millisecond)

		// Create system tray using the shared service from the server
		tray := systray.New(svc, port)

		// Handle graceful shutdown
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, closing...)

		go func() {
			<-sigChan
			slog.Info("Received shutdown signal")
			svc.FinishSession()
			cancel()
			// Shutdown web server first
			srv.Shutdown()
			// Quit system tray to unblock Run()
			tray.Shutdown()
		}()

		// Run system tray (this blocks until quit button or external signal)
		tray.Run()

		// Tray exited — shut down web server and wait
		srv.Shutdown()
		cancel()
		wg.Wait()

		slog.Info("JamCapture stopped")
		return nil

	} else {
		// Headless mode (original behavior)
		slog.Info("JamCapture web server starting (headless mode)", "port", port, "config", configPath)

		// Create and start the web server
		srv, err := server.New(configPath, portStr)
		if err != nil {
			return fmt.Errorf("failed to create server: %w", err)
		}
		srv.ApplyLANFlag(lan, lanGiven)

		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, closing...)
		go func() {
			<-sigChan
			slog.Info("Received shutdown signal")
			srv.GetService().FinishSession()
			srv.Shutdown()
		}()

		// Start server (this blocks)
		if err := srv.Start(); err != nil {
			return fmt.Errorf("server failed: %w", err)
		}

		return nil
	}
}

// ensureValidConfig generates a config if absent or empty, and completes one
// written when there was no audio input. If the file exists but is
// invalid it returns a clear error — the user should fix it or run
// 'jamcapture config init' to regenerate.
func ensureValidConfig(configPath string) error {
	if config.Exists(configPath) {
		root, valErr := config.ValidateConfigurationFormat(configPath)
		if valErr != nil {
			return fmt.Errorf("invalid config file %s: %w\nFix it manually or run 'jamcapture config init' to regenerate", configPath, valErr)
		}
		if len(root.Definitions.Channels) == 0 {
			return addNewInputs(configPath)
		}
		return nil
	}

	slog.Info("No config file found — auto-detecting audio sources", "path", configPath)
	if initErr := autoInitConfig(configPath); initErr != nil {
		return fmt.Errorf("cannot configure JamCapture: %w", initErr)
	}
	slog.Info("Config written from detected sources", "path", configPath)
	fmt.Printf("Config written to %s — edit it to customise volumes and profiles.\n", configPath)
	return nil
}
