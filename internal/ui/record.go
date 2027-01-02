package ui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
)

// The record in the terminal (docs/DESIGN.md §8.11 "Output"; slice M2.2f4,
// the M2.2f4 mockup's agreed options): while something for you is unread,
// the shell keeps one Program Status Protocol (OSC 7501) record in the
// terminal saying how many, so a terminal such as Rex shows it on the tab
// and in its watch panel. Bubble Tea writes the record from the view
// (tea.View.ProgramStatus) and parses the terminal's reply to the query.
//
//   - Only with "status" in config.toml's notify (Options.Status), and only
//     when the terminal answers the query at start: the query, then a
//     primary device attributes query that every terminal answers; that
//     answer first, or none in statusWait, means no.
//   - What counts is what rings the bell under notify_about (in a muted
//     room only mentions), each message once: a mention, else a reply to
//     you, else a message of a private room, else one of a joined room.
//     Nothing counts from a server that silences you (dnd, or a mute of
//     everything).
//   - The message is counts in fixed words, never server text (decision
//     3A); state done (2A), its own id (4A), kept while you look at
//     apron-tui (5A).
//   - Written only when the message changes, at most once in statusEvery,
//     the last always; fewer (a read) at once. At start, once the terminal
//     answered, a clear for anything a killed run left; at exit RunShell
//     writes one (ClearStatus): a done record outlives the program.

// The window title (docs/DESIGN.md §8.1, slice M3.11a): with title_unread
// it says how many unread messages are for you, the sum of the record's
// counts, whether or not the terminal keeps records. It has the record's
// pace, on a time of its own: at most one rise a second, the last always,
// fewer at once.

// StatusID is the id of the shell's record (decision 4A): a clear of it
// leaves other programs' records alone.
const StatusID = "unread"

// statusApp is the record's app: fixed, never server data.
const statusApp = "apron-tui"

const (
	// statusWait is how long the terminal has to answer the query.
	statusWait = 2 * time.Second
	// statusEvery is the least time between two reports.
	statusEvery = time.Second
)

// ClearStatus is the sequence that removes the shell's record.
var ClearStatus = ansi.ClearProgramStatusID(StatusID)

// statusAnswer is what the terminal said to the query.
type statusAnswer uint8

const (
	statusNo     statusAnswer = iota // not asked, no answer, or another first
	statusAsking                     // waiting for the answer
	statusYes                        // it answered: records are written
)

// statusWaitMsg ends the wait for the answer to query n: a reload of
// config.toml can ask again before an earlier wait ends (slice M2.2h2;
// found by the code review).
type statusWaitMsg struct{ n int }

// statusTick wakes the shell when a report or a title held back is due, or a
// timed mute ends.
type statusTick struct{ at time.Time }

// statusState is the shell's record.
type statusState struct {
	answer statusAnswer
	// shown is the record the view holds; nil before the terminal
	// answered yes. Its State is clear while nothing counts.
	shown *tea.ProgramStatus
	// at is when shown last changed; tickAt when a statusTick is due.
	at, tickAt time.Time
	// shownCounts are the counts shown.
	shownCounts statusCounts
	// query counts the queries: a wait ends only the one it was for.
	query int
	// walks counts the walks statusCounts made over the rooms, for the
	// work bound (slice M3.11a).
	walks int
}

// titleState is the window title's count.
type titleState struct {
	// shown is the number in the title; 0: the plain title.
	shown int
	// at is when shown last changed; zero: nothing holds a change back.
	at time.Time
	// fresh: a reload turned the title on. The count that follows shows at
	// once, and starts no second (B8).
	fresh bool
}

// windowTitle is the fixed word and a number made here: never server data
// (§8.1).
func (m *Shell) windowTitle() string {
	if m.winTitle.shown == 0 {
		return "apron-tui"
	}
	return "apron-tui (" + strconv.Itoa(m.winTitle.shown) + ")"
}

// statusCounts are what the record says.
type statusCounts struct{ mentions, replies, private, other int }

func (c statusCounts) String() string { return c.words(" · ") }

// words are c's counts in fixed words with sep between, "" for none: the
// record's, and those of the banner of a recovery (slice M4.5c).
func (c statusCounts) words(sep string) string {
	var p []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			p = append(p, "1 "+one)
		case n > 1:
			p = append(p, strconv.Itoa(n)+" "+many)
		}
	}
	add(c.mentions, "mention", "mentions")
	add(c.replies, "reply", "replies")
	add(c.private, "private message", "private messages")
	add(c.other, "message", "messages")
	return strings.Join(p, sep)
}

// sum is every message c counts.
func (c statusCounts) sum() int { return c.mentions + c.replies + c.private + c.other }

// fewer reports whether c says no more of anything than d.
func (c statusCounts) fewer(d statusCounts) bool {
	return c.mentions <= d.mentions && c.replies <= d.replies && c.private <= d.private && c.other <= d.other
}

// statusQuery asks the terminal whether it keeps records; nil without
// "status" in notify.
func (m *Shell) statusQuery() tea.Cmd {
	if !m.opts.Status {
		return nil
	}
	m.record.answer = statusAsking
	m.record.query++
	n := m.record.query
	return tea.Batch(
		tea.Sequence(tea.RequestProgramStatusSupport, tea.Raw(ansi.RequestPrimaryDeviceAttributes)),
		tea.Tick(statusWait, func(time.Time) tea.Msg { return statusWaitMsg{n} }))
}

