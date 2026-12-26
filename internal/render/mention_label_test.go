package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// B2 (M3.3a3) beside a link whose label holds an image or an autolink: the
// mention rule reads the drawn text there too. An image in the label is drawn
// `[image: alt] <url>`, so the label is not the URL when its alt is, and an
// autolink's URL or address is part of the label.
func TestMentionBesideLinkLabel(t *testing.T) {
	for _, tc := range []struct {
		text, drawn string
		want        []string
	}{
		// An image whose alt is the link's URL, or its whole destination.
		{"@bob[![https://chat.example](i.png)](https://chat.example)",
			"@bob[image: https://chat.example] <i.png> <https://chat.example>", []string{"@bob"}},
		{"[![https://chat.example](i.png)](https://chat.example)@bob",
			"[image: https://chat.example] <i.png> <https://chat.example>@bob", []string{"@bob"}},
		{"@bob[![https://chat.example]()](https://chat.example)",
			"@bob[image: https://chat.example] <https://chat.example>", []string{"@bob"}},
		{"@bob[![b]()](b)", "@bob[image: b] <b>", []string{"@bob"}},
		{"[![b]()](b)@bob", "[image: b] <b>@bob", []string{"@bob"}},
		// An image beside a text that is the destination.
		{"@bob[a![](i.png)](a)", "@boba[image: ] <i.png> <a>", nil},
		{"[a![](i.png)](a)@bob", "a[image: ] <i.png> <a>@bob", []string{"@bob"}},
		// An autolink in the label: its text runs into the mention.
		{"@bob[<https://chat.example>](https://chat.example)", "@bobhttps://chat.example", nil},
		{"[<https://chat.example>](https://chat.example)@bob", "https://chat.example@bob", nil},
		{"@bob[<https://web.chat.example>](https://chat.example)",
			"@bobhttps://web.chat.example <https://chat.example>", nil},
		{"[<https://web.chat.example>](https://chat.example)@bob",
			"https://web.chat.example <https://chat.example>@bob", []string{"@bob"}},
		{"@bob[<a@b.example>](https://chat.example)", "@boba@b.example <https://chat.example>", nil},
		{"[<a@b.example>](a@b.example)@bob", "a@b.example@bob", nil},
	} {
		m := Message{Text: tc.text, Markdown: true, Mentions: plain("bob")}
		if got := Body(m, Options{Width: 80})[0].Text(); got != "▏ "+tc.drawn {
			t.Errorf("%q: drawn %q, want %q", tc.text, got, "▏ "+tc.drawn)
		}
		styledAs(t, m, attrMention, tc.want...)
	}
}

// What a mention or a room beside such a link draws follows from whether it
// is read as one (docs/DESIGN.md §4.3): with its name or its title where the
// drawn text has it apart, as written where the link's text runs into it.
func TestNamedMentionBesideLinkLabel(t *testing.T) {
	const image, auto = "[![https://a.example](i.png)](https://a.example)", "[<https://a.example>](https://a.example)"
	const drawnImage = "[image: https://a.example] <i.png> <https://a.example>"
	for _, tc := range []struct {
		text, drawn string
		rooms       int // those Links lists
	}{
		{"@u_42" + image, "@u_42 (Bo Peep)" + drawnImage, 0},
		{image + "@u_42", drawnImage + "@u_42 (Bo Peep)", 0},
		{"@u_42" + auto, "@u_42https://a.example", 0},
		{"#r1" + image, "#Ops room" + drawnImage, 1},
		{image + "#r1", drawnImage + "#Ops room", 1},
		{"#r1" + auto, "#r1https://a.example", 0},
	} {
		m := Message{Text: tc.text, Markdown: true, Mentions: &Mentions{
			IDs:  []string{"u_42"},
			Info: func(string) MentionInfo { return MentionInfo{Name: sanitize.Line("Bo Peep")} },
			Room: func(string) (sanitize.Safe, bool) { return sanitize.Line("Ops room"), true },
		}}
		if got := Body(m, Options{Width: 120})[0].Text(); got != "▏ "+tc.drawn {
			t.Errorf("%q: drawn %q, want %q", tc.text, got, "▏ "+tc.drawn)
		}
		rooms := 0
		for _, f := range Links(m) {
			if f.Room != "" {
				rooms++
			}
		}
		if rooms != tc.rooms {
			t.Errorf("%q: Links lists %d rooms, want %d", tc.text, rooms, tc.rooms)
		}
	}
}

