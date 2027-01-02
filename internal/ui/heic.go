package ui

import (
	"context"
	"path/filepath"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sendfile"
)

// A HEIC photo goes as a JPEG (docs/DESIGN.md §8.7, "Sending a file" and
// "Attaching a file"; slice M4.2b4, docs/briefs/M4.2b4.md): the conversion
// is a stage of the look at a file, /upload's, a try's or a paste's.

// fromHEIC stands before the size of a converted photo (B9).
const fromHEIC = "from HEIC, "

// converter is the conversion step of a new look, which the look's command
// runs after the open, and what stops it.
func (m *Shell) converter() (func(*sendfile.File) *sendfile.File, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	convert := m.opts.Files.Convert
	return func(f *sendfile.File) *sendfile.File {
		if convert == nil || f == nil || !f.HEIC {
			return f
		}
		return convert(ctx, f)
	}, cancel
}

// converts reports that a look at the file name is said as a conversion, by
// the name's ending (B10).
func (m *Shell) converts(name string) bool {
	return m.opts.Files != nil && m.opts.Files.Convert != nil && sendfile.HEICName(name)
}

// lookVerb starts the words of a look at name (B10).
func (m *Shell) lookVerb(name string) string {
	if m.converts(name) {
		return "converting "
	}
	return "looking at "
}

// lookLimits is uploadLimits at the end of a look: a HEIC that was not
// converted and that the server does not take as it is is not asked about
// (B15).
func (m *Shell) lookLimits(i int, f *sendfile.File) fileWords {
	why := m.uploadLimits(i, f)
	if why == nil || f.Why == "" {
		return why
	}
	reason := f.Why
	return func(file, _ string) string {
		return "can't convert " + file + ": " + reason + "; the server doesn't take it as it is"
	}
}

// keepConverting says again that a photo is converted, where no other notice
// stands and no question is open (B10): a key, or 10 s, would leave the bar
// silent. A server's own notice stands too, and so does an ask about a room,
// /notify test's countdown or result (M4.5b, B4, B6), and, while the server that the bar shows is not live, its state.
// The words go with the look: they have no timer, and each update says them
// anew or drops them. Update calls it last.
func (m *Shell) keepConverting() {
	if m.notice != nil {
		if !m.notice.kept {
			return
		}
		m.notice = nil // barNote gives none under a notice
	}
	if s := m.barServer(); s == nil || stateText(*s) != client.Live.String() {
		return // the connection's state shows
	}
	if m.confirm != nil || m.roomAsk != nil || m.test.state != testNone || m.barNote(m.top()) != nil {
		return
	}
	if l := m.look; l != nil && l.file == nil && m.converts(filepath.Base(l.typed)) {
		_ = m.sayLooking(l)
		m.notice.kept = true
		return
	}
	if l := m.attach; l != nil && !l.done && m.lookConverts(l) {
		_ = m.sayAttachLooking()
		m.notice.kept = true
	}
}
