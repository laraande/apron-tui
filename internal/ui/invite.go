package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /invite and /remove (slice M3.2a4, docs/briefs/M3.2a4.md,
// docs/DESIGN.md §8.15 and §8.7; spec 4.2.2): an add of someone to, or a
// remove from, the room or thread in view, by user_id, through the outbox
// (client.Session.AddMember, RemoveMember), with no row. Slice M3.2a5
// (docs/briefs/M3.2a5.md) finds the person by name too, through the
// client's people index (client.PeopleIndex).

// memberNote is what an add's or remove's note keeps for its end texts
// (a4 B3; a5 B3, B7): whether it adds, the person as the texts name them
// (the kept name, or the ID typed), cut, and the argument as typed, cut,
// for a failed entry's line.
type memberNote struct {
	add   bool
	user  string
	typed string
}

// verb and wording of the kinds of write.
func (n *memberNote) waiting() string {
	if n.add {
		return "adding " + n.user + " to "
	}
	return "removing " + n.user + " from "
}

func (n *memberNote) could() string {
	if n.add {
		return "could not add " + n.user + " to "
	}
	return "could not remove " + n.user + " from "
}

func (n *memberNote) done() string {
	if n.add {
		return "added " + n.user + " to "
	}
	return "removed " + n.user + " from "
}

// memberWords are the words of the verb in the gate texts: `add people to
// rooms`, `remove people from rooms`.
func memberWords(add bool) string {
	if add {
		return "add people to rooms"
	}
	return "remove people from rooms"
}

func (m *Shell) inviteLine(text string, f []string) tea.Cmd { return m.memberCmd(text, f, true) }

func (m *Shell) removeLine(text string, f []string) tea.Cmd { return m.memberCmd(text, f, false) }

// memberArg is the argument of /invite and /remove (B1): the rest of the
// line after word, spaces at either end dropped, then one leading @.
func memberArg(text, word string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), word))
	return strings.TrimPrefix(rest, "@")
}

// memberCmd is /invite or /remove, through the gates of B2 in order. The
// line's one-line check is Shell.command's, before any local run.
func (m *Shell) memberCmd(text string, f []string, add bool) tea.Cmd {
	word := f[0]
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	id := memberArg(text, word)
	if id == "" {
		return m.say(word+" @user", stWarn)
	}
	ref := m.cur
	if !ok || m.roomOf(ref) == nil {
		if add {
			return m.say("no room to add people to", stWarn)
		}
		return m.say("no room to remove people from", stWarn)
	}
	s := &m.servers[i]
	srv := s.name().String()
	if m.refused(s, gaInvite) {
		return m.sayErr(srv + " is not signed in: nothing sent")
	}
	if s.hasCommandKnown && s.apron < oldMemberWrite {
		// B6, N158: none counts as below.
		return m.say(srv+" is too old to "+memberWords(add)+": nothing sent", stWarn)
	}
	// a5 B1: the lookup before the ID's validity, on the last index built.
	idx := m.peopleOf(i)
	arg := id
	found := idx.Find(arg)
	switch {
	case found.N > 1:
		return m.say(m.matchesText(arg, found), stWarn) // a5 B4
	case found.N == 1:
		id = found.People[0].UserID // a5 B5: the exact user_id, as the index holds it
	case !proto.ValidOpaqueID(id):
		return m.say("no one here is called @"+m.cutWords(id).String(), stWarn)
	}
	if !add && id == s.youID {
		return m.say("/leave leaves the room", stWarn) // a4 B8, a5 B6
	}
	// a5 B10: a person a name took is named with the ID it took. The
	// person and the room are named as they are when the line runs.
	// An ID that differs from the argument only by case is another one.
	byName := found.N == 1 && id != arg
	name := m.roomName(i, ref.id)
	var shown foundID
	shownID := ""
	if byName {
		shown = m.foundIDOf(id, arg)
		shownID = shown.words(memberIDCut)
	}
	n := &memberNote{add: add, user: m.personWords(idx, id, shownID), typed: m.cutWords(arg).String()}
	if byName {
		m.askMember(ref, id, shown, name, n, text)
		return nil
	}
	return m.queueMember(ref, id, name, n, text)
}

