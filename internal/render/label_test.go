package render

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Short labels for links (slice M3.10f, docs/briefs/M3.10f.md).

// everyApron labels every Apron link with its own address between marks, so
// that taking the marks out gives back what is drawn without labels.
func everyApron(labelled map[string]bool) LinkLabel {
	return func(l sanitize.Link) (sanitize.Safe, bool) {
		t := l.Text().String()
		if _, ok := sanitize.CutApron(t); !ok || sanitize.HostChanged(l) {
			return sanitize.Safe{}, false
		}
		if sanitize.StringWidth(t)+2 > sanitize.MaxLineWidth {
			return sanitize.Safe{}, false // Line would cut the marks off
		}
		if labelled != nil {
			labelled[t] = true
		}
		return sanitize.Line("«" + t + "»"), true
	}
}

// C11 (B1, B5): with labels, a message lists the same links, copies and views
// as the same text, draws what it drew with each address in its label's
// place, and draws no labelled address outside code.
func FuzzLabelChangesDrawingOnly(f *testing.F) {
	for _, s := range []string{
		"see https://link.apron.chat/#room=ops now", "[x](apron:?room=ops) <apron:?room=ops>",
		"![a](https://link.apron.chat/#room=a) # h\n\n| a |\n|---|\n| apron:?room=a |",
		"`https://link.apron.chat/#room=a` @bob #ops\x1b[mhttps://link.apron.chat/#room=b",
		"[https://link.apron.chat/#room=a](https://link.apron.chat/#room=a)", "[](<apron:?room=x>)apron:?room=x",
		"www.example.com https://LINK.apron.chat/#room=Ops.", "<https://link.apron.chat#message=1&room=a> ~~apron:?~~",
	} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, text string, md bool) {
		// A tab's width depends on what is before it on the line, a label too.
		if strings.ContainsAny(text, "«»\t") || md && (strings.Contains(text, "&Tab;") || strings.Contains(text, "&#")) {
			t.Skip()
		}
		m := Message{Text: text, Markdown: md, Mentions: &Mentions{
			IDs: []string{"bob"}, Room: func(string) (sanitize.Safe, bool) { return sanitize.Safe{}, true },
		}}
		lm := m
		labelled := map[string]bool{}
		lm.Link = everyApron(labelled)
		if a, b := Links(m), Links(lm); !reflect.DeepEqual(a, b) {
			t.Fatalf("links %v, want %v", b, a)
		}
		o := Options{Width: noWrap}
		if a, b := CopyText(m, o), CopyText(lm, o); a != b {
			t.Fatalf("copy %q, want %q", b, a)
		}
		view := Options{Width: 40, Placeholders: true}
		if a, b := View(m, view), View(lm, view); !reflect.DeepEqual(a, b) {
			t.Fatalf("view %v, want %v", b, a)
		}
		plain, got := Body(m, o), Body(lm, o)
		if len(plain) != len(got) {
			t.Fatalf("%d lines, want %d", len(got), len(plain))
		}
		for i := range got {
			var back strings.Builder
			for _, s := range got[i].spans {
				switch {
				case s.attr&attrLabel != 0:
					back.WriteString(strings.TrimSuffix(strings.TrimPrefix(s.text, "«"), "»"))
				default:
					if s.attr&attrURL != 0 && labelled[s.text] {
						t.Fatalf("%q drawn as an address", s.text)
					}
					back.WriteString(s.text)
				}
			}
			if back.String() != plain[i].Text() {
				t.Fatalf("line %d: %q, want %q", i, back.String(), plain[i].Text())
			}
		}
		for range Body(lm, Options{Width: 12}) {
		}
	})
}

// A label is underlined without color, has an address's color with it, and
// is dim in a reply quote (B11, B12).
func TestLabelStyle(t *testing.T) {
	look := func(sanitize.Link) (sanitize.Safe, bool) { return sanitize.Line("↗ #ops"), true }
	m := Message{Text: "apron:?room=ops", Markdown: true, Reply: &Reply{Text: "<apron:?room=ops>", Markdown: true, Link: look}, Link: look}
	m.Text = "<apron:?room=ops>"
	for _, noColor := range []bool{false, true} {
		o := Options{Width: 40, NoColor: noColor}
		lines := Body(m, o)
		want := "\x1b[34m↗ #ops\x1b[m"
		if noColor {
			want = "\x1b[4m↗ #ops\x1b[m"
		}
		if got := lines[1].Styled(o); !strings.Contains(got, want) {
			t.Errorf("no color %v: %q", noColor, got)
		}
		if got := lines[0].Styled(o); !strings.Contains(got, "↗ #ops") || strings.Contains(got, "34m") {
			t.Errorf("quote: %q", got)
		}
	}
}

