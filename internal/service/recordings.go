package service

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Recording is a song or a take in the output directory: its mixed file and
// its multitrack MKV, either of which may be missing (mix failed, or the MKV
// removed by auto takes). A song split by auto takes lists them in Takes.
type Recording struct {
	Name    string      `json:"name"`
	Mixed   string      `json:"mixed"`
	MKV     string      `json:"mkv"`
	ModTime time.Time   `json:"mod_time"`
	Takes   []Recording `json:"takes,omitempty"`
}

// mixedExts are the formats a mix can have (output.format, now or before).
var mixedExts = map[string]bool{".flac": true, ".wav": true, ".mp3": true}

// takeNameRe matches a take written by SplitTakes: "<song>-takeNN".
var takeNameRe = regexp.MustCompile(`^(.+)-take\d{2}$`)

// GroupRecordings groups the files of the output directory (name -> mod
// time) into songs and their takes, newest first. Other files are ignored.
func GroupRecordings(files map[string]time.Time) []Recording {
	byName := map[string]*Recording{}
	get := func(name string) *Recording {
		if r, ok := byName[name]; ok {
			return r
		}
		r := &Recording{Name: name}
		byName[name] = r
		return r
	}
	mixedAt := map[*Recording]time.Time{}
	for file, mod := range files {
		ext := strings.ToLower(filepath.Ext(file))
		if ext != ".mkv" && !mixedExts[ext] {
			continue
		}
		r := get(strings.TrimSuffix(file, filepath.Ext(file)))
		if ext == ".mkv" {
			r.MKV = file
		} else if at := mixedAt[r]; r.Mixed == "" || mod.After(at) || (mod.Equal(at) && file < r.Mixed) {
			// A mix per format used so far: the newest one
			r.Mixed, mixedAt[r] = file, mod
		}
		if mod.After(r.ModTime) {
			r.ModTime = mod
		}
	}

	songs := map[string]*Recording{}
	var takes []*Recording
	for name, r := range byName {
		if m := takeNameRe.FindStringSubmatch(name); m != nil {
			takes = append(takes, r)
			continue
		}
		songs[name] = r
	}
	sort.Slice(takes, func(i, j int) bool { return takes[i].Name < takes[j].Name })
	for _, take := range takes {
		song := takeNameRe.FindStringSubmatch(take.Name)[1]
		parent, ok := songs[song]
		if !ok {
			parent = &Recording{Name: song}
			songs[song] = parent
		}
		parent.Takes = append(parent.Takes, *take)
		if take.ModTime.After(parent.ModTime) {
			parent.ModTime = take.ModTime
		}
	}

	out := make([]Recording, 0, len(songs))
	for _, r := range songs {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].ModTime.After(out[j].ModTime)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ListRecordings returns the songs and takes of the output directory.
func (s *JamCaptureService) ListRecordings() ([]Recording, error) {
	entries, err := os.ReadDir(s.GetConfig().Output.Directory)
	if os.IsNotExist(err) {
		return nil, nil // created by the first recording
	}
	if err != nil {
		return nil, err
	}
	files := map[string]time.Time{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed meanwhile
		}
		files[e.Name()] = info.ModTime()
	}
	return GroupRecordings(files), nil
}

// trashDir is the folder, next to the files, where deleted ones go. They
// stay trashRetention, counted from when they were trashed.
const trashDir = ".trash"

const trashRetention = 30 * 24 * time.Hour

// purgeTrash removes the files trashed more than trashRetention ago.
func purgeTrash(trash string) {
	entries, err := os.ReadDir(trash)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() || time.Since(info.ModTime()) < trashRetention {
			continue
		}
		if err := os.Remove(filepath.Join(trash, e.Name())); err == nil {
			slog.Info("Removed from trash after 30 days", "file", e.Name())
		}
	}
}

// checkTrashName refuses names that could reach outside their directory.
func checkTrashName(name string) error {
	if name == "" || name == trashDir || name == "." {
		return fmt.Errorf("invalid name: %q", name)
	}
	return validateSafeFilename(name)
}

