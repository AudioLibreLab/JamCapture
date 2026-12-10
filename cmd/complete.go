package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
	"github.com/spf13/cobra"
)

func init() {
	recordCmd.ValidArgsFunction = completeSong(func(_ *config.Config, r service.Recording) []string {
		return []string{service.SongPrefix(r.Name)}
	})
	runCmd.ValidArgsFunction = completeSong(func(_ *config.Config, r service.Recording) []string {
		return []string{service.SongPrefix(r.Name), r.Name}
	})
	mixCmd.ValidArgsFunction = completeSong(func(_ *config.Config, r service.Recording) []string {
		if r.MKV == "" {
			return nil
		}
		return []string{r.Name}
	})
	playCmd.ValidArgsFunction = completeSong(func(c *config.Config, r service.Recording) []string {
		// play opens the mix in the configured format only
		if _, err := os.Stat(filepath.Join(c.Output.Directory, r.Name+"."+c.Output.Format)); err != nil {
			return nil
		}
		return []string{r.Name}
	})
	infoCmd.ValidArgsFunction = completeSong(func(_ *config.Config, r service.Recording) []string {
		return []string{r.Name}
	})
}

// completeSong suggests, for the Tab key, the names given by names for each
// existing song and take.
func completeSong(names func(*config.Config, service.Recording) []string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		// The configuration is not loaded yet when the shell asks.
		file := cfgFile
		if file == "" {
			file = os.ExpandEnv("$HOME/.config/jamcapture.yaml")
		}
		loaded, err := config.LoadWithProfile(file, profile)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		songs, err := service.New(loaded, file, nil).ListRecordings()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var out []string
		for _, song := range songs {
			for _, r := range append([]service.Recording{song}, song.Takes...) {
				if r.Mixed == "" && r.MKV == "" {
					continue // only its takes are left
				}
				for _, name := range names(loaded, r) {
					if strings.HasPrefix(strings.ToLower(name), strings.ToLower(typed)) {
						out = append(out, name)
					}
				}
			}
		}
		slices.Sort(out)
		return slices.Compact(out), cobra.ShellCompDirectiveNoFileComp
	}
}