// Where the quote or the reply bar reads only the front of a long message,
// every link in it keeps its address: one cut there could name another room
// (B11). The message's own row has its labels.
func TestLabelNotForACutAddress(t *testing.T) {
	look := func(sanitize.Link) (sanitize.Safe, bool) { return sanitize.Line("LABEL"), true }
	const front = "https://link.apron.chat/#room=ops"
	// fill is head and tail, replySourceLimit bytes with a filler between
	// that draws next to nothing.
	fill := func(head, tail string) string {
		n := replySourceLimit - len(head) - len(tail)
		return head + strings.Repeat("\u202e", n/3) + strings.Repeat("x", n%3) + tail
	}
	for _, tc := range []struct {
		name, src, rest string // the text up to the cut, and after it
		md, label       bool
	}{
		{"cut in the address", fill("", " "+front), "ecret tail", false, false},
		{"cut in the address, markdown", fill("", " "+front), "ecret tail", true, false},
		{"its front on its own too", fill(front+" ", " "+front), "ecret tail", false, false},
		{"its front on its own too, markdown", fill(front+" ", " "+front), "ecret tail", true, false},
		{"a markdown link", fill(front+" ", " [x]("+front), "ecret) tail", true, false},
		{"a destination that goes on with a quote", fill(front+" ", " [x]("+front), `"secret) tail`, true, false},
		{"with <", fill(front+" ", " [x]("+front), "<secret) tail", true, false},
		{"with a backtick", fill(front+" ", " [x]("+front), "`secret) tail", true, false},
		{"with '", fill(front+" ", " [x]("+front), "'secret) tail", true, false},
		{"cut after the quote", fill(front+" ", " [x]("+front+`"se`), "cret) tail", true, false},
		{"a definition", fill("[x][r] "+front+" ", "\n\n[r]: "+front), "ecret\n", true, false},
		{"a link the cut does not touch", fill(front+" ", "x"), "tail", false, false},
		{"a link the cut does not touch, markdown", fill(front+" ", "x"), "tail", true, false},
		{"cut at its end", fill(front+" ", " "+front), " tail", false, false},
		{"one byte more", fill(front+" ", "x"), "x", false, false},
		{"as long as is read", fill(front+" ", " "+front), "", false, true},
		{"as long as is read, markdown", fill(front+" ", " "+front), "", true, true},
	} {
		if len(tc.src) != replySourceLimit {
			t.Fatalf("%s: the cut is at %d", tc.name, len(tc.src))
		}
		r := Reply{Text: tc.src + tc.rest, Markdown: tc.md, Link: look}
		m := Message{Text: r.Text, Markdown: tc.md, Link: look, Reply: &r}
		lines := Body(m, Options{Width: 200})
		own := ""
		for _, l := range lines[1:] {
			own += l.Text()
		}
		if !strings.Contains(own, "LABEL") {
			t.Errorf("%s: the message's own row has no label: %q", tc.name, own)
		}
		for where, got := range map[string]string{"bar": ReplyFirstLine(r, Options{}), "quote": lines[0].Text()} {
			if strings.Contains(got, "LABEL") != tc.label {
				t.Errorf("%s: the %s is %q, label %v", tc.name, where, got, tc.label)
			}
		}
	}
	// TitleLine keeps the address.
	if got := TitleLine(Reply{Text: front, Link: look}, Options{}); got != front {
		t.Errorf("title %q", got)
	}
}