// Reading a link's label for its edge does nothing but that: each URL and
// `#room_id` is listed once, in the order drawn, and each ID is asked about
// once, in that order too, with a URL and a room before the link for the
// label to be read ahead of. The list is the one Links takes its entries
// from, before it drops what is there twice.
func TestLinkLabelReadListsNothing(t *testing.T) {
	const before = "https://z.example #r0 "
	for _, tc := range []struct {
		link   string
		listed []string // the link's own, after before's
		asked  []string // with @bob on both sides
	}{
		// The label's URL runs into the first @bob, which is no mention.
		{"[https://x.example #r1 @carol](https://y.example)",
			[]string{"https://x.example", "r1", "https://y.example"}, []string{"carol", "bob"}},
		{"[![https://x.example](i.png) #r1 @carol](https://y.example)",
			[]string{"https://x.example", "i.png", "r1", "https://y.example"}, []string{"bob", "carol"}},
		{"[<https://x.example> #r1 @carol](https://y.example)",
			[]string{"https://x.example", "r1", "https://y.example"}, []string{"carol", "bob"}},
	} {
		for _, text := range []string{before + tc.link, before + "@bob" + tc.link + "@bob"} {
			wantAsked := tc.asked
			if !strings.Contains(text, "@bob") {
				wantAsked = []string{"carol"}
			}
			var asked, rooms, written []string
			m := Message{Text: text, Markdown: true, Mentions: &Mentions{
				IDs:     []string{"bob", "carol"},
				Info:    func(id string) MentionInfo { asked = append(asked, id); return MentionInfo{} },
				Room:    func(id string) (sanitize.Safe, bool) { rooms = append(rooms, id); return sanitize.Safe{}, true },
				Written: &written,
			}}
			Body(m, Options{Width: 80})
			if !slices.Equal(asked, wantAsked) {
				t.Errorf("%q: Info asked for %q, want %q", text, asked, wantAsked)
			}
			if want := []string{"r0", "r1"}; !slices.Equal(rooms, want) || !slices.Equal(written, want) {
				t.Errorf("%q: Room asked for %q, Written %q, want %q for both", text, rooms, written, want)
			}
			var found []Found
			bodyText(m.Text, true, Options{Width: noWrap, links: &found, men: newMentionCtx(m.Mentions)}, nil)
			var listed []string
			for _, f := range found {
				listed = append(listed, f.Room+f.Link.Text().String())
			}
			if want := append([]string{"https://z.example", "r0"}, tc.listed...); !slices.Equal(listed, want) {
				t.Errorf("%q: listed %q, want %q", text, listed, want)
			}
		}
	}
}

// Reading a label leaves what the text before it ends with as it was: a
// combining mark that follows is drawn as before (on its letter at the
// start of a label, on a ◌ after a link).
func TestLinkLabelReadKeepsPrev(t *testing.T) {
	for _, tc := range []struct{ text, drawn string }{
		{"x[\u0301a](u)", "x\u0301a <u>"},
		{"x[a](u)\u0301y", "xa <u>\u25cc\u0301y"},
		{"x[![a](i)](u)\u0301y", "x[image: a] <i> <u>\u25cc\u0301y"},
		{"x[\u0301![a](i)](u)", "x\u0301[image: a] <i> <u>"},
		{"x[<a@b.example>](u)\u0301y", "xa@b.example <u>\u25cc\u0301y"},
	} {
		m := Message{Text: tc.text, Markdown: true, Mentions: plain("bob")}
		if got := Body(m, Options{Width: 80})[0].Text(); got != "▏ "+tc.drawn {
			t.Errorf("%q: drawn %+q, want %+q", tc.text, got, "▏ "+tc.drawn)
		}
	}
}

// F3: hostile data. A label read for its edge reads nothing beside it, so
// links in a row cost in proportion to their number. A text beside the image
// or the autolink in a label is what would look past the link.
func TestLinksInARowOnePass(t *testing.T) {
	for _, unit := range []string{"[a](u)", "[@bob](u)", "[![a](i)](u)", "[<U>](u)", "[b![a](i)](u)", "[b<U>](u)"} {
		unit = strings.ReplaceAll(unit, "U", "https://chat.example")
		const prefix = "@bob "
		n := (MaxMarkdownBytes - len(prefix)) / (2 * len(unit))
		body := func(n int) func() {
			m := Message{Text: prefix + strings.Repeat(unit, n), Markdown: true, Mentions: plain("bob")}
			return func() { Body(m, Options{Width: 80}) }
		}
		small, big := allocated(body(n)), allocated(body(2*n))
		if big > 3*small {
			t.Errorf("%q: %d copies allocate %d bytes, %d copies %d: more than linear", unit, n, small, 2*n, big)
		}
	}
}
