// Package util provides small helper functions shared across JamCapture packages.
package util

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// InFileName tells whether a song name may have this character: the letters
// and digits of any language, space, hyphen, underscore and apostrophe.
func InFileName(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || strings.ContainsRune(" -_'’", r)
}

// CleanFileName sanitizes a filename for use on disk.
// Allows: what InFileName does, without spaces around the name.
func CleanFileName(name string) string {
	var result strings.Builder
	for _, r := range name {
		if InFileName(r) {
			result.WriteRune(r)
		}
	}
	return strings.TrimSpace(result.String())
}

// SongName returns the name of the files of a song in dir. A file copied by hand
// may have a name that JamCapture would not give: it is used as it is.
func SongName(dir, song, ext string) string {
	if song != "" && song == filepath.Base(song) {
		if info, err := os.Stat(filepath.Join(dir, song+ext)); err == nil && info.Mode().IsRegular() {
			return song
		}
	}
	return CleanFileName(song)
}

// FormatBytes formats a byte count in human readable form (e.g. "1.5 MB").
func FormatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
