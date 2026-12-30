package ui

import (
	"strings"
	"unicode"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The `@` people of the completion popup (slice M3.3a2,
// docs/briefs/M3.3a2.md, the m3.3-mentions mockup): `@` at the start of a
// word lists the room's members, each `@user_id` and, dim, the name. It
// mirrors the `#` rooms of c2; a choice puts `@<user_id> ` in the draft,
// which a1's scan sends in body.mentions and draws as a mention. The rows
// are server bytes (user_ids and names), drawn only through sanitize.

const compPeople = 200 // the most `@` rows kept (B6)

// lookLike starts the dim column of a look-alike row (B8).
const lookLike = "looks like @"

// atWord is where the `@` word at the cursor starts (B1): an `@` where a1's
// scan (scanTokens) would start a token, with no white space between it
// and the cursor: at the draft's start or after a character that is no
// ASCII letter or digit (N147: read as ASCII, as A.3's ID characters are),
// not followed by `&` (N21: a role, no mention, wherever the cursor is),
// not inside a URL (a1's B5), and not inside the ID run of an earlier `@`
// that starts a token (N148: `@alice+@bo` is one run, and `@bob@ho` the
// start of the ID `bob@host`). The cursor is after the `@`.
func (m *Shell) atWord() (int, bool) {
	d := m.draft
	p := m.pos()
	ws := p
	for ws > 0 && !unicode.IsSpace(d[ws-1]) {
		ws--
	}
	urls := urlRanges(d[ws:p])
	at, runEnd, k := -1, ws, 0
	for i := ws; i < p; i++ {
		for k < len(urls) && ws+urls[k][1] <= i {
			k++
		}
		limit := p
		if k < len(urls) {
			if ws+urls[k][0] <= i {
				continue // inside a URL
			}
			limit = ws + urls[k][0]
		}
		if d[i] != '@' || i > 0 && asciiAlnum(d[i-1]) || i+1 < len(d) && d[i+1] == '&' || i < runEnd {
			continue
		}
		at = i
		if i+1 < p && isIDEdge(d[i+1]) {
			// It starts a token: an `@` inside its run starts none.
			j := i + 1
			for j < limit && isIDRune(d[j]) {
				j++
			}
			runEnd = j
		}
	}
	return at, at >= 0
}

// wordKey is where the outermost of the `#` word and the `@` word the
// cursor is in starts, -1 when it is in neither: the word those two and a
// `:` word inside them share for the popup's state (B3, c3's B7).
func (m *Shell) wordKey() int {
	k := -1
	if h, ok := m.roomWord(); ok {
		k = h
	}
	if a, ok := m.atWord(); ok && (k < 0 || a < k) {
		k = a
	}
	return k
}

// personLine reports whether the draft is a line the `@` popup opens in
// (B2): a line a1 sends its tokens in (lineSendsTokens: a message, a `//`
// line, a line sent to the server as a command), and `/remove`, whose
// argument is a member of the room. Never `/invite`, which wants people
// not in the room, even where it goes to the server (a server known to
// lack rooms); nor any other line a local row runs in the client.
func (m *Shell) personLine() bool {
	if m.editing() {
		return true // an edit's text is a message's (M3.5a2, B9)
	}
	name, f2 := commandWords(m.draft)
	return name == "/remove" || name != "/invite" && m.lineSendsTokens(name, f2)
}

// personBase is what the `@` rows are drawn from (B7): the room in view,
// the people index published, and the mark, separator and your user_id the
// rows draw and leave out. Its people are cleaned once for it, so a change
// of the word's text sanitizes nothing (DESIGN §9.10).
type personBase struct {
	ref  roomRef
	idx  *client.PeopleIndex
	mark string
	sep  string
	you  string
}

// personKey is what the `@` rows were worked out for (B7): the text after
// the `@` and its base.
type personKey struct {
	text string
	base personBase
}

// personCand is one of the room's people as the rows draw it: its user_id
// as sent, what it matches on, its row, and whether it can be inserted.
type personCand struct {
	uid   string
	match string // the ID matched on: the user_id when Ident leaves it as it is, else as shown
	name  string // the name as shown, "" when B4 leaves it out
	row   compRow
	meta  compMeta
}

// personCache holds the `@` rows as last worked out, and the room's people
// as last cleaned; builds and visits count the work-outs and the users they
// visited, bases the cleanings, for the tests that bound them.
type personCache struct {
	key    personKey
	set    bool
	rows   []compRow
	meta   []compMeta
	more   bool
	builds int
	visits int

	base   personBase
	baseOK bool
	cands  []personCand
	bases  int
}

// personSet is the `@` word and the room's people that match it (B1 to B8).
// There is none in the path of /upload (M4.2a4, B3). In a room open to
// read they are those a message there can mention, and only a message, an edit
// or the caption of an /upload lists them. Its rows are kept until the text,
// the room or the index changes.
func (m *Shell) personSet() compSet {
	if !m.personLine() {
		return compSet{}
	}
	start, ok := m.atWord()
	if !ok || m.inUploadPath(start) {
		return compSet{}
	}
	s := compSet{kind: kindPerson, start: start, prefix: string(m.draft[start:m.pos()]), ok: true}
	ref := m.cur
	name, _ := commandWords(m.draft)
	if name != "" && name != "/upload" && m.reading() && !m.editing() {
		// A command there lists nobody, as before (M3.10k1, B9). An edit's
		// line that starts with / is text (M3.5a2, B9).
		return s
	}
	if m.viewRoom(ref) == nil || ref.srv < 0 || ref.srv >= len(m.servers) {
		return s // no room in the pane: no rows
	}
	b := personBase{ref, m.peopleOf(ref.srv), m.compMark(), m.glyphs().sep, m.servers[ref.srv].youID}
	k := personKey{s.prefix[1:], b}
	if k.text != "" && k.text == b.you {
		// Your own user_id typed in full lists no row: you are never listed
		// and a typed `@<your id>` still counts (B1, B4; a1's B1), so the
		// popup is not shown and Enter sends, as with no popup (B11). A row
		// shown here would put the ▶ on an ID Enter does not insert.
		return s
	}
	c := &m.persons
	if !c.baseOK || c.base != b {
		c.bases++
		c.base, c.baseOK = b, true
		c.cands = personCands(b)
	}
	if !c.set || c.key != k {
		c.builds++
		c.key, c.set = k, true
		var n int
		c.rows, c.meta, c.more, n = compPersonRows(c.cands, k.text)
		c.visits += n
	}
	s.rows, s.meta, s.more = c.rows, c.meta, c.more
	return s
}

// personCands are the people of b's room, not b.you, cleaned once: each
// user_id and name as sanitize.Ident shows them (a name left out when it
// shows nothing or equals the ID ignoring case, B4), the marks of B8 and
// B10, and the row drawn for it.
func personCands(b personBase) []personCand {
	people := b.idx.RoomPeople(b.ref.id)
	out := make([]personCand, 0, len(people))
	for _, p := range people {
		if p.UserID == b.you {
			continue
		}
		id := sanitize.Ident(p.UserID).String()
		name := sanitize.Ident(p.Name).String()
		if !sanitize.Visible(name) || strings.EqualFold(name, id) {
			name = "" // B4: nothing visible, or the ID again
		}
		// An ID Ident leaves as it is matches whole, past the width Ident
		// cuts it to; any other only on what Ident shows (B10).
		c := personCand{uid: p.UserID, match: p.UserID, name: name, meta: compMeta{id: p.UserID, bad: compOK}}
		switch {
		case !sanitize.IdentUnchanged(p.UserID):
			c.meta.bad, c.match = compUnsafe, id
		case !render.IsA3ID(p.UserID):
			c.meta.bad = compNotAnID
		}
		label := "@" + id
		if other := b.idx.LookAlike(p.UserID); other != "" {
			c.meta.alike = sanitize.Ident(other).String()
		}
		if c.meta.bad != compOK || c.meta.alike != "" {
			label = b.mark + label
		}
		desc := name
		if c.meta.alike != "" {
			desc = lookLike + c.meta.alike
			if name != "" {
				desc += b.sep + name
			}
		}
		c.row = compRow{name: label, desc: desc}
		out = append(out, c)
	}
	return out
}

// compPersonRows lists the people of cands whose user_id or name as shown
// starts with text (B5): the user_id equal to it, then those it starts,
// then those whose name does, each in byte order of user_id; the first
// compPeople, and whether another matched (B6). It visits each of them
// once, and says how many.
func compPersonRows(cands []personCand, text string) (rows []compRow, meta []compMeta, more bool, visits int) {
	var exact, ids, names []int
	for i, c := range cands {
		visits++
		idMatch := foldPrefix(c.match, text)
		switch {
		case !idMatch && !foldPrefix(c.name, text):
		case c.uid == text:
			exact = append(exact, i)
		case idMatch:
			ids = append(ids, i)
		default:
			names = append(names, i)
		}
	}
	order := append(append(exact, ids...), names...)
	if len(order) > compPeople {
		order, more = order[:compPeople], true
	}
	for _, i := range order {
		rows = append(rows, cands[i].row)
		meta = append(meta, cands[i].meta)
	}
	return rows, meta, more, visits
}
