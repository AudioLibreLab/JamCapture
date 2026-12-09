package service

import (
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
	for file, mod := range files {
		ext := strings.ToLower(filepath.Ext(file))
		if ext != ".mkv" && !mixedExts[ext] {
			continue
		}
		r := get(strings.TrimSuffix(file, filepath.Ext(file)))
		if ext == ".mkv" {
			r.MKV = file
		} else if r.Mixed == "" || ext == ".flac" {
			r.Mixed = file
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
