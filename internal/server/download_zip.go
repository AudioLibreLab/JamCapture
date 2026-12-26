package server

import (
	"archive/zip"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// zipEntry is a file to put in an archive, under a name.
type zipEntry struct{ name, path string }

// handleDownloadSeveral sends several files as one zip archive, written as it
// is sent: ?file=<recording>&file=...&backing=<backing track>. A file that is
// no longer there does not stop the others: "not included.txt" names it.
func (s *Server) handleDownloadSeveral(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	recordingExts := append([]string{"mkv"}, config.GetSupportedAudioExtensions(s.configFile)...)
	entries, missing := zipEntries(query["file"], s.currentConfig().Output.Directory, "", recordingExts)
	backing, missingBacking := zipEntries(query["backing"], s.getBackingtracksDirectory(), "backing tracks/", []string{"flac", "wav", "mp3"})
	entries = append(entries, backing...)
	missing = append(missing, missingBacking...)
	if len(entries) == 0 {
		http.Error(w, "None of these files is there", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="JamCapture-%s.zip"`, time.Now().Format("2006-01-02")))
	archive := zip.NewWriter(w)
	for _, e := range entries {
		if err := addToZip(archive, e); err != nil {
			slog.Warn("Download of several files stopped", "file", e.name, "error", err)
			// Cut the connection: the browser must not take it for complete.
			panic(http.ErrAbortHandler)
		}
	}
	if len(missing) > 0 {
		if note, err := archive.Create("not included.txt"); err == nil {
			fmt.Fprintf(note, "These files could not be read:\n%s\n", strings.Join(missing, "\n"))
		}
	}
	if err := archive.Close(); err != nil {
		slog.Warn("Download of several files stopped", "error", err)
	}
}

// zipEntries finds these files of a folder, each once; missing has the names
// of the others. Only audio files, never one of another folder.
func zipEntries(names []string, dir, prefix string, exts []string) (entries []zipEntry, missing []string) {
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		ext := strings.TrimPrefix(filepath.Ext(name), ".")
		path := filepath.Join(dir, name)
		if strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) || !slices.ContainsFunc(exts, func(e string) bool { return strings.EqualFold(e, ext) }) {
			missing = append(missing, name)
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			missing = append(missing, name)
			continue
		}
		entries = append(entries, zipEntry{name: prefix + name, path: path})
	}
	return entries, missing
}

// addToZip copies a file as it is: audio hardly compresses.
func addToZip(archive *zip.Writer, e zipEntry) error {
	file, err := os.Open(e.path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := &zip.FileHeader{Name: e.name, Method: zip.Store}
	if info, err := file.Stat(); err == nil {
		header.Modified = info.ModTime()
	}
	out, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, file)
	return err
}
