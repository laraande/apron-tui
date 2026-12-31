package ui

import (
	"io/fs"
	"syscall"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/sendfile"
)

// At 44 columns the status bar shows each short form whole for the default
// state directory (docs/briefs/fix-upload-large-state-folder.md, F4).
func TestUploadWhyGolden(t *testing.T) {
	const folder = "~/.local/state/apron-tui"
	for name, err := range map[string]error{
		"too many":   &sendfile.OwnFolderError{Folder: folder},
		"unreadable": &sendfile.OwnFolderError{Folder: folder, Err: &fs.PathError{Op: "open", Err: syscall.EACCES}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := uploadShell(t, Options{}, 44, 20)
			m.opts.Files = &Files{Open: func(string) (*sendfile.File, error) { return nil, err }}
			uploadEnter(t, m, "/upload a.png")
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
}