// askMember asks before an add or remove of a person a name found (fix
// typed-id-name-question, F1): a valid ID can't be told from a name, so
// the typed one may have found someone else named like it. y queues the
// write to the user_id asked about, in the room asked about (F2); any
// other key sends nothing and keeps the draft, once the question has
// settled, so that a key typed before it showed answers nothing (F3).
// shown is id as the texts show it; on a bar too narrow for the short form
// it is cut to the room left, so that its mark and y/N show (fix
// invite-look-alike-id, F8).
func (m *Shell) askMember(ref roomRef, id string, shown foundID, name sanitize.Safe, n *memberNote, text string) {
	verb, prep := "add ", " to "
	if !n.add {
		verb, prep = "remove ", " from "
	}
	you := m.servers[ref.srv].youID
	short := func(room int) string { return verb + "@" + shown.words(room) + "? y/N" }
	m.ask(&confirmState{
		question: verb + n.user + prep + name.String() + "? y/N",
		short:    short(memberIDCut),
		narrow: func(w int) string {
			return short(w - sanitize.StringWidth(verb+"@"+shown.mark+"? y/N"))
		},
		anyNo:  true,
		settle: true,
		// F5: what changed while it asked, the first two as /leave
		// orders them.
		yes: func() tea.Cmd {
			s := &m.servers[ref.srv]
			switch {
			case you != "" && s.youID != you:
				return m.say("nothing sent: you are signed in as another account now", stPlain)
			case m.refused(s, gaInvite):
				return m.sayErr(s.name().String() + " is not signed in: nothing sent")
			case !n.add && id == s.youID:
				return m.say("/leave leaves the room", stWarn)
			}
			return m.queueMember(ref, id, name, n, text)
		},
		no: func() tea.Cmd { return m.say("nothing sent", stPlain) },
	})
}

