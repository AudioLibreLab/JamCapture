package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"gopkg.in/yaml.v3"

	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage configuration",
	Long:  `View and manage JamCapture configuration settings.`,
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show current configuration",
	RunE: func(cmd *cobra.Command, args []string) error {
		out, err := yaml.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("error marshaling config: %w", err)
		}
		fmt.Print(string(out))
		return nil
	},
}

var configEditCmd = &cobra.Command{
	Use:   "edit",
	Short: "Edit configuration file",
	RunE: func(cmd *cobra.Command, args []string) error {
		editor := os.Getenv("EDITOR")
		if editor == "" {
			editor = "nano"
		}
		configPath := os.ExpandEnv("$HOME/.config/jamcapture.yaml")
		fmt.Printf("Opening %s with %s...\n", configPath, editor)
		return fmt.Errorf("edit command not yet implemented - please edit %s manually", configPath)
	},
}

var configInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Auto-detect audio sources and write a starter configuration",
	Long: `Detect available PipeWire/JACK audio sources and generate a ready-to-use
configuration file at ~/.config/jamcapture.yaml.

If a configuration file already exists it is backed up with a timestamp suffix
before the new one is written.

One profile is generated per known audio interface. The backing track needs
no setup: every known app that plays (Chrome, Firefox, VLC, Spotify…) is
recorded on it.

After running this command you can:
  - See the backing apps:   jamcapture config sources
  - Add an app or Carla:    jamcapture config add-source
  - Inspect the config:     jamcapture config show
  - Start the server:       jamcapture serve`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		setupLogging(verboseLevel)
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		dest := configPath()

		if _, err := os.Stat(dest); err == nil {
			backup := dest + "." + time.Now().Format("20060102T150405") + ".bak"
			if err := os.Rename(dest, backup); err != nil {
				return fmt.Errorf("cannot back up existing config to %s: %w", backup, err)
			}
			fmt.Printf("Existing config backed up to: %s\n", backup)
		}

		if err := runInit(dest); err != nil {
			return err
		}

		fmt.Printf("\nConfiguration written to: %s\n\n", dest)
		fmt.Println("Next steps:")
		fmt.Println("  jamcapture config sources     — apps recorded on the backing track")
		fmt.Println("  jamcapture config add-source  — add an app it doesn't know, or Carla")
		fmt.Println("  jamcapture serve              — start the web server")
		return nil
	},
}

// autoInitConfig detects audio sources and writes a generated config to configPath.
// Called by configInitCmd and by runServe on first startup.
func autoInitConfig(configPath string) error {
	return runInit(configPath)
}

// configPath is the --config file, or the default one.
func configPath() string {
	if cfgFile != "" {
		return cfgFile
	}
	return os.ExpandEnv("$HOME/.config/jamcapture.yaml")
}

// listSources lists the PipeWire ports (tests replace it).
var listSources = func() ([]string, error) { return (&audio.PipeWireBackend{}).ListSources() }

// detectConfig detects the audio interfaces and returns a fresh config for them.
func detectConfig() (*config.RootConfig, error) {
	ports, err := listSources()
	if err != nil {
		return nil, fmt.Errorf("PipeWire is not running (%v). JamCapture records through PipeWire, the sound server of recent Linux distributions: see https://github.com/AudioLibreLab/JamCapture#install", err)
	}

	hwInputs, _ := audio.CategorizeAndGroup(ports)
	devices, genericRawPorts := config.IdentifyDevices(hwInputs)

	// Enrich unmatched hardware ports with device names from pw-dump
	descMap := audio.LookupPortDescriptions(genericRawPorts)
	namedPorts := make([]config.NamedPort, len(genericRawPorts))
	for i, g := range genericRawPorts {
		name := ""
		if len(g) > 0 {
			name = descMap[g[0]]
		}
		namedPorts[i] = config.NamedPort{Ports: g, DeviceName: name}
	}

	// Detection summary
	fmt.Println("Detected sources:")
	for _, dev := range devices {
		n := 0
		for _, ch := range dev.Template.Channels {
			if dev.ActualPorts[ch.PortSuffix] {
				n++
			}
		}
		fmt.Printf("  Hardware: %s (%d channels)\n", dev.Template.DisplayName, n)
	}
	// Group unknown ports by device name
	unknownByDevice := make(map[string]int)
	var unknownOrder []string
	for _, p := range namedPorts {
		key := p.DeviceName
		if _, exists := unknownByDevice[key]; !exists {
			unknownOrder = append(unknownOrder, key)
		}
		unknownByDevice[key]++
	}
	for _, name := range unknownOrder {
		count := unknownByDevice[name]
		if name == "" {
			fmt.Printf("  Unknown hardware: %d port(s)\n", count)
		} else {
			fmt.Printf("  Hardware: %s (%d port(s))\n", name, count)
		}
	}
	if len(devices) == 0 && len(namedPorts) == 0 {
		fmt.Println("  no audio input found: JamCapture records only what the computer plays.")
		fmt.Println("  To record an instrument too, plug in your audio interface (or turn on a microphone), then run the same command again.")
	}
	return config.GenerateConfig(devices, namedPorts), nil
}

// addNewInputs looks again for audio inputs, for a config written when there
// was none.
func addNewInputs(configPath string) error {
	detected, err := detectConfig()
	if err != nil {
		return fmt.Errorf("cannot configure JamCapture: %w", err)
	}
	if len(detected.Definitions.Channels) == 0 {
		return nil
	}
	return config.AddDetectedInputs(configPath, detected)
}

// runInit detects the audio interfaces and writes a fresh config to dest.
func runInit(dest string) error {
	root, err := detectConfig()
	if err != nil {
		return err
	}

	names := make([]string, 0, len(root.Configs))
	for name := range root.Configs {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Printf("\nGenerated profiles: %s\n", strings.Join(names, ", "))
	fmt.Printf("Active profile:     %s\n", root.ActiveConfig)

	data, err := yaml.Marshal(root)
	if err != nil {
		return fmt.Errorf("cannot serialize config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("cannot create config directory: %w", err)
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return fmt.Errorf("cannot write config to %s: %w", dest, err)
	}
	return nil
}

func init() {
	configCmd.AddCommand(configShowCmd)
	configCmd.AddCommand(configEditCmd)
	configCmd.AddCommand(configInitCmd)
	configSourcesCmd.AddCommand(configSourcesEnableCmd, configSourcesDisableCmd)
	configCmd.AddCommand(configSourcesCmd)
	configAddSourceCmd.Flags().StringVar(&addSourceMatch, "match", "", "how to recognise the app, e.g. binary:audacious or jack:^Carla$ (default: pick from the apps playing now)")
	configAddSourceCmd.Flags().StringVar(&addSourceName, "name", "", "display name (default: the app's name)")
	configAddSourceCmd.Flags().StringVar(&addSourceRole, "role", "", "backing (recorded on the backing track) or instrument (its own track); asked when not given")
	configAddSourceCmd.Flags().StringVar(&addSourceProfile, "profile", "", "profile that records the instrument (default: the active profile)")
	configCmd.AddCommand(configAddSourceCmd)
}
