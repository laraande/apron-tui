package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Trying a failed upload again (docs/DESIGN.md §8.7, "Sending a file", step
// 8; slice M4.2a9, docs/briefs/M4.2a9.md): `Try again` in the red row's menu
// opens the file anew from the typed path, asks, and at the y posts it as a
// new message without the caption. The look and the question are /upload's
// (upload.go), with uploadLook.try the red row.

// tryWords are the words of the menu's row on red row f, and whether a try
// would send as another user than the file was sent as (B2).
func (m *Shell) tryWords(f *failedUpload) (string, bool) {
	you := m.servers[f.srv].youID
	if f.user == "" || you == "" || you == f.user {
		return "Try again", false
	}
	return "Try again as @" + sanitize.Ident(you).String(), true
}

// tryAgain is the menu's `Try again` on red row f. A refusal comes first and
// ends no look (B3); else the row's look is the one look (B9).
func (m *Shell) tryAgain(f *failedUpload) tea.Cmd {
	ref := roomRef{f.srv, f.roomID}
	if r := m.uploadConn(ref); r != nil {
		return m.sayRefused(r)
	}
	if f.roomID != "" && m.viewRoom(ref) == nil {
		// B3: never to the room the row is shown in.
		return m.sayFile(func(room, _ string) string { return room + " is no longer open: nothing sent" }, f.room, sanitize.Safe{})
	}
	if r := m.uploadRefusal(ref); r != nil {
		return m.sayRefused(r)
	}
	if m.opts.Files == nil || m.opts.Files.Open == nil {
		return m.say("can't send a file here", stWarn)
	}
	if l := m.look; l != nil && l.try == f && !m.lookMoved(l) && m.sameWriter(l.ref, l.writer) {
		if l.file != nil {
			return nil // held: settleUpload asks
		}
		return m.sayLooking(l)
	}
	// B4: the path as typed the first time.
	path, _, _, why := parseUpload([]rune(strings.TrimRight(f.line, pathBreaks)))
	if why != "" {
		return m.say(why, stWarn)
	}
	room := f.room
	if room.Width() == 0 {
		room = m.uploadRoom(ref)
	}
	return m.startLook(&uploadLook{ref: ref, room: room, saved: f.line, typed: path, writer: m.writerIn(ref), try: f, view: m.cur})
}

// dropTry ends try l, whose red row is gone (B10): an open question closes by
// itself, and what was meant for it does nothing for a while.
func (m *Shell) dropTry(l *uploadLook) {
	if !l.asking || m.confirm != l.ask {
		m.endLook()
		return
	}
	m.confirm = nil
	if m.top() == modeConfirm {
		m.pop()
	}
	// As after a menu that closed by itself (M4.1e2, B4).
	now := m.clock()
	m.closedAt, m.menuGone, m.askGone = now, now, now
	m.endLook()
	m.nextAsk()
}

// triedFile names the file of a red row that was tried again (M4.2b3, B7).
type triedFile struct {
	srv   int
	key   uint64
	place int
}

// triedAgain follows a post the outbox took for red row f: the row goes as
// at its `d` (B13), its name is kept for B12, and the bar says what is sent
// (B14). The draft, its reply and the history are not touched.
func (m *Shell) triedAgain(f *failedUpload) tea.Cmd {
	if m.tried == nil {
		m.tried = map[triedFile]sanitize.Safe{}
	}
	name := f.name
	if f.nameless {
		name = sanitize.Safe{}
	}
	m.tried[triedFile{f.srv, f.key, f.place}] = name
	if slices.Contains(m.failed, f) {
		m.dropRow(f)
	}
	cmd := m.sayFile(func(file, _ string) string { return "sending " + file + " again" }, f.name, sanitize.Safe{})
	m.notice.st = stPlain
	return cmd
}

// withoutCaption is the typed /upload line without its caption (B16).
func withoutCaption(line string) string {
	r := []rune(line)
	if at := captionAt(r); at <= len(r) {
		r = r[:at]
	}
	return savedLine(string(r))
}