// queueMember puts the add or remove of user id in room ref into the
// outbox: the line is saved, the draft clears, and the bar says it waits.
func (m *Shell) queueMember(ref roomRef, id string, name sanitize.Safe, n *memberNote, text string) tea.Cmd {
	s := &m.servers[ref.srv]
	var key uint64
	var err error
	if m.writeMember != nil {
		key, err = m.writeMember(ref.srv, ref.id, id, n.add)
	} else if n.add {
		key, err = s.session.AddMember(ref.id, id)
	} else {
		key, err = s.session.RemoveMember(ref.id, id)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	saved := m.leaveAccepted(ref, text)
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	cmd := m.say(n.waiting()+name.String()+m.glyphs().ell, stPlain)
	s.cmds[key] = cmdNote{unsaved: !saved, room: name, member: n, bar: m.notice}
	return cmd
}

// memberDone applies the end of the add or remove d of server i in the
// status bar (B3, B5 to B7, B13: nothing in the pane), but the server's
// error, a refusal's box (refusal.go).
func (m *Shell) memberDone(i int, d client.MemberDone) tea.Cmd {
	s := &m.servers[i]
	note := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	n := note.member
	if n == nil {
		return nil
	}
	srv := s.name().String()
	name := note.room.String()
	if name == "" {
		name = m.roomName(i, d.Room).String()
	}
	if d.Err != nil && d.Err.Code != 0 {
		m.endWaiting(note)
		reason := m.serverSaid(i, d.Err)
		if d.Err.Code == proto.CodeUnsupported {
			reason = srv + " cannot " + memberWords(n.add)
		}
		m.refuseMember(n, name, reason)
		return nil
	}
	if d.Err != nil {
		var words string
		switch {
		case d.Err.Code == 0 && d.Err.Message == client.ErrNoRooms:
			words = srv + " has no rooms" // B5
		case d.Err.Code == 0 && d.Err.Message == client.ErrOldServer:
			words = srv + " is too old to " + memberWords(n.add) // B6
		default:
			words = m.errWords(d.Err) // B5
		}
		return m.say(n.could()+name+": "+words, stWarn)
	}
	return m.say(n.done()+name, stFaint)
}

// refuseMember is the refusal of the add or remove n of room.
func (m *Shell) refuseMember(n *memberNote, room, reason string) {
	if n.add {
		m.refuse("not added: @"+n.user, "to "+room, reason)
		return
	}
	m.refuse("not removed: @"+n.user, "from "+room, reason)
}

// memberLine is the line of a failed member entry e (a4 B10, a5 B7): as
// typed, the argument cut as a4's B4 says, from the command's note; the
// user_id of the entry when no note is held.
func (m *Shell) memberLine(e client.OutboxEntry, note *memberNote) string {
	word := "/remove @"
	if e.Method == proto.MethodRoomJoin {
		word = "/invite @"
	}
	if note != nil && note.typed != "" {
		return word + note.typed
	}
	return word + m.cutWords(e.User).String()
}

// peopleOf is server i's people index as last built (a5 B8); empty for a
// server with no session.
func (m *Shell) peopleOf(i int) *client.PeopleIndex {
	if m.people != nil {
		return m.people(i)
	}
	if s := m.servers[i].session; s != nil {
		return s.People()
	}
	return nil
}

// memberIDCut is how many cells of a user_id the matches text shows (a5
// B4).
const memberIDCut = 20

// matchesText is the warning of an argument that names two or more people
// (a5 B4): the count and the first user_ids, each as sanitize.Ident shows
// it, cut, with [≈] after one that Ident would change.
func (m *Shell) matchesText(arg string, f client.Found) string {
	ell := m.glyphs().ell
	ids := make([]string, 0, len(f.People)+1)
	for _, p := range f.People {
		ids = append(ids, m.idWords(p.UserID))
	}
	if f.N > len(f.People) {
		ids = append(ids, ell)
	}
	return "@" + m.cutWords(arg).String() + " matches " + strconv.Itoa(f.N) + " people: use the user_id (" + strings.Join(ids, ", ") + ")"
}

// idWords is a user_id as the matches text shows it (a5 B4): through
// sanitize.Ident, cut to memberIDCut cells, with [≈] after one that Ident
// would change.
func (m *Shell) idWords(id string) string {
	t := cutCells(sanitize.Ident(id), memberIDCut, m.glyphs().ell).String()
	if !sanitize.IdentUnchanged(id) {
		t += m.idMark()
	}
	return t
}

// foundID is the user_id of a person found by name, compared with the typed
// argument (fix invite-look-alike-id; design §8.15, Arguments), so that it
// can be cut to any room.
type foundID struct {
	t    sanitize.Safe // the ID through sanitize.Ident
	cs   []string      // t's clusters, the … of Ident's own cut drawn as ell
	ws   []int         // their widths
	diff int           // the cluster a cut must show; len(cs): t's end; -1: none
	mark string        // idMark, or ""
	ell  string
}

// foundIDOf compares the user_id of a person found by name with typed. Where
// the two look alike as a whole (one sanitize.Key), the difference to show
// is the first, and the ID is marked when they are more apart than the case
// of ASCII letters. Else it is the first plain one (walkIDs), and the ID is
// marked when a look-alike and at least alikeCells cells come before it; or,
// with no plain one, the first of any kind, and a look-alike marks the ID at
// any length. It is also marked when sanitize.Ident would change or cut it,
// and when it holds an ellipsis of its own, which reads as a cut.
func (m *Shell) foundIDOf(id, typed string) foundID {
	f := foundID{t: sanitize.Ident(id), ell: m.glyphs().ell}
	f.cs, f.ws = idClusters(f.t)
	other, _ := idClusters(sanitize.Ident(typed))
	w := walkIDs(f.cs, other)
	var alike bool
	if sanitize.Key(id) == sanitize.Key(typed) {
		f.diff, alike = w.first, !equalASCIIFold(id, typed)
	} else if w.plain < 0 {
		f.diff, alike = w.first, w.alike
	} else {
		cells := 0
		for _, cw := range f.ws[:w.plain] {
			cells += cw
		}
		f.diff, alike = w.plain, w.alike && cells >= alikeCells
	}
	identCut := sanitize.IdentCut(id)
	if identCut && len(f.cs) > 0 {
		f.cs[len(f.cs)-1], f.ws[len(f.ws)-1] = f.ell, sanitize.StringWidth(f.ell)
	}
	ownEll := strings.Contains(id, "…") || m.opts.ASCII && strings.Contains(id, f.ell)
	if alike || identCut || ownEll || !sanitize.IdentUnchanged(id) {
		f.mark = m.idMark()
	}
	return f
}

// alikeCells is how many cells of an ID come before its plain difference
// from the typed one, at the least, for a look-alike among them to mark it:
// an unrelated ID that only begins with one (0193af… of someone named
// Olivia) has no mark (the user, 2026-12-21).
const alikeCells = 5

// words is the ID as the texts show it, cut to at most room cells and never
// more than memberIDCut, with its mark after them.
func (f foundID) words(room int) string {
	return f.cut(min(room, memberIDCut)).String() + f.mark
}

// idClusters is t's grapheme clusters and their widths.
func idClusters(t sanitize.Safe) (cs []string, ws []int) {
	sanitize.Clusters(t.String(), func(c string, w int) bool {
		cs, ws = append(cs, c), append(ws, w)
		return true
	})
	return cs, ws
}

// idWalk is where two IDs differ, as clusters of the first (walkIDs).
type idWalk struct {
	first int  // the first difference of any kind; -1: none
	plain int  // the first plain one; -1: none
	other int  // plain's cluster in the second ID
	alike bool // a look-alike came before plain
}

// walkIDs walks the clusters of two IDs together up to their first plain
// difference: one that is neither of the case of ASCII letters alone nor a
// look-alike (alikeStep). One ID ending before the other is a plain
// difference there, unless only blanks are left. Each cluster is looked at a
// bounded number of times, and sanitize.Ident bounds how many there are.
func walkIDs(a, b []string) idWalk {
	w := idWalk{first: -1, plain: -1}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		same := i < len(a) && j < len(b) && a[i] == b[j]
		if !same && w.first < 0 {
			w.first = i
		}
		if same || i < len(a) && j < len(b) && equalASCIIFold(a[i], b[j]) {
			i, j = i+1, j+1
			continue
		}
		n, k := alikeStep(a[i:], b[j:])
		if n+k == 0 {
			w.plain, w.other = i, j
			return w
		}
		w.alike = true
		i, j = i+n, j+k
	}
	return w
}

