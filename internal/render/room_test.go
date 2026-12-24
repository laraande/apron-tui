package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// `#room_id` in message text (A.3; slice M3.10b, docs/briefs/M3.10b.md).

// rooms is a lookup of the rooms in titles, "" for no title, counting its
// calls in n when not nil.
func rooms(titles map[string]string, n *int) func(string) (sanitize.Safe, bool) {
	return func(id string) (sanitize.Safe, bool) {
		if n != nil {
			*n++
		}
		t, ok := titles[id]
		return sanitize.Ident(t), ok
	}
}

var opsRooms = map[string]string{"ops": "Operations", "r_82": "Operations", "quiet": ""}

// C12 (B12; N147): what is a `#room_id`.
func TestN147_HashInTextAfterNonASCIILetter(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string // the styled tokens
	}{
		{"see #ops now", []string{"#Operations"}},
		{"é#ops", []string{"#Operations"}},
		{"tag#ops", nil},
		{"2#ops", nil},
		{"##ops", []string{"#Operations"}},
		{"#opsx", nil},
		{"#ops.x", nil},
		{"#ops.", []string{"#Operations"}},
		{"#ops-", []string{"#Operations"}},
		{"#OPS", nil},
		{"# ops #", nil},
		{"https://x.example/#ops", nil},
		{"ftp://x.example/#ops", nil},
		{"#ops https://x.example/", []string{"#Operations"}},
		{"\x1b]0;#ops\x07", nil},
		{"\x1b[31m#ops", []string{"#Operations"}},
		{"*#ops* and **#ops**", []string{"#Operations", "#Operations"}},
		{"#ops**x**", nil},
		{"#ops.@bob", nil},
		{"#ops @bob #quiet", []string{"#Operations", "#quiet"}},
	} {
		m := Message{Text: tc.text, Markdown: true, Mentions: &Mentions{IDs: []string{"bob"}, Room: rooms(opsRooms, nil)}}
		got := withAttr(Body(m, Options{Width: 200}), attrRoom)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q, want %q", tc.text, got, tc.want)
		}
	}
}

// A mention or a look-alike inside a room's token is drawn, and the
// room is not; also when a room has that whole ID.
func TestRoomTokenWithAMentionInside(t *testing.T) {
	all := map[string]string{"ops.@bob": "Both", "ops.@sam": "Alike", "ops": "Operations"}
	for _, tc := range []struct{ text, mention string }{
		{"#ops.@bob", "@bob"}, {"#ops.@sam", "@sam"},
	} {
		m := Message{Text: tc.text, Mentions: &Mentions{IDs: []string{"bob"}, Room: rooms(all, nil),
			Alike: func(id string) bool { return id == "sam" }}}
		lines := Body(m, Options{Width: 80})
		if got := withAttr(lines, attrRoom); got != nil {
			t.Errorf("%q: room %q", tc.text, got)
		}
		if !strings.Contains(joined(lines), tc.mention) || strings.Contains(joined(lines), "(") {
			t.Errorf("%q: %q", tc.text, joined(lines))
		}
	}
}

// joined is the lines' text, each on its own line.
func joined(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text() + "\n")
	}
	return b.String()
}

// C1, C2, C3 (M3.10g, B1, B2; M3.10b C11, C13): a title takes the ID's
// place, cyan, not bold, and cut; underlined without color, as written
// where there is no title.
func TestRoomTokenStyleAndTitle(t *testing.T) {
	long := "A very long room title that goes on"
	m := Message{Text: "see #ops, #quiet and #long", Mentions: &Mentions{Room: rooms(map[string]string{"ops": "Operations", "quiet": "", "long": long}, nil)}}
	for _, tc := range []struct {
		o    Options
		want string
		sgr  []string
	}{
		{Options{Width: 80}, "see #Operations, #quiet and #A very long room title …",
			[]string{"\x1b[36m#Operations\x1b[m", "\x1b[36m#quiet\x1b[m"}},
		{Options{Width: 80, NoColor: true}, "see #Operations, #quiet and #A very long room title …",
			[]string{"\x1b[4m#Operations\x1b[m", "\x1b[4m#A very long room title …\x1b[m", " #quiet and "}},
		{Options{Width: 80, ASCII: true}, "see #Operations, #quiet and #A very long room titl...",
			[]string{"\x1b[36m#Operations\x1b[m"}},
		{Options{Width: 80, ASCII: true, NoColor: true}, "see #Operations, #quiet and #A very long room titl...",
			[]string{"\x1b[4m#Operations\x1b[m", " #quiet and "}},
	} {
		l := Body(m, tc.o)[0]
		if got := strings.TrimPrefix(l.Text(), tc.o.glyphs().gutter); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.o, got, tc.want)
		}
		styled := l.Styled(tc.o)
		for _, s := range tc.sgr {
			if !strings.Contains(styled, s) {
				t.Errorf("%q not in %q", s, styled)
			}
		}
		if strings.Contains(styled, "\x1b[1;36m#") || strings.Contains(styled, "Operations)") {
			t.Errorf("bold, or a title after: %q", styled)
		}
	}
}

