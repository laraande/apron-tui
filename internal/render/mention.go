package render

import (
	"cmp"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Mentions in message text (slice M3.3a3, docs/briefs/M3.3a3.md,
// docs/DESIGN.md §4.3 "In message text" and §8.8): a user the message
// lists in body.mentions is drawn in the mention style where the text
// writes `@<user_id>`; `@&role` is drawn in the role style whatever
// body.mentions holds; a look-alike ID carries `[≈] ` before its `@`, and
// a listed one its name after it. Styling comes from body.mentions alone,
// never from what the text happens to say (spec 3.5.5).

// maxOddMentions is how many of a message's listed IDs that A.3 cannot
// write (a Cyrillic letter, an invisible character) are looked for in the
// text, and maxOddMentionBytes the longest such ID looked for: the scan
// walks a trie of them at each `@`, at most maxOddMentionBytes steps, so a
// long text stays linear whatever the server lists (docs/DESIGN.md §4.3:
// the IDs past them are not styled). An ID A.3 can write costs one map
// lookup per token, whatever their number. maxListedMentions is how many
// of body.mentions are read at each render, so that a list of any length
// costs at most that much (docs/DESIGN.md §4.3: the IDs past it are not
// styled).
const (
	maxOddMentions     = 64
	maxOddMentionBytes = 128
	maxListedMentions  = 1024
)

// maxMentionName is how many cells of a user's name follow a mention.
const maxMentionName = 24

// MaxRoomTitle is how many cells of a room's title take the place of its
// `#room_id`, the `#` not counted (M3.10g, B3).
const MaxRoomTitle = 24

// Mentions is what the pane works out of a message's body.mentions and the
// people index for render, which imports no client. Its strings are raw
// server data.
type Mentions struct {
	// IDs are body.mentions: the users the message mentions.
	IDs []string
	// Info says how a listed ID found in the text is drawn; it is called
	// at most once for each distinct ID in one render.
	Info func(id string) MentionInfo
	// Alike reports whether an A.3 `@id` of the text that is no listed
	// mention is a look-alike ID, so that it carries the mark too; nil for
	// none.
	Alike func(id string) bool
	// Room reports whether the `#id` of the text names a room, and the
	// title that is drawn in its place, "" for none; nil for no rooms. It is called at
	// most once for each distinct ID in one render (M3.10b B11, B16).
	Room func(id string) (title sanitize.Safe, ok bool)
	// Written, when not nil, takes the first MaxRoomIDs different IDs of
	// the `#room_id` tokens drawn, rooms or not, in the order drawn
	// (M3.10e B1, B2); those in code and in the reply quote are none.
	Written *[]string
}

// MaxRoomIDs is how many different IDs of one message Written takes
// (M3.10e B2).
const MaxRoomIDs = 8

// roomAnswer is Room's answer for one ID.
type roomAnswer struct {
	title sanitize.Safe
	ok    bool
}

// MentionInfo is how one mentioned user is drawn.
type MentionInfo struct {
	// You is a mention of you.
	You bool
	// Alike marks a look-alike ID (docs/DESIGN.md §4.3, V-S-3): another
	// user's collision key, or an ID that sanitize.Ident would change.
	Alike bool
	// Name follows the ID, dim, in parentheses; "" for none. The pane
	// decides when a name may be shown (B5); render cuts it to
	// maxMentionName cells.
	Name sanitize.Safe
}

// mentionCtx is Mentions made ready for the scan of one message.
type mentionCtx struct {
	m      *Mentions
	listed map[string]bool // the A.3 IDs
	odd    []string        // the IDs A.3 cannot write, at most maxOddMentions
	trie   *oddNode        // odd, by their bytes
	// info holds Info's answer for each ID drawn so far: a message that
	// repeats a mention cleans that user's name once. alike holds Alike's
	// the same way, for the unlisted tokens.
	info  map[string]MentionInfo
	alike map[string]bool
	// rooms holds Room's the same way, and roomSteps counts the runes the
	// `#` scan moved over, read by TestRoomTokenWork.
	rooms     map[string]roomAnswer
	roomSteps int
	// titled is what relabel draws for each `#room_id` that has a title:
	// `#` and the title, cut (M3.10g, B1, B3).
	titled map[string]string
	// steps counts the trie steps oddAt has taken: the scan's work, read
	// by TestMentionOddCaps.
	steps int
	// read counts the listed IDs newMentionCtx read: at most
	// maxListedMentions, read by TestMentionListedCap.
	read int
}

// oddNode is a node of the trie of the odd IDs: ends holds the index in
// odd of each ID that ends here.
type oddNode struct {
	next map[byte]*oddNode
	ends []int
}

// newMentionCtx readies m (nil for none) for the scan.
func newMentionCtx(m *Mentions) *mentionCtx {
	c := &mentionCtx{m: m}
	if m == nil {
		return c
	}
	for _, id := range m.IDs[:min(len(m.IDs), maxListedMentions)] {
		c.read++
		switch {
		case id == "":
		case IsA3ID(id):
			if c.listed == nil {
				c.listed = map[string]bool{}
			}
			c.listed[id] = true
		case len(id) <= maxOddMentionBytes && len(c.odd) < maxOddMentions && !slices.Contains(c.odd, id):
			c.odd = append(c.odd, id)
		}
	}
	if len(c.odd) > 0 {
		c.trie = &oddNode{}
		for k, id := range c.odd {
			n := c.trie
			for i := range len(id) {
				nx := n.next[id[i]]
				if nx == nil {
					if n.next == nil {
						n.next = map[byte]*oddNode{}
					}
					nx = &oddNode{}
					n.next[id[i]] = nx
				}
				n = nx
			}
			n.ends = append(n.ends, k)
		}
	}
	return c
}

// infoOf is Info's answer for id, asked once per render.
func (c *mentionCtx) infoOf(id string) MentionInfo {
	if c.m == nil || c.m.Info == nil {
		return MentionInfo{}
	}
	if v, ok := c.info[id]; ok {
		return v
	}
	if c.info == nil {
		c.info = map[string]MentionInfo{}
	}
	v := c.m.Info(id)
	c.info[id] = v
	return v
}

// alikeOf is Alike's answer for the unlisted A.3 token id, asked once per
// render.
func (c *mentionCtx) alikeOf(id string) bool {
	if c.m == nil || c.m.Alike == nil {
		return false
	}
	if v, ok := c.alike[id]; ok {
		return v
	}
	if c.alike == nil {
		c.alike = map[string]bool{}
	}
	v := c.m.Alike(id)
	c.alike[id] = v
	return v
}

// roomOf is Room's answer for id, asked once per render.
func (c *mentionCtx) roomOf(id string) roomAnswer {
	if v, ok := c.rooms[id]; ok {
		return v
	}
	if c.rooms == nil {
		c.rooms = map[string]roomAnswer{}
	}
	var v roomAnswer
	v.title, v.ok = c.m.Room(id)
	c.rooms[id] = v
	return v
}

// title notes that the token is drawn as `#` and title, cut.
func (c *mentionCtx) title(token string, title sanitize.Safe, ellipsis string) {
	if c.titled == nil {
		c.titled = map[string]string{}
	}
	if _, ok := c.titled[token]; !ok {
		c.titled[token] = "#" + cut(Line{spans: []span{{title.String(), 0}}}, MaxRoomTitle, ellipsis).Text()
	}
}

// written is where the drawn IDs go, nil for nowhere.
func (c *mentionCtx) written() *[]string {
	if c == nil || c.m == nil {
		return nil
	}
	return c.m.Written
}

// hasRooms reports a lookup for `#room_id` tokens.
func (c *mentionCtx) hasRooms() bool { return c.m != nil && c.m.Room != nil }

// withRooms is marks, sorted and apart, with those of the `#room_id` tokens
// of rs that name a room, and with Written set also of those that name none
// (markUnknown, drawn as written). A token that a mention, a role or a look-alike
// lies inside is not drawn as a room (M3.10b B12). offs are the runes' byte
// offsets.
func (c *mentionCtx) withRooms(marks []mark, rs []rune, offs []int) []mark {
	var out []mark
	k := 0 // the marks before it are in out
	scanSigil(rs, '#', func(id string, from, to int) {
		kind := markRoom
		if !c.roomOf(id).ok {
			if c.written() == nil {
				return
			}
			kind = markUnknown
		}
		m := mark{from: offs[from], to: offs[to], kind: kind, id: id}
		for k < len(marks) && marks[k].to <= m.from {
			out = append(out, marks[k])
			k++
		}
		if k == len(marks) || marks[k].from >= m.to {
			out = append(out, m)
		}
	}, &c.roomSteps)
	return append(out, marks[k:]...)
}

// oddAt is the first odd ID, in list order, that raw writes right after
// the `@` at at with no ASCII letter, digit or _ after it (B2), as its end
// in raw; -1 for none. It takes at most maxOddMentionBytes steps.
func (c *mentionCtx) oddAt(raw string, at int) (string, int) {
	best, to := -1, -1
	n := c.trie
	for k := at + 1; n != nil && k < len(raw); k++ {
		if n = n.next[raw[k]]; n == nil {
			break
		}
		c.steps++
		if len(n.ends) == 0 || k+1 < len(raw) && isASCIIIDChar(raw[k+1]) {
			continue
		}
		if e := n.ends[0]; best < 0 || e < best {
			best, to = e, k+1
		}
	}
	if best < 0 {
		return "", -1
	}
	return c.odd[best], to
}

// IsA3ID reports whether id is one whole A.3 ID: runes of [A-Za-z0-9_.+@:-]
// that start and end with a letter, a digit or _, so that `@id` (or
// `#id`) writes all of it.
// Its runes are ASCII, so it reads id's bytes: a byte of a longer rune is
// no ID rune either.
func IsA3ID(id string) bool {
	if id == "" || !IsIDEdge(rune(id[0])) || !IsIDEdge(rune(id[len(id)-1])) {
		return false
	}
	for i := range len(id) {
		if !IsIDRune(rune(id[i])) {
			return false
		}
	}
	return true
}

type markKind uint8

const (
	markMention markKind = iota // a listed ID
	markRole                    // an `@&` token
	markAlike                   // an unlisted A.3 token whose ID is a look-alike
	markRoom                    // a `#room_id` that names a room
	markUnknown                 // a `#room_id` that names none, for Written
)

// mark is a place in the text, in bytes: from the @ or # to the end of the
// ID.
type mark struct {
	from, to int
	kind     markKind
	id       string
}

// find gives the marks of raw, in order and apart (B2, B4, B8), where
// before and after are the drawn characters just before and after raw (0
// for none): in markdown the text of an emphasis is drawn next to its
// neighbors' (`@bob**by**` is drawn `@bobby`, no mention of bob). It is
// linear in raw, with at most maxOddMentionBytes steps at each `@`.
func (c *mentionCtx) find(raw string, before, after rune) []mark {
	if c == nil || !strings.Contains(raw, "@") && !(c.hasRooms() && strings.Contains(raw, "#")) {
		return nil
	}
	if before == 0 && after == 0 {
		return c.scan(raw)
	}
	pre, post := "", ""
	// A control neighbor (an ESC, a C1 control) is drawn as part of a ␛
	// with the raw text's own: scanned as DEL, as an escape is (scan).
	ctl := func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r <= 0x9f {
			return 0x7f
		}
		return r
	}
	if before != 0 {
		pre = string(ctl(before))
	}
	if after != 0 {
		post = string(ctl(after))
	}
	var out []mark
	for _, m := range c.scan(pre + raw + post) {
		m.from -= len(pre)
		m.to -= len(pre)
		if m.from >= 0 && m.to <= len(raw) {
			out = append(out, m)
		}
	}
	return out
}

// scan is find for raw alone. No mark falls inside an escape sequence
// (sanitize.EscapeRanges): what sanitize removes with one
// (`\x1b]0;@bob\x07`, a CSI whose final byte is `@`) is never drawn as a
// mention. The scan reads each sequence's bytes as DEL, so the ␛ drawn in
// its place stands before a mention as any other symbol does.
func (c *mentionCtx) scan(raw string) []mark {
	escs := sanitize.EscapeRanges(raw)
	if len(escs) > 0 {
		b := []byte(raw)
		for _, e := range escs {
			for k := e[0]; k < e[1]; k++ {
				b[k] = 0x7f
			}
		}
		raw = string(b)
	}
	// Each rune's byte offset in raw: an invalid byte is one rune of one
	// byte in both []rune and range.
	rs := make([]rune, 0, len(raw))
	offs := make([]int, 0, len(raw)+1)
	for off, r := range raw {
		rs, offs = append(rs, r), append(offs, off)
	}
	offs = append(offs, len(raw))
	// A match is not in a URL (a1's rule), not after an ASCII letter or
	// digit (N147).
	urls := URLRanges(rs)
	ui := 0
	var all []mark
	var prio []int // odd IDs and roles take their place before tokens do
	add := func(m mark, p int) {
		all = append(all, m)
		prio = append(prio, p)
	}
	for i := 0; i < len(rs); i++ {
		for ui < len(urls) && urls[ui][1] <= i {
			ui++
		}
		if ui < len(urls) && urls[ui][0] <= i {
			continue
		}
		if rs[i] != '@' || i > 0 && IsASCIIAlnum(rs[i-1]) {
			continue
		}
		limit := len(rs)
		if ui < len(urls) {
			limit = urls[ui][0]
		}
		if i+1 < len(rs) && rs[i+1] == '&' {
			// B8: `@&` and the A.3 ID after it. The run ends where
			// ScanTokens would start a token (an @ not after an ASCII
			// letter or digit, with an edge rune after it; N21, N148), as
			// ScanTokens does not read `@&` as a run: `@&ops+@bob` is the
			// role @&ops and the token @bob, in the text as in
			// body.mentions.
			end := i + 2
			if end < limit && IsIDEdge(rs[end]) {
				j := end
				for j < limit && IsIDRune(rs[j]) {
					if rs[j] == '@' && !IsASCIIAlnum(rs[j-1]) && j+1 < limit && IsIDEdge(rs[j+1]) {
						break
					}
					j++
				}
				for j > end && !IsIDEdge(rs[j-1]) {
					j--
				}
				end = j
			}
			if end > i+2 { // a bare `@&` is no role
				add(mark{from: offs[i], to: offs[end], kind: markRole}, 0)
			}
			continue
		}
		if id, to := c.oddAt(raw, offs[i]); to >= 0 {
			add(mark{from: offs[i], to: to, kind: markMention, id: id}, 0)
		}
	}
	ScanTokens(rs, func(id string, from, to int) {
		switch {
		case c.listed[id]:
			add(mark{from: offs[from], to: offs[to], kind: markMention, id: id}, 1)
		case c.alikeOf(id):
			add(mark{from: offs[from], to: offs[to], kind: markAlike, id: id}, 1)
		}
	}, nil)
	idx := make([]int, len(all))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		return cmp.Or(cmp.Compare(all[a].from, all[b].from), cmp.Compare(prio[a], prio[b]))
	})
	var out []mark
	end, ei := 0, 0
	for _, i := range idx {
		m := all[i]
		for ei < len(escs) && escs[ei][1] <= m.from {
			ei++
		}
		if m.from >= end && (ei == len(escs) || escs[ei][0] >= m.to) {
			out = append(out, m)
			end = m.to
		}
	}
	if c.hasRooms() {
		out = c.withRooms(out, rs, offs)
	}
	return out
}