// alikeStep is how many clusters at the start of a look like how many at
// the start of b, the fewest: rn looks like m, and the one character ﬃ like
// ffi. A blank that only one of them starts with is a step of its own (1, 0
// or 0, 1). 0, 0 when neither.
//
// The side whose key is the shorter takes one cluster more, as long as it is
// the start of the other's, so a step takes as many clusters as the key of
// the longest look-alike asks for, with no limit to keep in step with
// sanitize.Key. A key is that of its clusters one after the other.
func alikeStep(a, b []string) (n, k int) {
	if len(a) > 0 && clusterKey(a[0]) == "" {
		n = 1
	}
	if len(b) > 0 && clusterKey(b[0]) == "" {
		k = 1
	}
	if n+k > 0 {
		return n, k
	}
	x, y := "", "" // the keys of a[:n] and b[:k]
	for n == 0 || k == 0 || x != y {
		switch {
		case n < len(a) && len(x) <= len(y) && strings.HasPrefix(y, x):
			x += clusterKey(a[n])
			n++
		case k < len(b) && strings.HasPrefix(x, y):
			y += clusterKey(b[k])
			k++
		default:
			return 0, 0
		}
	}
	return n, k
}

// clusterKey is the sanitize.Key of cluster c without the spaces a few
// characters have inside theirs; empty for a blank (a space, U+2800).
func clusterKey(c string) string { return strings.ReplaceAll(sanitize.Key(c), " ", "") }

// idMark is the look-alike mark after a user_id: compMark's, with the
// space before it.
func (m *Shell) idMark() string { return " " + strings.TrimSuffix(m.compMark(), " ") }

// equalASCIIFold reports whether a and b differ at most by the case of
// ASCII letters. strings.EqualFold also folds pairs that can draw
// differently or alike by accident (K and the Kelvin sign).
func equalASCIIFold(a, b string) bool {
	lower := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			return c + 'a' - 'A'
		}
		return c
	}
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

