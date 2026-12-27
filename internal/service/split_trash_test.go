package service

import (
	"path/filepath"
	"testing"
)

// The takes leave out what was played between the songs: the full session goes
// to the trash, never away for good.
func TestAutoTakesKeepTheSessionInTheTrash(t *testing.T) {
	jcs, cfg := newSessionService(t)
	jcs.SetTakesMode(true, false)
	recordSession(t, jcs, cfg, nil)
	if got := listDir(t, filepath.Join(cfg.Output.Directory, trashDir)); got != "song.mkv" {
		t.Errorf("in the trash: %q, want song.mkv", got)
	}
	if got := listDir(t, cfg.Output.Directory); got != "song-take01.mkv,song-take02.mkv" {
		t.Errorf("files: %s", got)
	}
}
