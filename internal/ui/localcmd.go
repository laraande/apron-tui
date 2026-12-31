package ui

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The local commands that need no rooms capability (docs/DESIGN.md §8.7;
// slice M3.1b3): /nick <name> through the outbox (B1-B5), and /status,
// /mute and /unmute on the paths of the s and m menus (B6-B11). A refused
// line keeps the draft and is not saved to the input history; a line that
// runs, or is queued, or finds nothing to do, is saved and clears it
// (B11).

// statusWords are the words /status takes, one for each of statusOrder.
var statusWords = [...]string{"online", "dnd", "invisible", "none"}

// serverAt is the current server's index; false when there is none (the
// caller says so).
func (m *Shell) serverAt() (int, bool) {
	i := m.cur.srv
	return i, i >= 0 && i < len(m.servers)
}

// lacksStatus reports server i's frame known to lack status (B10).
func (m *Shell) lacksStatus(i int) bool {
	s := &m.servers[i]
	return s.hasStatusKnown && !s.mutes()
}

// statusToServer reports a /status, /mute or /unmute line that goes to
// the server as a command (B10): the current server's frame is known to
// lack status, and it has commands, or may.
func (m *Shell) statusToServer() bool {
	i, ok := m.serverAt()
	return ok && m.lacksStatus(i) && !m.noCommands()
}

// statusGate is the refusals of a status or mute request of server i, the
// s and m menus' and B10's for a line that runs here: the server lacks
// status (for a line, and commands, or it would have gone as one), or is
// not live (the table's Requests, gate.go). noun is the menus' word:
// "status" or "mutes"; a is gaStatus or gaMute.
func (m *Shell) statusGate(i int, noun string, a gateAct) (tea.Cmd, bool) {
	s := &m.servers[i]
	name := s.name().String()
	switch {
	case m.lacksStatus(i):
		return m.sayErr(name + " has no " + noun + "."), true
	case m.refused(s, a):
		// These requests are never queued (docs/DESIGN.md §5.4).
		return m.sayErr(name + " is not connected: nothing sent."), true
	case !s.mutes():
		return m.sayErr(name + " has no " + noun + "."), true
	}
	return nil, false
}

// statusUsage is /status's warning: the values this server takes (B6).
func (m *Shell) statusUsage(s *server) tea.Cmd {
	var w []string
	for k, v := range statusOrder {
		if s.takes(v) {
			w = append(w, statusWords[k])
		}
	}
	list := strings.Join(w, ", ")
	if n := len(w); n > 1 {
		list = strings.Join(w[:n-1], ", ") + " or " + w[n-1]
	}
	return m.say("/status "+list, stWarn)
}

// statusLine is /status <value> (B6, B10, B11): the s menu's request.
func (m *Shell) statusLine(text string, f []string) tea.Cmd {
	i, ok := m.serverAt()
	if !ok {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if cmd, no := m.statusGate(i, "status", gaStatus); no {
		return cmd
	}
	v, known := "", false
	if len(f) == 2 {
		for k, w := range statusWords {
			if strings.EqualFold(f[1], w) {
				v, known = statusOrder[k], true
			}
		}
	}
	name := s.name().String()
	switch {
	case !known:
		return m.statusUsage(s)
	case !s.takes(v):
		return m.sayErr(name + " does not take " + statusName(v) + ": nothing sent.")
	case s.statusKnown && s.status == v:
		// chooseStatus says so: nothing to do, and the line is saved.
		m.accepted(text)
		return m.chooseStatus(i, v)
	case s.askingStatus:
		return m.say(name+": asking"+m.glyphs().ell, stFaint)
	}
	cmd := m.chooseStatus(i, v)
	if s.askingStatus {
		m.accepted(text)
	}
	return cmd
}

// muteTime matches the time of /mute: hours, minutes, or both.
var muteTime = regexp.MustCompile(`^(?:([0-9]+)h)?(?:([0-9]+)m)?$`)

// parseMuteTime is /mute's time (B7): a positive whole number of seconds
// (90), or of hours and minutes (2h, 30m, 1h30m). false for anything
// else, zero, or more than a duration holds.
func parseMuteTime(w string) (time.Duration, bool) {
	const most = math.MaxInt64 / int64(time.Second)
	w = strings.ToLower(w)
	var secs int64
	if n, err := strconv.ParseInt(w, 10, 64); err == nil {
		if n < 1 || strings.HasPrefix(w, "+") {
			return 0, false
		}
		secs = n
	} else {
		g := muteTime.FindStringSubmatch(w)
		if g == nil || w == "" {
			return 0, false
		}
		for k, unit := range []int64{3600, 60} {
			if g[k+1] == "" {
				continue
			}
			n, err := strconv.ParseInt(g[k+1], 10, 64)
			if err != nil || n > most/unit || secs > most-n*unit {
				return 0, false
			}
			secs += n * unit
		}
		if secs < 1 {
			return 0, false
		}
	}
	if secs > most {
		return 0, false
	}
	return time.Duration(secs) * time.Second, true
}

// muteLine is /mute [time] and /unmute (B7-B11): the m menu's request for
// the current room or thread.
func (m *Shell) muteLine(text string, f []string) tea.Cmd {
	i, ok := m.serverAt()
	if !ok {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if cmd, no := m.statusGate(i, "mutes", gaMute); no {
		return cmd
	}
	ref := m.cur
	r := m.roomOf(ref)
	if r == nil {
		// B9.
		return m.say("no room here: p in Preferences pauses every server", stWarn)
	}
	unmute := f[0] == "/unmute"
	var d time.Duration
	switch {
	case unmute && len(f) > 1:
		return m.say("/unmute takes nothing after it", stWarn)
	case !unmute && len(f) > 2:
		return m.say("/mute [30m, 2h or seconds]", stWarn)
	case !unmute && len(f) == 2:
		var good bool
		if d, good = parseMuteTime(f[1]); !good {
			return m.say("/mute [30m, 2h or seconds]", stWarn)
		}
	}
	now := m.clock()
	own := ownMute(r, s.scopes[ref.id], now)
	// N104: a thread muted with its room has no mute of its own.
	byRoom := false
	if r.parent != "" && !own {
		if p, ok := s.scopes[r.parent]; ok && p.OwnAt(now) {
			byRoom = true
		}
	}
	target := ref.id
	switch {
	case unmute && byRoom:
		target = r.parent
	case unmute && !own:
		m.accepted(text)
		return m.say(m.roomName(i, ref.id).String()+" is not muted; nothing sent", stFaint)
	case byRoom:
		return m.say(m.roomName(i, ref.id).String()+" is muted with "+m.roomName(i, r.parent).String()+": /unmute unmutes the room", stWarn)
	}
	if s.asking(target) {
		return m.say(s.name().String()+": asking"+m.glyphs().ell, stFaint)
	}
	mu := client.Mute{}
	if !unmute {
		mu = client.Mute{On: true, For: d}
	}
	cmd, sent := m.requestMute(i, target, mu)
	if sent {
		m.accepted(text)
	}
	return cmd
}

// nickName is the name /nick sets: the rest of the line, trimmed, with
// the bidirectional controls removed (B1); "" for none (B2).
func nickName(text string) string {
	return strings.TrimSpace(sanitize.Outgoing(strings.TrimPrefix(text, "/nick")))
}

// nickLine is /nick <name> (B1-B5): a name write in the outbox, with no
// row and no echo.
func (m *Shell) nickLine(text string, _ []string) tea.Cmd {
	name := nickName(text)
	if name == "" {
		return m.say("/nick <name>", stWarn)
	}
	i, ok := m.serverAt()
	if !ok {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.refused(s, gaNick) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	if s.youID != "" && client.NameHeld(s.youName, name) && !nameWaits(s) {
		// B4, N142: an exact comparison, never for a very long name. While an earlier name write
		// waits, the newest /nick is queued behind it: the client's
		// check decides when its turn comes.
		m.accepted(text)
		return m.say("your name on "+s.name().String()+" is already "+name+"; nothing sent", stFaint)
	}
	var key uint64
	var err error
	if m.sendName != nil {
		key, err = m.sendName(i, name)
	} else {
		key, err = s.session.SetName(name)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	saved := m.accepted(text)
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	cmd := m.say(m.nickText(name), stPlain)
	s.cmds[key] = cmdNote{unsaved: !saved, name: true, bar: m.notice}
	return cmd
}

// nameWaits reports a name write of server s still waiting: in its
// outbox, or written by nickLine before the outbox's event shows it.
func nameWaits(s *server) bool {
	if slices.ContainsFunc(s.outbox, isNickEntry) {
		return true
	}
	for _, n := range s.cmds {
		if n.name {
			return true
		}
	}
	return false
}

// nickText is a name write's line for the status bar: `› /nick Ada`.
func (m *Shell) nickText(name string) string { return m.glyphs().prompt + "/nick " + name }

// isNickEntry reports an entry that is a name write (slice M3.1b3).
func isNickEntry(e client.OutboxEntry) bool { return e.Method == proto.MethodMe }

// nameDone applies the end of name write d of server i: the name that came
// back, or the client's own error, in the status bar (B3); the server's
// error is a refusal's box (refusal.go). The you it carried was applied as
// YouUpdated.
func (m *Shell) nameDone(i int, d client.NameDone) tea.Cmd {
	s := &m.servers[i]
	note := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	if d.Err != nil && d.Err.Code != 0 {
		m.endWaiting(note)
		m.refuse("name not changed", "/nick "+d.Name, m.serverSaid(i, d.Err))
		return nil
	}
	if d.Err != nil {
		return m.say(m.nickText(d.Name)+m.glyphs().dash+m.errWords(d.Err), stWarn)
	}
	if !d.Named {
		return nil // nothing more to say
	}
	got := authorName(&proto.User{UserID: s.youID, Name: proto.Some(d.Got)}, false)
	return m.say(s.name().String()+": your name is "+got.String()+".", stPlain)
}

// /leave (slice M3.1d2, docs/DESIGN.md §8.7; spec 4.2.2): a leave of the
// room or thread in view, a write in the room's queue behind its unsent
// posts (client.Session.LeaveRoom). The row goes from the sidebar only
// with the server's room_update left (spec 4.2.3).

// lacksRooms reports server i's frame known to lack rooms (B2 step 1).
func (m *Shell) lacksRooms(i int) bool {
	s := &m.servers[i]
	return s.hasCommandKnown && !s.hasRooms
}

// leaveToServer reports a /leave line that goes to the server as a
// command (B2 step 1): the current server's frame is known to lack
// rooms, and it has commands, or may.
func (m *Shell) leaveToServer() bool {
	i, ok := m.serverAt()
	return ok && m.lacksRooms(i) && !m.noCommands()
}

// isLeaveEntry reports an entry that is a leave (slice M3.1d2): it has no
// row, as a name write has none.
func isLeaveEntry(e client.OutboxEntry) bool {
	return e.Method == proto.MethodRoomLeave && e.User == "" // a remove is no leave (M3.2a2, B10)
}

// leaveLine is /leave (B1-B5), through the gates of B2 in order.
func (m *Shell) leaveLine(text string, f []string) tea.Cmd {
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	if len(f) > 1 {
		return m.say("/leave takes nothing after it", stWarn)
	}
	ref := m.cur
	r := m.roomOf(ref)
	if !ok || r == nil {
		return m.say("no room to leave", stWarn)
	}
	s := &m.servers[i]
	if m.refused(s, gaLeave) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	name := m.roomName(i, ref.id)
	private := r.private
	if p := m.roomOf(roomRef{i, r.parent}); r.parent != "" && p != nil && p.private {
		private = true // decision H: a thread of a private room counts
	}
	if !private {
		return m.queueLeave(i, ref.id, name, text)
	}
	no := func() tea.Cmd { return m.say("nothing sent", stPlain) }
	you := s.youID
	m.ask(&confirmState{
		question: "leave " + name.String() + "? you can only come back if a member adds you y/N",
		short:    "leave " + name.String() + "? y/N",
		anyNo:    true,
		// B5: the room asked about, wherever the view is by then; and
		// the account asked for: a user_id that changed meanwhile (a
		// guest's new one, another account) sends nothing and says why,
		// as a leave of a private room cannot be undone (spec 4.2.4;
		// found by the spec review).
		yes: func() tea.Cmd {
			if i < len(m.servers) && you != "" && m.servers[i].youID != you {
				return m.say("nothing sent: you are signed in as another account now", stPlain)
			}
			return m.queueLeave(i, ref.id, name, text)
		},
		no: no,
	})
	return nil
}

// queueLeave puts the leave of room of server i into the outbox (B3):
// the line is saved, the draft clears, and the bar says it waits.
func (m *Shell) queueLeave(i int, room string, name sanitize.Safe, text string) tea.Cmd {
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.refused(s, gaLeave) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	var key uint64
	var err error
	if m.leaveRoom != nil {
		key, err = m.leaveRoom(i, room)
	} else {
		key, err = s.session.LeaveRoom(room)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	ref := roomRef{i, room}
	saved := m.leaveAccepted(ref, text)
	// M3.7a4, B4: the room goes, and a thread's link with it.
	m.dropLink(ref)
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	cmd := m.say("leaving "+name.String()+m.glyphs().ell, stPlain)
	s.cmds[key] = cmdNote{unsaved: !saved, room: name, bar: m.notice}
	return cmd
}

// leaveAccepted ends a leave's line typed in ref (B3, B5), and an add's
// or remove's (queueMember; fix typed-id-name-question, F2), as
// joinAccepted ends a /join's: it takes away only a text equal to the line,
// never another draft (M4.1a2, B13).
func (m *Shell) leaveAccepted(ref roomRef, text string) bool {
	return m.joinAccepted(joinWait{ref: ref, text: text})
}

// leaveName is the room's name for a leave's or join's texts: as the line ran
// (B6), or as it is now when the note is gone.
func (m *Shell) leaveName(i int, room string, n cmdNote) string {
	if n.room.Width() > 0 {
		return n.room.String()
	}
	return m.roomName(i, room).String()
}

// membershipDone applies the end of join or leave d of server i: `left #ops`
// or `joined #ops`, dim, or the client's own error as a warning, in the
// status bar (B6; M3.1d3, B8); the server's error is a refusal's box
// (refusal.go). The room goes from the sidebar, and joins
// it, only with its room_update (spec 4.2.3). A join whose follow lasts
// (joinfollow.go, slice M3.1d4) says no `joined`: its room opens, or the
// follow ends with the row there.
func (m *Shell) membershipDone(i int, d client.MembershipDone) tea.Cmd {
	s := &m.servers[i]
	note := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	name := m.leaveName(i, d.Room, note)
	if d.Join && d.Key == 0 {
		name = m.joinedName(i, d.Room).String() // a write's join (M3.10k1, B8)
	}
	verb := "leave"
	if d.Join {
		verb = "join"
	}
	mine := d.Join && m.joinAnswered(i, d, d.Err != nil)
	if d.Err != nil && d.Err.Code != 0 {
		m.endWaiting(note)
		title := "not left: "
		if d.Join {
			title = "not joined: "
		}
		m.refuse(title+name, "", m.serverSaid(i, d.Err))
		return nil
	}
	if d.Err != nil {
		return m.say("could not "+verb+" "+name+": "+m.errWords(d.Err), stWarn)
	}
	if !d.Join {
		delete(s.unlisted, d.Room)
	}
	if d.Join {
		if s.rooms[d.Room] == nil {
			// M3.10i, B20: confirmed, with no row yet.
			if s.unlisted == nil {
				s.unlisted = map[string]bool{}
			}
			s.unlisted[d.Room] = true
		}
		if p := m.peek; p != nil && p.ref == (roomRef{i, d.Room}) {
			m.dropJoining(p)
		}
		// M3.10i, B19: nothing is said of the room in view.
		if mine || note.quiet || m.cur == (roomRef{i, d.Room}) || d.Key == 0 && m.joinFollows(i, d.Room) {
			return nil // B10: its room opens, or is a row already
		}
		return m.say("joined "+name, stFaint)
	}
	return m.say("left "+name, stFaint)
}

// isJoinEntry reports an entry that is a join (slice M3.1d3): it has no
// row, as a leave has none.
func isJoinEntry(e client.OutboxEntry) bool {
	return e.Method == proto.MethodRoomJoin && e.User == "" // an add is no join (M3.2a2, B10)
}
