package ui

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/laraande/apron-tui/internal/store"
)

// The `:` emoji of the completion popup (docs/DESIGN.md §8.8; slice
// M3.1c3, docs/briefs/M3.1c3.md). The table is gemoji's db/emoji.json at
// release v4.1.0, byte for byte (internal/ui/gemoji, MIT, with its
// notice). It is apron-tui's own data, not a server's.

//go:embed gemoji/emoji.json
var gemojiJSON []byte

// gemojiName is one name of the table (B1: each alias is its own row) and
// the emoji it stands for, as the table has it.
type gemojiName struct {
	name, emoji string
}

var (
	gemojiOnce  sync.Once
	gemojiNames []gemojiName    // by name, byte order
	gemojiTones map[string]bool // emojiTones
	gemojiReads atomic.Int32    // how often the table was read: at most once
)

// gemojiTable is the only reader of the table (B1): it reads each
// entry's `aliases`, `emoji` and `skin_tones` once, at the first `:` word
// or the first `:` search in the reaction picker (react.go), and keeps the
// names in byte order. Another form of the table (a trimmed file) replaces
// it by changing this function and the data folder alone.
func gemojiTable() []gemojiName {
	gemojiOnce.Do(func() {
		gemojiReads.Add(1)
		var entries []struct {
			Emoji   string   `json:"emoji"`
			Aliases []string `json:"aliases"`
			Tones   bool     `json:"skin_tones"`
		}
		if json.Unmarshal(gemojiJSON, &entries) != nil {
			return // embedded and pinned by a test: not reached
		}
		gemojiTones = make(map[string]bool, len(entries))
		for _, e := range entries {
			gemojiTones[store.EmojiKey(e.Emoji)] = e.Tones
			for _, a := range e.Aliases {
				gemojiNames = append(gemojiNames, gemojiName{a, e.Emoji})
			}
		}
		slices.SortStableFunc(gemojiNames, func(a, b gemojiName) int { return strings.Compare(a.name, b.name) })
	})
	return gemojiNames
}

// emojiTones is the table's emojis, each without U+FE0F (store.EmojiKey),
// and whether it takes a skin tone.
func emojiTones() map[string]bool {
	gemojiTable()
	return gemojiTones
}

// emojiChar reports whether r may follow the `:` of an emoji word (B2).
func emojiChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '+' || r == '-'
}

// emojiWord is where the `:` word at the cursor starts (B2): the `:`
// before the cursor with only `a-z 0-9 _ + -` between, at the draft's
// start or after a character that is no ASCII letter or digit, and at
// least one character after it (a bare `:` is no word, B3).
func (m *Shell) emojiWord() (int, bool) {
	d := m.draft
	p := m.pos()
	i := p - 1
	for ; i >= 0 && emojiChar(d[i]); i-- {
	}
	if i < 0 || d[i] != ':' || i == p-1 || i > 0 && asciiAlnum(d[i-1]) {
		return 0, false
	}
	return i, true
}

// emojiSet is the `:` word and the names that match it (B4): the name
// equal to the text first, then the others that start with it, then those
// that contain it, each group in byte order. A row's name is the emoji, a
// space and `:name:`; its meta holds the emoji for the insert (B5).
// There is none in the path of /upload (M4.2a4, B3).
func (m *Shell) emojiSet() compSet {
	start, ok := m.emojiWord()
	if !ok || m.inUploadPath(start) {
		return compSet{}
	}
	s := compSet{kind: kindEmoji, start: start, prefix: string(m.draft[start:m.pos()]), ok: true}
	text := s.prefix[1:]
	var contains []gemojiName
	add := func(g gemojiName) {
		s.rows = append(s.rows, compRow{name: g.emoji + " :" + g.name + ":"})
		s.meta = append(s.meta, compMeta{id: g.emoji})
	}
	table := gemojiTable()
	for _, g := range table {
		if g.name == text {
			add(g)
		}
	}
	for _, g := range table {
		switch {
		case g.name == text:
		case strings.HasPrefix(g.name, text):
			add(g)
		case strings.Contains(g.name, text):
			contains = append(contains, g)
		}
	}
	for _, g := range contains {
		add(g)
	}
	return s
}