// isASCIIIDChar is an ASCII letter, digit or _: what may not follow an ID
// that A.3 cannot write (B2).
func isASCIIIDChar(b byte) bool {
	return b == '_' || IsASCIIAlnum(rune(b))
}

// segment draws raw[lo:hi], with the marks inside it, after prev (see
// Options.blockAfter). marks are sorted; one that starts inside the
// segment and ends after it is not drawn (a URL took its place).
func (o Options) segment(prev, raw string, lo, hi int, a attr, marks []mark) ([]span, string) {
	var out []span
	at := lo
	plain := func(to int) {
		if to > at {
			var sp []span
			sp, prev = o.blockAfter(prev, raw[at:to], a)
			out = append(out, sp...)
		}
	}
	g := o.glyphs()
	i, _ := slices.BinarySearchFunc(marks, lo, func(m mark, lo int) int { return cmp.Compare(m.from, lo) })
	for ; i < len(marks) && marks[i].from < hi; i++ {
		m := marks[i]
		if m.to > hi {
			continue
		}
		if w := o.men.written(); w != nil && (m.kind == markRoom || m.kind == markUnknown) &&
			len(*w) < MaxRoomIDs && !slices.Contains(*w, m.id) {
			*w = append(*w, m.id)
		}
		if m.kind == markUnknown {
			continue // drawn as the text around it
		}
		plain(m.from)
		var info MentionInfo
		extra := attr(0)
		switch m.kind {
		case markRole:
			extra = attrRole
		case markAlike:
			info.Alike = true
		case markRoom:
			if o.links != nil {
				*o.links = append(*o.links, Found{Room: m.id}) // Links
			}
			extra = attrRoom
			// The token stays in the span until relabel: what reads and
			// measures a label's drawing does so with the ID (M3.10g, B1, B2).
			if t := o.men.roomOf(m.id).title; t.String() != "" {
				o.men.title("#"+m.id, t, g.ellipsis)
				extra |= attrTitle
			}
		default:
			info = o.men.infoOf(m.id)
			extra = attrMention
			if info.You {
				extra |= attrYou
			}
		}
		if info.Alike {
			out = append(out, span{g.alike + " ", attrAlike | attrShown})
			prev = ""
		}
		var sp []span
		sp, prev = o.blockAfter(prev, raw[m.from:m.to], a|extra)
		out = append(out, sp...)
		if extra&attrTitle != 0 {
			prev = "" // the title is drawn there, not the ID
		}
		if name := o.mentionName(info.Name); name != "" {
			out = append(out, span{" (", attrName | attrShown}, span{name, attrName | attrShown}, span{")", attrName | attrShown})
			prev = ""
		}
		at = m.to
	}
	plain(hi)
	return out, prev
}

// mentionName is name cut to maxMentionName cells, ending in the ellipsis.
func (o Options) mentionName(name sanitize.Safe) string {
	if name.String() == "" {
		return ""
	}
	return cut(Line{spans: []span{{name.String(), 0}}}, maxMentionName, o.glyphs().ellipsis).Text()
}