// C4 (B3): the title wraps between words like text, also in a heading and a
// table, whose widths are those of the titles.
func TestRoomTitleWraps(t *testing.T) {
	m := Message{Text: "see #r9 now", Mentions: &Mentions{Room: rooms(map[string]string{"r9": "Weekly platform engineering review"}, nil)}}
	var got []string
	for _, l := range Body(m, Options{Width: 18}) {
		got = append(got, strings.TrimPrefix(l.Text(), Options{}.glyphs().gutter))
	}
	if want := []string{"see #Weekly", "platform", "enginee… now"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, text := range []string{"# #r9", "| #r9 |\n|---|\n| x |"} {
		md := Message{Text: text, Markdown: true, Mentions: m.Mentions}
		if s := joined(Body(md, Options{Width: 60})); !strings.Contains(s, "#Weekly platform enginee…") || strings.Contains(s, "r9") {
			t.Errorf("%q: %q", text, s)
		}
	}
}

// C7, C8 (B4): what `y` copies is the same whatever the titles are.
func FuzzRoomTitleCopy(f *testing.F) {
	f.Add("see #ops and `#ops` [#ops](https://a.example) #quiet\n\n| #ops |\n|---|", "Operations", true)
	f.Add("> # #ops\n- #ops **#ops**x", "a b c d e f g h i j k l m n o p", true)
	f.Add("#ops.@bob #0\u06ec", "\x1b]52;c;x\x07", false)
	f.Fuzz(func(t *testing.T, text, title string, md bool) {
		lookup := func(string) (sanitize.Safe, bool) { return sanitize.Ident(title), true }
		for _, o := range []Options{{}, {ASCII: true}} {
			with := Message{Text: text, Markdown: md, Mentions: &Mentions{Room: lookup}}
			if got, want := CopyText(with, o), CopyText(Message{Text: text, Markdown: md}, o); got != want {
				t.Fatalf("copied %q, without titles %q (title %q)", got, want, title)
			}
		}
	})
}

// C14 (B14): no room style or title in code, a reply quote, the view, or
// the copied text.
func TestRoomTokenNotEverywhere(t *testing.T) {
	men := &Mentions{Room: rooms(opsRooms, nil)}
	for _, text := range []string{"`#ops`", "```\n#ops\n```", "    #ops"} {
		m := Message{Text: text, Markdown: true, Mentions: men}
		lines := Body(m, Options{Width: 80})
		if got := withAttr(lines, attrRoom); got != nil || strings.Contains(joined(lines), "Operations") {
			t.Errorf("%q: %q, %q", text, got, joined(lines))
		}
	}
	m := Message{Text: "#ops", Markdown: true, Mentions: men, Reply: &Reply{Author: sanitize.Ident("ada"), Text: "#ops"}}
	if quote := Body(m, Options{Width: 80})[0].Text(); !strings.Contains(quote, "ada: #ops") {
		t.Errorf("the reply quote: %q", quote)
	}
	o := Options{Width: 80}
	lines := Body(m, o)
	if strings.Count(joined(lines), "Operations") != 1 {
		t.Errorf("the reply quote: %q", joined(lines))
	}
	for name, lines := range map[string][]Line{"view": View(m, Options{Width: 80, Placeholders: true})} {
		if got := withAttr(lines, attrRoom); got != nil || strings.Contains(joined(lines), "Operations") {
			t.Errorf("%s: %q", name, joined(lines))
		}
	}
	if got := CopyText(m, o); got != "#ops" {
		t.Errorf("copied %q", got)
	}
}

// C16 (B16): the scan is linear in the text, and each distinct ID is looked
// up once per render.
func TestRoomTokenWork(t *testing.T) {
	titles := map[string]string{}
	for i := range 5000 {
		titles["r"+strings.Repeat("x", i%7)+string(rune('a'+i%26))] = "T"
	}
	titles["ops"] = "Operations"
	for _, text := range []string{
		strings.Repeat("#ops #nope ", 2000),
		strings.Repeat("#", 20000),
		strings.Repeat("#.", 10000),
		"#" + strings.Repeat("a.", 10000),
	} {
		n := 0
		m := &Mentions{Room: rooms(titles, &n)}
		c := newMentionCtx(m)
		c.find(text, 0, 0)
		if c.roomSteps > 3*len(text) {
			t.Errorf("%.20q: %d steps for %d bytes", text, c.roomSteps, len(text))
		}
		if n > 2 {
			t.Errorf("%.20q: %d lookups", text, n)
		}
		c.find(text, 0, 0)
		if n > 2 {
			t.Errorf("%.20q: a second scan looks up again: %d", text, n)
		}
	}
}
