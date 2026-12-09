package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/spf13/cobra"
)

var configSourcesCmd = &cobra.Command{
	Use:   "sources",
	Short: "List the apps recorded on the backing track",
	Long: `List the apps recorded on the backing track when they play.
● marks the ones playing now. Untick one with 'config sources disable <id>'.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		root, err := config.ValidateConfigurationFormat(configPath())
		if err != nil {
			return err
		}
		nodes, err := audio.ListOutputNodes()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Cannot see the apps playing: %v\n", err)
		}
		for _, e := range root.BackingSourceList() {
			playing := " "
			if criteria, err := config.ParseCriteria(e.Match); err == nil {
				for _, n := range audio.MatchNodes(nodes, criteria) {
					if n.Running {
						playing = "●"
					}
				}
			}
			state := "enabled"
			if !e.Enabled {
				state = "disabled"
			}
			var notes []string
			if e.Custom {
				notes = append(notes, "custom")
			} else if !e.Verified {
				notes = append(notes, "not verified")
			}
			note := ""
			if len(notes) > 0 {
				note = "  (" + strings.Join(notes, ", ") + ")"
			}
			fmt.Printf("%s %-12s %-24s %s%s\n", playing, e.ID, e.Name, state, note)
		}
		return nil
	},
}

var configSourcesEnableCmd = &cobra.Command{
	Use:   "enable <id>",
	Short: "Record this app on the backing track again",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := config.SetBackingSourceEnabled(configPath(), args[0], true); err != nil {
			return err
		}
		fmt.Printf("Enabled: %s\n", args[0])
		return nil
	},
}

var configSourcesDisableCmd = &cobra.Command{
	Use:   "disable <id>",
	Short: "Never record this app on the backing track",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := config.SetBackingSourceEnabled(configPath(), args[0], false); err != nil {
			return err
		}
		fmt.Printf("Disabled: %s\n", args[0])
		return nil
	},
}

var (
	addSourceMatch   string
	addSourceName    string
	addSourceRole    string
	addSourceProfile string
)

var configAddSourceCmd = &cobra.Command{
	Use:   "add-source",
	Short: "Add an app the backing list doesn't know, or a software instrument (Carla)",
	Long: `Add an audio app to the configuration.

Without --match, start the app first: the apps playing now are listed and you
pick one. Then choose its role:
  backing     recorded on the backing track, like Chrome or Spotify
  instrument  recorded on its own track, like Carla playing your guitar

Examples:
  jamcapture config add-source
  jamcapture config add-source --match 'jack:^Carla$' --role instrument
  jamcapture config add-source --match binary:audacious --name Audacious --role backing`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		in := bufio.NewReader(os.Stdin)
		match, name, mono := addSourceMatch, addSourceName, false
		if match == "" {
			node, err := pickPlayingNode(in)
			if err != nil {
				return err
			}
			match = audio.SuggestMatch(node)
			mono = len(node.Ports) == 1
			if name == "" {
				name = node.Name
			}
		}
		if _, err := config.ParseCriterion(match); err != nil {
			return err
		}
		if name == "" {
			name = strings.TrimLeft(match[strings.Index(match, ":")+1:], "^")
			name = strings.TrimRight(name, "$")
		}
		role := addSourceRole
		if role == "" {
			role = ask(in, "Role: [b]acking track or [i]nstrument? ", "b")
		}
		id := config.SanitizeID(name)
		switch role {
		case "b", "backing":
			src := config.BackingSource{ID: id, Name: name, Match: []string{match}}
			if err := config.AddCustomBackingSource(configPath(), src); err != nil {
				return err
			}
			fmt.Printf("Added backing source: %s (%s)\n", id, match)
		case "i", "instrument":
			root, err := config.ValidateConfigurationFormat(configPath())
			if err != nil {
				return err
			}
			profile := addSourceProfile
			if profile == "" {
				profile = root.ActiveConfig
			}
			def := config.ChannelDefinition{ID: id, Name: id, Type: "software", Match: []string{match}, AudioMode: "stereo", Volume: 1}
			if mono {
				def.AudioMode = "mono"
			}
			if err := config.AddInstrumentChannel(configPath(), def, profile); err != nil {
				return err
			}
			fmt.Printf("Added instrument: %s (%s) to profile %s\n", id, match, profile)
		default:
			return fmt.Errorf("role must be backing or instrument, got %q", role)
		}
		return nil
	},
}

// pickPlayingNode lists the apps with audio outputs and asks for one.
func pickPlayingNode(in *bufio.Reader) (audio.OutputNode, error) {
	nodes, err := audio.ListOutputNodes()
	if err != nil {
		return audio.OutputNode{}, err
	}
	if len(nodes) == 0 {
		return audio.OutputNode{}, fmt.Errorf("no app is playing: start it, or give --match")
	}
	fmt.Println("Apps with audio now (● playing):")
	for i, n := range nodes {
		playing := " "
		if n.Running {
			playing = "●"
		}
		fmt.Printf("  %d) %s %s  [%s]\n", i+1, playing, n.Name, audio.SuggestMatch(n))
	}
	choice := ask(in, "Which one? ", "")
	i, err := strconv.Atoi(choice)
	if err != nil || i < 1 || i > len(nodes) {
		return audio.OutputNode{}, fmt.Errorf("no such app: %q", choice)
	}
	return nodes[i-1], nil
}

// ask prints a prompt and returns the trimmed answer, or def when empty.
func ask(in *bufio.Reader, prompt, def string) string {
	fmt.Print(prompt)
	line, _ := in.ReadString('\n')
	if line = strings.TrimSpace(line); line != "" {
		return line
	}
	return def
}