// statusAnswerMsg applies the terminal's answer to the query; it reports
// whether msg was one.
func (m *Shell) statusAnswerMsg(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.ProgramStatusSupportMsg:
		if m.record.answer == statusAsking {
			m.record.answer = statusYes
			// Anything a killed run left goes first.
			m.record.shown = &tea.ProgramStatus{State: tea.ProgramStateClear, ID: StatusID}
			m.record.at = time.Time{}
		}
	case uv.PrimaryDeviceAttributesEvent:
		// The reply carries no query number: one late from an earlier
		// query could end a later one, if status is taken out and put back
		// within the terminal's reply time (the spec review: theoretical).
		if m.record.answer == statusAsking {
			m.record.answer = statusNo
		}
	case statusWaitMsg:
		if m.record.answer == statusAsking && msg.n == m.record.query {
			m.record.answer = statusNo
		}
	default:
		return false
	}
	return true
}

// statusCounts counts what is for you and unread, as the bell would ring
// for it.
func (m *Shell) statusCounts() statusCounts {
	about := m.opts.NotifyAbout
	if about == 0 {
		about = DefaultNotifyAbout
	}
	m.record.walks++
	now := m.clock()
	var c statusCounts
	for i := range m.servers {
		s := &m.servers[i]
		if s.quiet.At(now) {
			continue
		}
		for id, r := range s.rooms {
			if !r.read.known {
				continue
			}
			sc := s.scopes[id]
			ab := about
			if sc.MutedAt(now) {
				ab &= client.WhyMention
			}
			men, rep := r.read.mentions, r.read.replies
			rest := max(r.read.unread-men-rep, 0)
			if ab&client.WhyMention == 0 {
				// An edited mention (N99) rings as a mention only: it
				// counts nowhere else (found by the spec review).
				rest, men = rest+max(men-r.read.editedMentions, 0), 0
			}
			if ab&client.WhyReply == 0 {
				rest, rep = rest+rep, 0
			}
			c.mentions += men
			c.replies += rep
			switch {
			case sc.Private && ab&client.WhyPrivate != 0:
				c.private += rest
			case sc.Joined && ab&client.WhyJoined != 0:
				c.other += rest
			}
		}
	}
	return c
}

// noteScope notes a room's scope, which the record depends on.
func (s *server) noteScope(ev client.RoomScope) {
	if s.scopes == nil {
		s.scopes = map[string]client.RoomScope{}
	}
	s.scopes[ev.RoomID] = ev
}

// syncStatus runs after each update: the record and the window title
// change when the counts do, at most once in statusEvery unless they fell,
// each on its own time. It returns the tick for a change held back, or for
// the next timed mute to end.
func (m *Shell) syncStatus() tea.Cmd {
	st := &m.record
	for i := range m.servers {
		// The scopes of rooms that went (left, evicted, another account):
		// a room that comes back gets its scope again (found by the code
		// review).
		s := &m.servers[i]
		for id := range s.scopes {
			if s.rooms[id] == nil {
				delete(s.scopes, id)
			}
		}
	}
	record := st.answer == statusYes
	if !record && !m.opts.TitleUnread {
		return nil
	}
	now := m.clock()
	// Once for both: it walks every room.
	c := m.statusCounts()
	var due time.Time
	if record && c != st.shownCounts {
		if c.fewer(st.shownCounts) || now.Sub(st.at) >= statusEvery {
			st.shownCounts, st.at = c, now
			if msg := c.String(); msg != "" {
				st.shown = &tea.ProgramStatus{State: tea.ProgramStateDone, ID: StatusID, App: statusApp, Message: msg}
			} else {
				st.shown = &tea.ProgramStatus{State: tea.ProgramStateClear, ID: StatusID}
			}
		} else {
			due = st.at.Add(statusEvery)
		}
	}
	if t := m.syncTitle(c.sum(), now); !t.IsZero() && (due.IsZero() || t.Before(due)) {
		due = t
	}
	if t := m.muteEnds(now); !t.IsZero() && (due.IsZero() || t.Before(due)) {
		due = t
	}
	if !m.ticking || due.IsZero() || st.tickAt.After(now) && !due.Before(st.tickAt) {
		return nil // none due, or a tick comes by then
	}
	st.tickAt = due
	return tea.Tick(due.Sub(now), func(time.Time) tea.Msg { return statusTick{at: due} })
}

// syncTitle brings the title's number to n, or says when it may: a higher
// one waits out the second since the last change.
func (m *Shell) syncTitle(n int, now time.Time) time.Time {
	t := &m.winTitle
	switch {
	case !m.opts.TitleUnread:
	case t.fresh:
		t.shown, t.fresh = n, false
	case n == t.shown:
	case n < t.shown || now.Sub(t.at) >= statusEvery:
		t.shown, t.at = n, now
	default:
		return t.at.Add(statusEvery)
	}
	return time.Time{}
}

// muteEnds is when the next timed mute or quiet that changes the counts
// ends; zero for none.
func (m *Shell) muteEnds(now time.Time) time.Time {
	var next time.Time
	soonest := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	for i := range m.servers {
		s := &m.servers[i]
		if s.quiet.At(now) {
			soonest(s.quiet.Until)
			continue
		}
		for id, sc := range s.scopes {
			if sc.MutedAt(now) && s.rooms[id] != nil {
				soonest(sc.MutedUntil)
			}
		}
	}
	return next
}

// statusTickMsg handles a statusTick; it reports whether msg was one.
func (m *Shell) statusTickMsg(msg tea.Msg) bool {
	t, ok := msg.(statusTick)
	if ok && t.at.Equal(m.record.tickAt) {
		m.record.tickAt = time.Time{}
	}
	return ok
}