// moveToTrash moves dir/file to dir/.trash, adding "-2", "-3"... before the
// extension when the trash already holds that name, and returns the path.
func moveToTrash(dir, file string) (string, error) {
	trash := filepath.Join(dir, trashDir)
	if err := os.MkdirAll(trash, 0755); err != nil {
		return "", err
	}
	purgeTrash(trash)
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	dest := filepath.Join(trash, file)
	for n := 2; ; n++ {
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			break
		}
		dest = filepath.Join(trash, fmt.Sprintf("%s-%d%s", base, n, ext))
	}
	if err := os.Rename(filepath.Join(dir, file), dest); err != nil {
		return "", err
	}
	// The retention counts from now, not from the recording date.
	now := time.Now()
	if err := os.Chtimes(dest, now, now); err != nil {
		slog.Warn("Cannot date the trashed file", "file", dest, "error", err)
	}
	return dest, nil
}

// ErrSongInSession is returned when deleting or remixing the song being recorded, or
// being split into takes after STOP.
var ErrSongInSession = errors.New("this song is being recorded: stop the recording first")

// songInSession reports whether name (a song or one of its takes) belongs to
// the song of the active session, or of the session being stopped.
func (s *JamCaptureService) songInSession(name string) bool {
	song := name
	if m := takeNameRe.FindStringSubmatch(name); m != nil {
		song = m[1]
	}
	s.songMu.RLock()
	current, stopping := s.currentSong, s.stoppingSong
	s.songMu.RUnlock()
	for _, n := range []string{name, song} {
		if n == stopping || (n == current && s.sessionActive()) {
			return true
		}
	}
	return false
}

// TrashRecording moves a song (its mix, its MKV and every take split from
// it) or a single take to the trash, and returns the trashed paths.
func (s *JamCaptureService) TrashRecording(name string) ([]string, error) {
	if err := checkTrashName(name); err != nil {
		return nil, err
	}
	if s.songInSession(name) {
		return nil, ErrSongInSession
	}
	// Held to the end: no mix starts on files that are moving.
	s.songMu.Lock()
	defer s.songMu.Unlock()
	if s.mixes[songOf(name)] > 0 {
		return nil, ErrSongMixing
	}
	dir := s.GetConfig().Output.Directory
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var moved []string
	gone := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		file := e.Name()
		ext := strings.ToLower(filepath.Ext(file))
		if ext != ".mkv" && !mixedExts[ext] {
			continue
		}
		base := strings.TrimSuffix(file, filepath.Ext(file))
		m := takeNameRe.FindStringSubmatch(base)
		if base != name && (m == nil || m[1] != name) {
			continue
		}
		dest, err := moveToTrash(dir, file)
		if err != nil {
			return moved, err
		}
		slog.Info("Recording moved to trash", "file", file, "to", dest)
		moved = append(moved, dest)
		gone[file] = ""
	}
	s.moveMixSettings(gone)
	s.backingtrackMutex.Lock()
	if err := s.forgetRemovedLocked(gone); err != nil {
		slog.Warn("Cannot forget the settings of a deleted song", "song", name, "error", err)
	}
	s.backingtrackMutex.Unlock()
	if len(moved) == 0 {
		return nil, fmt.Errorf("no recording named %q", name)
	}
	return moved, nil
}

// TrashBackingtrack moves a backing track file to the trash of the library. If
// REC was to play it, the most recent other one takes over.
func (s *JamCaptureService) TrashBackingtrack(name string) (string, error) {
	if err := checkTrashName(name); err != nil {
		return "", err
	}
	s.backingtrackMutex.Lock()
	defer s.backingtrackMutex.Unlock()
	dir := s.getBackingtracksDirectory()
	if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.IsDir() {
		return "", fmt.Errorf("no backing track named %q", name)
	}
	dest, err := moveToTrash(dir, name)
	if err != nil {
		return "", err
	}
	slog.Info("Backing track moved to trash", "file", name, "to", dest)
	if err := s.setAsideTrackSettingsLocked(name); err != nil {
		slog.Warn("Cannot set aside the settings of a backing track", "file", name, "error", err)
	}
	if selected, err := s.getSelectedBackingtrackName(); err != nil || selected != name {
		return dest, nil
	}
	next := ""
	others, err := s.listBackingtracksLocked()
	if err != nil {
		slog.Warn("Cannot list the other backing tracks", "error", err)
	} else if len(others) > 0 {
		next = others[0].Name // newest first
	}
	if err := s.selectBackingtrackLocked(next); err != nil {
		slog.Warn("Cannot change the current backing track", "to", next, "error", err)
	}
	return dest, nil
}
