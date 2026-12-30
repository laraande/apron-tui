package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The keys and the selection hints read one list of what the row offers
// (M4.1e1, B1, B2, docs/briefs/M4.1e1.md).

// hintKeys are the keys a selection hint names, with the action of each.
var hintKeys = map[string]action{
	"r": actReply, "+": actReact, "Enter retry": actRetry, "Enter": actLoad,
	"p": actPreview, "d": actDelete, "e": actEditPost,
}

// C2 (B1, B2): for every row of C1, each action a hint names is in the list
// and not refused, but for B2's differences, which are data: a refusal that
// the hint names all the same, and an offer's note.
func TestHintsMatchOffers(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range skCases() {
		m, _ := skShell(t, c.reading, c.row, c.more)
		g := m.glyphs()
		hint := m.selectionHints(g, true, false)[0]
		for part := range strings.SplitSeq(hint, g.sep) {
			if part == "Enter actions" {
				// M4.1e2, B15: the menu, not an offer.
				if it := m.selItem(); it == nil || m.retriesAtOnce(it) {
					t.Errorf("%s: the menu is hinted on a row that has none", c.name)
				}
				continue
			}
			key, _, _ := strings.Cut(part, " ")
			if strings.HasPrefix(part, "Enter retry") {
				key = "Enter retry" // M4.1e4, B14
			}
			a, ok := hintKeys[key]
			if !ok {
				continue
			}
			_, o := m.offerOf(a)
			if o == nil {
				t.Errorf("%s: %q is hinted and not offered", c.name, part)
				continue
			}
			if o.note != "" {
				seen[fmt.Sprintf("%s: %s", key, o.note)] = true
			}
			if r := o.no(); r != nil {
				if !r.hinted {
					t.Errorf("%s: %q is hinted and refused: %s", c.name, part, r.why)
				}
				seen[key+" refused: "+r.why] = true
			}
		}
		// A refusal that is named all the same is one of a hinted action.
		for _, o := range m.offers() {
			if r := o.no(); r != nil && r.hinted && o.named == "" && o.act != actEditPost && o.act != actRetry {
				t.Errorf("%s: %v is marked hinted and no hint names it", c.name, o.words)
			}
		}
	}
	want := []string{
		"Enter retry refused: ! Example Chat is not signed in: nothing sent",
		"Enter retry: reads the room again",
		"Enter retry: waited out",
		"e refused: finish or Esc the command first",
		"e refused: finish or Esc the edit first",
		"e refused: finish or Esc the thread title first",
		"r refused: finish or Esc the command first",
		"r refused: finish or Esc the edit first",
		"r refused: finish or Esc the thread title first",
	}
	if got := slices.Sorted(maps.Keys(seen)); !slices.Equal(got, want) {
		t.Errorf("differences:\n%s", strings.Join(got, "\n"))
	}
}

// B2: with no row selected the list is empty, also in a room open to read.
func TestNoRowOffersNothing(t *testing.T) {
	for _, reading := range []bool{false, true} {
		rows := skRows()
		m, _ := skShell(t, reading, rows[len(rows)-1], nil)
		if o := m.offers(); len(o) != 0 {
			t.Errorf("reading %v: %d offers", reading, len(o))
		}
	}
}
