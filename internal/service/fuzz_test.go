package service

import (
	"path/filepath"
	"strings"
	"testing"
)

// Any name the file name check accepts stays inside the folder it is joined to.
// Run longer with go test ./internal/service -run '^$' -fuzz FuzzSafeFilenameStaysInFolder -fuzztime 1m
func FuzzSafeFilenameStaysInFolder(f *testing.F) {
	for _, seed := range []string{"song.flac", "..", "../x", "a/b", "a\\b", ".", "...", "", "/etc/passwd", "song..flac"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		if validateSafeFilename(name) != nil {
			return
		}
		dir := "/home/user/Recordings"
		rel, err := filepath.Rel(dir, filepath.Join(dir, name))
		if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("accepted name %q leaves the folder (rel %q)", name, rel)
		}
	})
}
