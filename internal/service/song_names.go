package service

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/util"
)

// songDateRe matches the date DatedSongName adds.
var songDateRe = regexp.MustCompile(`_\d{8}_\d{6}$`)

const (
	maxSongName  = 100 // characters
	maxSongBytes = 200 // a file name has 255 at most, with its date, take and extension
)

// repeatRe matches what uniqueSongName adds to a name already used.
var repeatRe = regexp.MustCompile(`_take\d+$`)

// SongPrefix returns the name the musician gave to a recording: without the
// take number, the date and the suffix of a name used twice.
func SongPrefix(name string) string {
	prefix := songDateRe.ReplaceAllString(repeatRe.ReplaceAllString(songOf(name), ""), "")
	if prefix == "" {
		return name
	}
	return prefix
}

// DatedSongName returns name with the date and time, in place of the ones it
// may already end with, shortened to stay a valid song name.
func DatedSongName(name string, at time.Time) string {
	name = songDateRe.ReplaceAllString(name, "")
	if strings.TrimSpace(name) == "" {
		return name // refused by StartReady, a date must not hide it
	}
	name = strings.TrimSpace(name)
	date := at.Format("_20060102_150405")
	for utf8.RuneCountInString(name) > maxSongName-len(date) || len(name) > maxSongBytes-len(date) {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name + date
}

// loadSongName reads the saved song name; a missing or invalid one is none.
func loadSongName(configFile string) string {
	if configFile == "" {
		return ""
	}
	root, err := config.ValidateConfigurationFormat(configFile)
	if err != nil || validateFileName(root.SongName) != "" {
		return ""
	}
	return root.SongName
}

// SuggestedSongName is the name for the next take: the last one the musician
// typed, or the default.
func (s *JamCaptureService) SuggestedSongName() string {
	s.songMu.RLock()
	defer s.songMu.RUnlock()
	if s.savedSong != "" {
		return s.savedSong
	}
	return GenerateDefaultSongName()
}

// SetSongName remembers the name the musician typed, across restarts; ""
// goes back to the default.
func (s *JamCaptureService) SetSongName(name string) error {
	if name != "" {
		if msg := validateFileName(name); msg != "" {
			return errors.New(msg)
		}
	}
	// Held across the write: the name suggested is always the one saved.
	s.saveSongMu.Lock()
	defer s.saveSongMu.Unlock()
	s.songMu.RLock()
	changed := s.savedSong != name
	s.songMu.RUnlock()
	if !changed {
		return nil
	}
	if s.configFile != "" {
		if err := config.SetSongName(s.configFile, name); err != nil {
			return err
		}
	}
	s.songMu.Lock()
	s.savedSong = name
	s.songMu.Unlock()
	return nil
}

// ErrSongMixing is returned when renaming or deleting a song while it is being
// mixed: the mix would be written under the old name, or bring the song back.
var ErrSongMixing = errors.New("this song is being mixed: try again in a moment")

// songOf returns the song a take belongs to, or name itself for a song.
func songOf(name string) string {
	if m := takeNameRe.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// mixing marks a song (or the song of a take) as being mixed, until the
// returned function is called.
func (s *JamCaptureService) mixing(name string) func() {
	song := songOf(util.SongName(s.GetConfig().Output.Directory, name, ".mkv")) // the file the mixer opens
	s.songMu.Lock()
	defer s.songMu.Unlock()
	if s.mixes == nil {
		s.mixes = map[string]int{}
	}
	s.mixes[song]++
	return func() {
		s.songMu.Lock()
		defer s.songMu.Unlock()
		if s.mixes[song]--; s.mixes[song] == 0 {
			delete(s.mixes, song)
		}
	}
}

// RenameRecording renames a song: its mix, its MKV and every take split from
// it, and their copies in the backing tracks folder, or nothing.
func (s *JamCaptureService) RenameRecording(name, newName string) error {
	if err := checkTrashName(name); err != nil {
		return err
	}
	newName = strings.TrimSpace(newName)
	if msg := validateFileName(newName); msg != "" {
		return errors.New(msg)
	}
	if songOf(name) != name {
		return fmt.Errorf("%q is a take: rename its song", name)
	}
	if songOf(newName) != newName {
		return errors.New("a song name cannot end like a take (-take01)")
	}
	if name == newName {
		return nil
	}
	// No session starts, so takes the new name, while the files move.
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.songInSession(name) {
		return ErrSongInSession
	}
	if s.songInSession(newName) {
		return fmt.Errorf("the name %q is already used", newName)
	}
	// Held to the end: no mix starts on files that are moving.
	s.songMu.Lock()
	defer s.songMu.Unlock()
	if s.mixes[name] > 0 {
		return ErrSongMixing
	}

	dir := s.GetConfig().Output.Directory
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type move struct{ from, to string }
	var moves []move
	// collect adds the files of the song in dir, and its MKV files if mkv.
	collect := func(dir string, entries []os.DirEntry, mkv bool) error {
		for _, e := range entries {
			file := e.Name()
			ext := filepath.Ext(file)
			if lower := strings.ToLower(ext); e.IsDir() || (!mixedExts[lower] && (lower != ".mkv" || !mkv)) {
				continue
			}
			base := strings.TrimSuffix(file, ext)
			switch songOf(base) {
			case newName:
				return fmt.Errorf("the name %q is already used", newName)
			case name:
				moves = append(moves, move{filepath.Join(dir, file),
					filepath.Join(dir, newName+strings.TrimPrefix(base, name)+ext)})
			}
		}
		return nil
	}
	if err := collect(dir, entries, true); err != nil {
		return err
	}
	if len(moves) == 0 {
		return fmt.Errorf("no recording named %q", name)
	}
	// Its copies in the backing tracks folder follow, or they would no longer
	// be known as this song's.
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	backingDir := s.getBackingtracksDirectory()
	copies, err := os.ReadDir(backingDir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := collect(backingDir, copies, false); err != nil {
		return err
	}
	for i, m := range moves {
		if err := os.Rename(m.from, m.to); err != nil {
			for _, done := range moves[:i] {
				if undo := os.Rename(done.to, done.from); undo != nil {
					slog.Error("Cannot undo a rename", "file", done.to, "error", undo)
				}
			}
			return err
		}
	}
	copiesMoved := map[string]string{} // and the recordings: their copy may be turned off
	mixesMoved := map[string]string{}
	for _, m := range moves {
		if strings.EqualFold(filepath.Ext(m.from), ".mkv") {
			mixesMoved[filepath.Base(m.from)] = filepath.Base(m.to)
		}
		copiesMoved[filepath.Base(m.from)] = filepath.Base(m.to)
	}
	if len(copiesMoved) > 0 {
		if err := s.renameInBackingtrackConfig(copiesMoved); err != nil {
			slog.Warn("Cannot keep the current backing track and its settings", "song", newName, "error", err)
		}
	}
	s.moveMixSettings(mixesMoved)
	slog.Info("Recording renamed", "from", name, "to", newName, "files", len(moves))
	return nil
}
