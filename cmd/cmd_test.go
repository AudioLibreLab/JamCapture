package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/testutil"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// setup writes a configuration file and returns it with its recordings folder.
func setup(t *testing.T, files ...string) (cfgPath, dir string) {
	t.Helper()
	dir = t.TempDir()
	cfgPath = filepath.Join(t.TempDir(), "jamcapture.yaml")
	content := fmt.Sprintf(`version: 2
active_config: p
audio: {sample_rate: 48000}
definitions:
  channels:
    - {id: guitar, name: guitar, type: hardware, sources: ["in"], audioMode: mono, volume: 1}
configs:
  p:
    channels: [{ref: guitar}]
    output: {directory: %q, format: flac}
supported_audio_extensions: [flac]
`, dir)
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return cfgPath, dir
}

// out is shared by all runs: cobra's completion command keeps the first one.
var out bytes.Buffer

// jamcapture runs the command line as typed, from a clean state and without
// the configuration of the user running the tests, and returns what cobra
// printed.
func jamcapture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return jamcaptureErr(t, &bytes.Buffer{}, args...)
}

// jamcaptureErr is jamcapture with the error output written to errOut.
func jamcaptureErr(t *testing.T, errOut *bytes.Buffer, args ...string) (string, error) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	reset := func(f *pflag.Flag) {
		f.Value.Set(f.DefValue)
		f.Changed = false
	}
	for _, c := range append([]*cobra.Command{rootCmd}, rootCmd.Commands()...) {
		c.Flags().VisitAll(reset)
		c.PersistentFlags().VisitAll(reset)
	}
	cfg = nil
	out.Reset()
	rootCmd.SetOut(&out)
	rootCmd.SetErr(errOut)
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return out.String(), err
}

// Wrong command lines are refused before anything is recorded or mixed.
func TestWrongCommandLines(t *testing.T) {
	cfgPath, _ := setup(t)
	for _, c := range []struct{ args, want string }{
		{"record Blues --keep-full", "requires --auto-takes"},
		{"record Blues -p rx", "invalid pipeline step: 'x'"},
		{"run Blues", "no pipeline specified"},
		{"Blues", "no pipeline specified"}, // as "run Blues"
		{"mix", "accepts 1 arg"},
		{"mix Missing", "input file not found"},
		{"mix Missing --profile nope", "nope"},
	} {
		args := append(strings.Fields(c.args), "--config", cfgPath)
		if _, err := jamcapture(t, args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("jamcapture %s: error %v, want %q", c.args, err, c.want)
		}
	}
}

func TestMixCommands(t *testing.T) {
	for _, args := range [][]string{
		{"mix", "Blues in A"},
		{"mix", "Blues in A", "-g", "2", "-d", "10"},
		{"run", "Blues in A", "-p", "m"},
		{"Blues in A", "-p", "m"},
	} {
		cfgPath, dir := setup(t)
		testutil.MKV(t, filepath.Join(dir, "Blues in A.mkv"), 1, testutil.Track{Title: "guitar", Expr: testutil.Tone})
		if _, err := jamcapture(t, append(args, "--config", cfgPath)...); err != nil {
			t.Errorf("jamcapture %q: %v", args, err)
		}
		if info, err := os.Stat(filepath.Join(dir, "Blues in A.flac")); err != nil || info.Size() == 0 {
			t.Errorf("jamcapture %q: no mix: %v", args, err)
		}
	}
}

// Tab after a command suggests the songs it can work on.
func TestSongNameCompletion(t *testing.T) {
	cfgPath, _ := setup(t, "Blues in A_20261210_112200.mkv", "Blues in A_20261210_112200.flac",
		"Blues in A_20261211_090000.mkv", "Split-take01.mkv", "Split-take01.flac", "OnlyMix.flac")
	for _, c := range []struct{ command, typed, want string }{
		// New recordings: the name without its date, once
		{"record", "", "Blues in A,OnlyMix,Split"},
		{"record", "bl", "Blues in A"}, // the program ignores the case
		{"run", "Sp", "Split,Split-take01"},
		// Existing files: their full name
		{"mix", "", "Blues in A_20261210_112200,Blues in A_20261211_090000,Split-take01"},
		{"play", "", "Blues in A_20261210_112200,OnlyMix,Split-take01"},
		{"info", "Blues", "Blues in A_20261210_112200,Blues in A_20261211_090000"},
		{"mix", "zz", ""},
	} {
		out, err := jamcapture(t, "__complete", "--config", cfgPath, c.command, c.typed)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		directive := ""
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if strings.HasPrefix(line, ":") {
				directive = line
				continue
			}
			got = append(got, line)
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s %q: %s, want %s", c.command, c.typed, strings.Join(got, ","), c.want)
		}
		if want := fmt.Sprintf(":%d", cobra.ShellCompDirectiveNoFileComp); directive != want {
			t.Errorf("%s: directive %s, want %s (no file names)", c.command, directive, want)
		}
	}
	// One song per command: nothing after it.
	if out, _ := jamcapture(t, "__complete", "--config", cfgPath, "mix", "Split-take01", ""); strings.Contains(out, "Split") {
		t.Errorf("a second song is suggested: %s", out)
	}
}

// play opens the mix in the configured format only: no other is suggested.
func TestPlayCompletionFollowsTheFormat(t *testing.T) {
	cfgPath, _ := setup(t, "Both.flac", "Both.wav", "Flac.flac", "Wav.wav")
	out, err := jamcapture(t, "__complete", "--config", cfgPath, "play", "")
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("Both\nFlac\n:%d\n", cobra.ShellCompDirectiveNoFileComp)
	if out != want {
		t.Errorf("play suggests %q, want %q", out, want)
	}
}

// The completion script can be installed before any configuration exists.
func TestCompletionScriptWithoutConfig(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		out, err := jamcapture(t, "completion", shell)
		if err != nil || !strings.Contains(out, "jamcapture") {
			t.Errorf("completion %s: %d bytes, error %v", shell, len(out), err)
		}
	}
}