// A row never ends right after a label's arrow, or `link:`: the first word
// goes with it, unless the two don't fit in a row together (B12). An arrow
// that a message writes itself wraps as any word.
func TestLabelArrowWrap(t *testing.T) {
	const addr = "https://link.apron.chat/#room=ops"
	for _, tc := range []struct {
		name, label, text string
		md                bool
		width             int // of the text, without the gutter
		want              []string
	}{
		{"at a row's end", "↗ #ops", "a room " + addr + " now", false, 9, []string{"a room", "↗ #ops", "now"}},
		{"ASCII", "link: #ops", "a room " + addr, false, 14, []string{"a room", "link: #ops"}},
		{"in brackets", "↗ #ops", "[a room](" + addr + ")", true, 10, []string{"a room", "<↗ #ops>"}},
		{"the bracket before it stays", "↗ #ops", "[](" + addr + ")", true, 7, []string{"<", "↗ #ops>"}},
		{"the bracket after it goes on", "↗ #ops", "[](" + addr + ")", true, 6, []string{"<", "↗ #ops", ">"}},
		{"a word glued before it", "↗ #ops", "aaaaa(" + addr + ")", false, 9, []string{"aaaaa(", "↗ #ops)"}},
		{"glued with a colon, ASCII", "link: #ops", "aaaaa:" + addr, false, 13, []string{"aaaaa:", "link: #ops"}},
		{"the row ends in link:", "link: #ops", "aaaaaaaa:" + addr, false, 12, []string{"aaaaaaaa:", "link: #ops"}},
		{"a word glued after it", "↗ #ops", "aaaaa(" + addr + `"bbbbb`, false, 9, []string{"aaaaa(", `↗ #ops"bb`, "bbb"}},
		{"in a quote", "↗ #ops", "> aaaaa(" + addr + ")", true, 11, []string{"│ aaaaa(", "│ ↗ #ops)"}},
		{"in a list", "↗ #ops", "- aaaaa(" + addr + ")", true, 11, []string{"• aaaaa(", "  ↗ #ops)"}},
		{"glued, too long for a row", "↗ #platform", "aa(" + addr + ")", false, 9, []string{"aa(↗", "#platform", ")"}},
		{"labels side by side", "↗ #ops", "<" + addr + "><" + addr + ">", true, 9, []string{"↗ #ops", "↗ #ops"}},
		{"it fits", "↗ #ops", "a room " + addr, false, 13, []string{"a room ↗ #ops"}},
		{"later words wrap", "↗ Message in #ops", addr, false, 9, []string{"↗ Message", "in #ops"}},
		{"in a table", "↗ #ops", "| a |\n|---|\n| see " + addr + " |", true, 8, []string{"a", "────────", "see", "↗ #ops"}},
		{"in a heading", "↗ #ops", "# room " + addr, true, 9, []string{"# room", "↗ #ops"}},
		{"too long for a row", "↗ #platform", "see " + addr, false, 9, []string{"see", "↗", "#platform"}},
		{"two labels", "↗ #ops", addr + " " + addr, false, 9, []string{"↗ #ops", "↗ #ops"}},
		{"a message's own arrow", "", "a room ↗ #ops", false, 9, []string{"a room ↗", "#ops"}},
	} {
		m := Message{Text: tc.text, Markdown: tc.md, Link: func(sanitize.Link) (sanitize.Safe, bool) {
			return sanitize.Line(tc.label), true
		}}
		var got []string
		for _, l := range Body(m, Options{Width: tc.width + 2}) {
			if l.Width() > tc.width+2 {
				t.Errorf("%s: %q is %d cells", tc.name, l.Text(), l.Width())
			}
			got = append(got, strings.TrimPrefix(l.Text(), "▏ "))
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The property of TestLabelArrowWrap for random text around a label, apart
// from it or glued to it, at every width: no row wider than its width, no text
// lost, and no row ends after the arrow, or inside `link:`, unless the arrow
// and the first word fit in none.
func TestLabelArrowWrapProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 10))
	words := []string{"a", "room", "日本語", "e\u0301", "supercalifragilistic", "👍🏽", "-", "x-y", "(", "aaaaaaa:", ")", "see("}
	for range 20000 {
		first := words[r.IntN(8)]
		arrow := []string{"↗", "link:"}[r.IntN(2)]
		runs := []span{{"", 0}, {arrow + " " + first + " end", attrURL | attrLabel}, {"", 0}}
		if r.IntN(2) == 0 {
			runs[1].text = arrow + " " + first
		}
		for _, k := range []int{0, 2} {
			for range r.IntN(4) {
				runs[k].text += words[r.IntN(len(words))] + []string{" ", ""}[r.IntN(2)]
			}
		}
		if r.IntN(4) == 0 { // another label right after it
			runs = append(runs[:2], runs[1], runs[2])
		}
		pre := []span{{strings.Repeat("|", r.IntN(4)), attrMark}}
		width := minContent + len(pre[0].text) + r.IntN(30)
		room := width - len(pre[0].text)
		all, rows := "", ""
		for _, run := range runs {
			all += run.text
		}
		// What must fit is up to the first place a line may break.
		head := first
		if first == "x-y" {
			head = "x-"
		}
		fits := sanitize.StringWidth(arrow+" "+head) <= room
		for _, l := range wrap(runs, width, pre, pre, wordWrap) {
			text := strings.TrimPrefix(l.Text(), pre[0].text)
			rows += text
			if l.Width() > width {
				t.Fatalf("%q at %d: %q is wider", all, room, text)
			}
			if fits && (strings.HasSuffix(text, arrow) || arrow == "link:" && strings.HasSuffix(text, "link")) {
				t.Fatalf("%q at %d: a row ends after the arrow: %q", all, room, text)
			}
		}
		if a, b := strings.ReplaceAll(all, " ", ""), strings.ReplaceAll(rows, " ", ""); a != b {
			t.Fatalf("at %d: %q, want %q", room, b, a)
		}
	}
}