// diffHead and diffLead are the cells foundID.cut shows of an ID's start,
// and before the difference, where there is room.
const (
	diffHead = 5
	diffLead = 4
)

// cut cuts the ID to room cells as cutCells does, unless that would hide its
// difference from the typed one. Then it is the first diffHead cells, ell,
// and in the cells left the part that starts diffLead cells before the
// difference, with ell at its end when more follows; when all from there to
// the end fits, as much of the ID's end as fits. In a room too small for
// that, the cells before the difference go first and then those of the
// start, as many as it takes for the difference's first cluster to show.
func (f foundID) cut(room int) sanitize.Safe {
	usual := cutCells(f.t, room, f.ell)
	ellWidth := sanitize.StringWidth(f.ell)
	if f.t.Width() <= room || f.diff < 0 || f.diff < f.fit(0, room-ellWidth) {
		return usual
	}
	cs, ws, d := f.cs, f.ws, f.diff
	lead := 0
	for w := 0; lead < d && w+ws[d-lead-1] <= diffLead; lead++ {
		w += ws[d-lead-1]
	}
	for head := f.fit(0, diffHead); head >= 0; {
		left := room - ellWidth
		for _, w := range ws[:head] {
			left -= w
		}
		start := strings.Join(cs[:head], "") + f.ell
		from := d - lead
		if from+f.fit(from, left) == len(cs) {
			i := len(cs)
			for w := 0; i > 0 && w+ws[i-1] <= left; i-- {
				w += ws[i-1]
			}
			return sanitize.Line(start + strings.Join(cs[i:], ""))
		}
		if to := from + f.fit(from, left-ellWidth); to > d {
			return sanitize.Line(start + strings.Join(cs[from:to], "") + f.ell)
		}
		if lead > 0 {
			lead--
		} else {
			head--
		}
	}
	return usual // no room for the difference: never in a bar the app draws
}

// fit is how many clusters from i on fit in room cells.
func (f foundID) fit(i, room int) int {
	k := 0
	for w := 0; i+k < len(f.cs) && w+f.ws[i+k] <= room; k++ {
		w += f.ws[i+k]
	}
	return k
}

// personWords is how the texts name the person with user_id id (a5 B3):
// as the pane names an author (N86, authorName): the kept name, with the
// user_id when another user of the index has its collision key, as their
// name or their user_id, or it starts with ~, @ or #, or as a quote does
// (startsLikeQuote); the ID itself when the index holds no name for it. The name is cut to changeCut cells, and an
// ID after it to memberIDCut, with its mark. With shownID, the ID as the
// texts show a person found by a name that is not exactly the user_id (a5
// B10), the name is followed by (@shownID) whatever the rest says.
func (m *Shell) personWords(idx *client.PeopleIndex, id, shownID string) string {
	if p, ok := idx.ByID(id); ok && p.Name != "" {
		name := sanitize.Name(p.Name, p.UserID)
		if shownID == "" {
			n, _, add := shownAuthor(&proto.User{UserID: p.UserID, Name: proto.Some(p.Name)}, idx.Twin(p))
			if name = n; add {
				shownID = m.foundIDOf(id, id).words(memberIDCut)
			}
		}
		name = cutCells(name, changeCut, m.glyphs().ell)
		if shownID == "" {
			return name.String()
		}
		return withID(name, shownID).String()
	}
	return m.cutWords(id).String()
}

// memberFailedWords are the words of failed member entry e of server s
// (B10): the usual ones, but a write that lacked rooms on a frame that has
// them was refused for the server's version (N158), and one with a lost
// reply says first that it may have been done already (lostReplyWords).
// failWords says so itself for NoCommands and NoRoomsCapability.
func (m *Shell) memberFailedWords(s *server, e client.OutboxEntry, failed string) string {
	if f := e.Failure; f != nil && f.Cause == client.NoRoomsCapability && s.hasRooms {
		return s.name().String() + " is too old for that now; it may have " + m.did(e) + " already"
	}
	return m.lostReplyWords(e, failed)
}
