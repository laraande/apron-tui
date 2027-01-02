package ui

import (
	"encoding/json/jsontext"
	"fmt"
	"image"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The file card (slice M3.12a, docs/briefs/M3.12a.md).

// upl is an `upload` embed with the members of more.
func upl(title, url string, more map[string]any) map[string]any {
	e := map[string]any{"kind": "upload"}
	if title != "" {
		e["title"] = title
	}
	if url != "" {
		e["url"] = url
	}
	for k, v := range more {
		e[k] = v
	}
	return e
}

func og(m map[string]any) map[string]any { return map[string]any{"og": m} }

// cardRows are the pane's rows of r, trimmed, after its header.
func cardRows(t *testing.T, o Options, w int, r rec) []string {
	t.Helper()
	m := paneShell(o, w, 40, r)
	var out []string
	for l := range strings.SplitSeq(plainScreen(m), "\n") {
		i := strings.Index(l, "▏ ")
		if o.ASCII {
			i = strings.Index(l, ": ")
		}
		if i >= 0 {
			out = append(out, strings.TrimRight(l[i:], " "))
		}
	}
	return out
}

func oneCard(t *testing.T, e map[string]any) []string {
	t.Helper()
	return cardRows(t, Options{}, 100, embedRec("", e))
}

func wantRows(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", name, got, want)
	}
}

// N200, C2 (B2): the title is title, else og.title, else file.
func TestN200_CardTitle(t *testing.T) {
	const u = "https://f.example/x"
	for name, tc := range map[string]struct {
		e    map[string]any
		want string
	}{
		"title":         {upl("a.png", u, og(map[string]any{"title": "other"})), "a.png"},
		"og":            {upl("", u, og(map[string]any{"title": "from og"})), "from og"},
		"neither":       {upl("", u, nil), "file"},
		"nothing shown": {upl("\u200b\u2800 ", u, og(map[string]any{"title": "from og"})), "from og"},
		"both hidden":   {upl("\u200b", u, og(map[string]any{"title": "\x1b[1m"})), "file"},
	} {
		wantRows(t, name, oneCard(t, tc.e), "▏ ▤ "+tc.want+"  o: link")
	}
}

// N200, C3 (B3): the type of og.video, else og.audio, else that word;
// never og.image's.
func TestN200_CardType(t *testing.T) {
	const u = "https://f.example/x"
	typ := func(s string) map[string]any { return map[string]any{"type": s} }
	for name, tc := range map[string]struct {
		og   map[string]any
		want string
	}{
		"video":            {map[string]any{"video": typ("video/mp4")}, " · video/mp4"},
		"audio":            {map[string]any{"audio": typ("audio/ogg")}, " · audio/ogg"},
		"both":             {map[string]any{"audio": typ("audio/ogg"), "video": typ("video/mp4")}, " · video/mp4"},
		"video, no type":   {map[string]any{"video": map[string]any{}, "audio": typ("audio/ogg")}, " · video"},
		"audio, no type":   {map[string]any{"audio": map[string]any{"type": "\u200b"}}, " · audio"},
		"only image":       {map[string]any{"image": typ("image/png")}, ""},
		"video not object": {map[string]any{"video": "video/mp4", "audio": typ("audio/ogg")}, " · audio/ogg"},
		"neither":          {map[string]any{}, ""},
		"video null":       {map[string]any{"video": nil}, ""},
	} {
		wantRows(t, name, oneCard(t, upl("x", u, og(tc.og))), "▏ ▤ x"+tc.want+"  o: link")
	}
}

// N200, C4 (B4): a pending file shows uploading… and no hint; the snapshot that
// finishes it shows the hint, and one without the embed shows no card.
func TestN200_CardPending(t *testing.T) {
	withOG := og(map[string]any{"video": map[string]any{"type": "video/mp4"}})
	wantRows(t, "no url", oneCard(t, upl("v", "", nil)), "▏ ▤ v  uploading…")
	wantRows(t, "blank url", oneCard(t, upl("v", " \n\u00a0", nil)), "▏ ▤ v  uploading…")
	wantRows(t, "og already", oneCard(t, upl("v", "", withOG)), "▏ ▤ v · video/mp4  uploading…")

	first := embedRec("", upl("v", "", nil))
	m, _ := copyShell(Options{}, 100, 30, first)
	for _, step := range []struct {
		embeds []map[string]any
		want   string
		not    string
	}{
		{[]map[string]any{upl("v", "https://f.example/v", nil)}, "▤ v  o: link", "uploading"},
		{nil, "kept", "▤"},
	} {
		r := embedRec("kept", step.embeds...)
		r.log = r.id + 1
		if step.embeds == nil {
			r.log = r.id + 2
		}
		feed(m, replyView(m, r))
		if s := plainScreen(m); !strings.Contains(s, step.want) || strings.Contains(s, step.not) {
			t.Errorf("want %q, not %q:\n%s", step.want, step.not, s)
		}
	}
}

// C6 (B6): the description is one row, its line breaks and runs of spaces
// as one space; none when missing, blank or the same as the title.
func TestCardDescription(t *testing.T) {
	const u = "https://f.example/x"
	desc := func(title, d string) []string {
		return oneCard(t, upl(title, u, og(map[string]any{"description": d})))
	}
	wantRows(t, "breaks", desc("x", "two\n\nlines   and\tspaces "), "▏ ▤ x  o: link", "▏   two lines and spaces")
	wantRows(t, "blank", desc("x", " \u200b\n"), "▏ ▤ x  o: link")
	wantRows(t, "same", desc("x", " x\n"), "▏ ▤ x  o: link")
	wantRows(t, "same as og.title", oneCard(t, upl("", u, og(map[string]any{"title": "y", "description": "y"}))), "▏ ▤ y  o: link")
	wantRows(t, "the fallback", desc("", "file"), "▏ ▤ file  o: link")
	// Prose, not a name: joined emoji and ZWNJ stay whole, as in the text.
	joined := "by \U0001f469\u200d\U0001f4bb \u2764\ufe0f \u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645"
	if c := (embed{kind: "upload", desc: joined}).card(); c.Desc.String() != joined {
		t.Errorf("joiners: %q", c.Desc)
	}
	// What draws nothing is no text: it fills no row and keeps no gap (B6).
	for name, c := range map[string]struct{ sent, want string }{
		"padded with U+2800":        {strings.Repeat("\u2800", 100) + "text", "text"},
		"U+2800 between lines":      {"line one\n\u2800\n\u2800\nline two", "line one line two"},
		"U+200B between lines":      {"line one\n\u200b\n\u200b\nline two", "line one line two"},
		"leading U+200B":            {strings.Repeat("\u200b", 40000) + "text", "text"},
		"leading U+200C":            {strings.Repeat("\u200c", 40000) + "text", "text"},
		"leading Hangul fillers":    {strings.Repeat("\u3164", 100) + "text", "text"},
		"a run of U+200D in a word": {"a" + strings.Repeat("\u200d", 40000) + "b", "a" + strings.Repeat("\u200d", 8) + "b"},
		"a flag's tags":             {"\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f", "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f"},
		"only what draws nothing":   {"\u2800\u200b \u3164\u200d\n\u2800", ""},
	} {
		if got := (embed{kind: "upload", desc: c.sent}).card(); got.Desc.String() != c.want {
			t.Errorf("%s: %.200q, want %q", name, got.Desc, c.want)
		}
	}
	wantRows(t, "padded", desc("x", strings.Repeat("\u2800", 100)+"text"), "▏ ▤ x  o: link", "▏   text")
	long := strings.Repeat("a", 90)
	if got := desc(long, long); len(got) != 1 {
		t.Errorf("long same as title: %q", got)
	}
	if got := cardRows(t, Options{}, 44, embedRec("", upl("x", u, og(map[string]any{"description": strings.Repeat("word ", 40)})))); len(got) != 2 || !strings.HasSuffix(got[1], "…") {
		t.Errorf("not cut to one row: %q", got)
	}
	m := paneShell(Options{}, 100, 30, embedRec("", upl("x", u, og(map[string]any{"description": "dimmed"}))))
	if row := screenRowStyled(m, "dimmed"); !strings.Contains(row, "\x1b[2mdimmed") {
		t.Errorf("not dim: %q", row)
	}
}

// C7 (B7): cards and labels keep the embeds' order, after the text; an
// edited message with a file shows no (edited), with other embeds only it
// does (M4.6a, B10): at the end of a card's last row where it fits, else on
// a row of its own.
func TestCardOrderAndEdited(t *testing.T) {
	r := embedRec("the text",
		upl("one", "https://f.example/1", nil),
		map[string]any{"kind": "image", "title": "pic"},
		map[string]any{"kind": "append"},
		upl("two", "", nil))
	r.log = r.id + 1
	wantRows(t, "mixed", cardRows(t, Options{}, 100, r),
		"▏ the text", "▏ ▤ one  o: link", "▏ ▤ pic  image", "▏ [append]", "▏ ▤ two  uploading…")
	wantRows(t, "blank text", cardRows(t, Options{}, 100, embedRec(" \n", map[string]any{"kind": "image", "title": "pic"},
		map[string]any{"kind": "append"})), "▏ ▤ pic  image", "▏ [append]")
	other := embedRec("the text", map[string]any{"kind": "image", "title": "pic"})
	other.log = other.id + 1
	wantRows(t, "after a card", cardRows(t, Options{}, 100, other), "▏ the text", "▏ ▤ pic  image (edited)")
	full := strings.Repeat("d", 200)
	long := embedRec("the text", map[string]any{"kind": "image", "title": "pic", "og": map[string]any{"site_name": full}})
	long.log = long.id + 1
	rows := cardRows(t, Options{}, 100, long)
	if len(rows) != 4 || rows[3] != "▏ (edited)" {
		t.Errorf("where it does not fit: %q", rows)
	}

	// N29: a repeated kind takes its last value, for the card and for
	// (edited) alike, whatever the type of the first.
	odd := proto.Message{MessageID: "100", LogID: "200", Body: &proto.Body{Text: proto.Some("the text"), Embeds: proto.Some([]jsontext.Value{
		jsontext.Value(`{"kind":1,"kind":"upload","title":"odd"}`)})}}
	if _, cards := embedRows(odd.Body); len(cards) != 1 || client.Edited(odd) {
		t.Errorf("a repeated kind: %d cards, edited %v", len(cards), client.Edited(odd))
	}
}

// B7 (DESIGN §8.10): a file with no text, or white space only, starts with
// its card.
func TestCardBlankText(t *testing.T) {
	for _, text := range []string{"", " ", "\n", " \n\t\n"} {
		wantRows(t, fmt.Sprintf("%q", text), cardRows(t, Options{}, 100, embedRec(text, upl("x", "https://f.example/x", nil))), "▏ ▤ x  o: link")
	}
}

// N170, C8 (B8): card rows count towards the fold, and the marker counts them.
func TestN170_CardFolds(t *testing.T) {
	r := embedRec(strings.TrimSuffix(strings.Repeat("line\n", 29), "\n"),
		upl("x", "https://f.example/x", og(map[string]any{"description": "about"})))
	m := paneShell(Options{}, 100, 80, r)
	if s := plainScreen(m); !strings.Contains(s, "… 21 more lines · Enter") || strings.Contains(s, "▤") || strings.Contains(s, "about") {
		t.Errorf("29 lines and a card of two rows:\n%s", s)
	}
	keys(m, "esc", "enter", "1")
	if s := plainScreen(m); !strings.Contains(s, "▤ x") || !strings.Contains(s, "about") {
		t.Errorf("unfolded:\n%s", s)
	}
}

// C9 (B9): a tap on a card's row, its hint included, selects the message
// and opens nothing.
func TestCardTap(t *testing.T) {
	b := &browser{}
	for _, at := range []string{"▤", "o: link"} {
		m, _ := copyShell(Options{Browser: b.option()}, 100, 30, embedRec("", upl("a.png", "https://f.example/a", nil)))
		x, y := -1, -1
		for i, l := range strings.Split(plainScreen(m), "\n") {
			if before, _, ok := strings.Cut(l, at); ok {
				x, y = ansi.StringWidth(before), i
			}
		}
		if y < 0 {
			t.Fatalf("no %q:\n%s", at, plainScreen(m))
		}
		silent(t, feed(m, tapAt(x, y)...))
		if m.top() != modeSelection || m.links != nil || len(b.got) != 0 || m.selItem() == nil {
			t.Errorf("%q: mode %v, opened %q:\n%s", at, m.top(), b.got, plainScreen(m))
		}
	}
}

// C10 (B10): the v view shows a long title and description whole, without
// the hint, keeps uploading…, and cuts a description over 1024 cells.
func TestCardViewOverlay(t *testing.T) {
	title := "a very long name of a shared file that wraps here"
	desc := strings.Repeat("word ", 60) + "END"
	m, _ := copyShell(Options{}, 44, 60, embedRec("", upl(title, "https://f.example/a", og(map[string]any{"description": desc})),
		upl("late", "", nil), upl("big", "u", og(map[string]any{"description": strings.Repeat("y", 1100) + "END"}))))
	keys(m, "up", "v")
	s := strings.Join(strings.Fields(plainScreen(m)), " ")
	for _, want := range []string{title, "END ▤ late uploading…", "▤ big"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, plainScreen(m))
		}
	}
	if strings.Contains(s, "o: link") || strings.Count(s, "END") != 1 {
		t.Errorf("a hint, or the long description not cut:\n%s", plainScreen(m))
	}
}

// C11 (B11): one-line places keep the label, and y copies the text alone.
func TestCardOneLinePlaces(t *testing.T) {
	msg := proto.Message{From: &proto.User{UserID: "~server"}, Body: &proto.Body{Embeds: proto.Some([]jsontext.Value{
		jsontext.Value(`{"kind":"upload","title":"demo.mp4","url":"https://f.example/d","og":{"title":"other"}}`)})}}
	if got := logNoticeText(msg).String(); got != "~server: [upload: demo.mp4]" {
		t.Errorf("notice: %q", got)
	}
	var a cmdAnswer
	a.add(msg)
	if len(a.lines) != 1 || a.lines[0].String() != "[upload: demo.mp4]" {
		t.Errorf("answer: %q", a.lines)
	}
	m, _ := copyShell(Options{}, 100, 30, embedRec("the words", upl("demo.mp4", "https://f.example/d", nil)))
	keys(m, "up")
	copies(t, keys(m, "y"), "the words")
}

func fileNotice(embeds ...string) serverMsg {
	var raw []jsontext.Value
	for _, e := range embeds {
		raw = append(raw, jsontext.Value(e))
	}
	return serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~server"}, Body: &proto.Body{Embeds: proto.Some(raw)}}}}
}

// C12 (B12): a notice with a file has the card and `o` lists the file; a
// deleted message has none.
func TestCardNoticeAndDeleted(t *testing.T) {
	m, _ := copyShell(Options{}, 100, 30, adaRec)
	feed(m, fileNotice(`{"kind":"upload","title":"n.txt","url":"https://f.example/n"}`))
	if s := plainScreen(m); !strings.Contains(s, "▤ n.txt  o: link") {
		t.Errorf("no card:\n%s", s)
	}
	keys(m, "up", "o")
	if m.links == nil || !slices.Equal(listed(m), []string{"https://f.example/n (n.txt)"}) {
		t.Errorf("o:\n%s", plainScreen(m))
	}
	gone := embedRec("", upl("g", "https://f.example/g", nil))
	gone.log, gone.extra["deleted"] = gone.id+1, true
	if s := plainScreen(paneShell(Options{}, 100, 30, gone)); strings.Contains(s, "▤") {
		t.Errorf("a deleted message's card:\n%s", s)
	}
}

// C13 (B13): the `o` view names a file with only og.title by it, one with
// neither by nothing.
func TestCardLinksName(t *testing.T) {
	m := linksOn(t, Options{}, 100, 30, embedRec("",
		upl("", "https://f.example/a", og(map[string]any{"title": "from og"})),
		upl("", "https://f.example/b", nil),
		upl("\u200b", "https://f.example/c", og(map[string]any{"title": "shown"}))))
	want := []string{"https://f.example/a (from og)", "https://f.example/b", "https://f.example/c (shown)"}
	if got := listed(m); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// C14 (B14): a member of the wrong type counts as missing, and the card is
// drawn from the rest.
func TestCardWrongTypes(t *testing.T) {
	const u = "https://f.example/x"
	for name, tc := range map[string]struct {
		e    map[string]any
		want string
	}{
		"og a string":  {upl("x", u, map[string]any{"og": "no"}), "▤ x  o: link"},
		"og a number":  {upl("x", u, map[string]any{"og": 7}), "▤ x  o: link"},
		"og an array":  {upl("x", u, map[string]any{"og": []any{1}}), "▤ x  o: link"},
		"og.video":     {upl("x", u, og(map[string]any{"video": 3, "audio": map[string]any{"type": "audio/ogg"}})), "▤ x · audio/ogg  o: link"},
		"video.type":   {upl("x", u, og(map[string]any{"video": map[string]any{"type": []any{}}})), "▤ x · video  o: link"},
		"og.title":     {upl("", u, og(map[string]any{"title": 5, "video": map[string]any{"type": "v/x"}})), "▤ file · v/x  o: link"},
		"title":        {upl("", u, map[string]any{"title": 5, "og": map[string]any{"title": "t"}}), "▤ t  o: link"},
		"url":          {upl("x", "", map[string]any{"url": 5}), "▤ x  uploading…"},
		"url an array": {upl("x", "", map[string]any{"url": []any{u}}), "▤ x  uploading…"},
	} {
		wantRows(t, name, oneCard(t, tc.e), "▏ "+tc.want)
	}
}

// C15 (B4): a card has the hint exactly when the `o` view lists its url.
func TestCardHintMatchesLinks(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	pieces := []string{"", " ", "\n", "\u00a0", "\u200b", "\x1b", "\x1b[1m", "\u202e", "https://", "a", ".example", "/x", "%20", "\ufeff", "\t"}
	for i := range 500 {
		var b strings.Builder
		for range r.IntN(5) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		var url any = b.String()
		if i%17 == 0 {
			url = 4
		}
		m, _ := copyShell(Options{}, 100, 30, embedRec("", upl("x", "", map[string]any{"url": url})))
		hint := strings.Contains(plainScreen(m), "o: link")
		if pending := strings.Contains(plainScreen(m), "uploading…"); pending == hint {
			t.Fatalf("url %q: hint %v, uploading %v", url, hint, pending)
		}
		keys(m, "up", "o")
		if listedIt := m.links != nil && len(m.links.list) > 0; listedIt != hint {
			t.Fatalf("url %q: hint %v, listed %v", url, hint, listedIt)
		}
	}
}

// C16 (S-M11): hostile titles, og titles, descriptions and both types, in
// the pane, the v view and a notice, with a marker after the cards.
func TestCardHostile(t *testing.T) {
	h := hostile.All
	typ := map[string]any{"type": h + "TYPE"}
	embeds := []map[string]any{
		upl(h+"ONE", "https://f.example/a", og(map[string]any{"description": h + "DESC", "video": typ})),
		upl("", "", og(map[string]any{"title": h + "TWO", "audio": typ})),
		upl("MARKER", "https://f.example/m", nil),
	}
	// The same as a notice.
	j := hostile.JSON(h)
	notice := fileNotice(
		`{"kind":"upload","url":"https://f.example/a","title":"`+j+`ONE","og":{"description":"`+j+`DESC","video":{"type":"`+j+`TYPE"}}}`,
		`{"kind":"upload","og":{"title":"`+j+`TWO","audio":{"type":"`+j+`TYPE"}}}`,
		`{"kind":"upload","title":"MARKER","url":"https://f.example/m"}`)
	for _, o := range []Options{{}, {ASCII: true, NoColor: true}} {
		allowed := map[string]bool{}
		allow := func(m *Shell) {
			for s := range hostile.Styles(m.View().Content) {
				allowed[s] = true
			}
		}
		plain := paneShell(o, 100, 30, embedRec("", upl("x", "u", og(map[string]any{"description": "d", "video": map[string]any{"type": "v"}})), upl("y", "", nil)))
		allow(plain)
		keys(plain, "up")
		allow(plain)
		keys(plain, "v")
		allow(plain)
		plain, _ = copyShell(o, 100, 30, adaRec)
		feed(plain, fileNotice(`{"kind":"upload","title":"x","url":"u","og":{"description":"d","video":{"type":"v"}}}`, `{"kind":"upload","title":"y"}`))
		allow(plain)

		glyph, gutter := "▤ ", "▏ "
		if o.ASCII {
			glyph, gutter = "[file] ", ": "
		}
		check := func(where string, m *Shell) {
			t.Helper()
			out := m.View().Content
			hostile.Check(t, where, out, allowed)
			if where == "view" {
				gutter = ""
			}
			// The cards' rows in order, each with its string's end, and the
			// marker's after them. The status bar has no glyph.
			next := []struct{ lead, text string }{{glyph, "ONE"}, {"  ", "DESC"}, {glyph, "TWO"}, {glyph, "MARKER"}}
			for l := range strings.SplitSeq(ansi.Strip(out), "\n") {
				if len(next) == 0 || !strings.Contains(l, next[0].text) {
					continue
				}
				if !strings.Contains(l, gutter+next[0].lead) {
					t.Errorf("%s: %q does not start with %q", where, l, gutter+next[0].lead)
				}
				if n := next[0].text; (n == "ONE" || n == "TWO") && !strings.Contains(l, "TYPE") {
					t.Errorf("%s: no type in %q", where, l)
				}
				next = next[1:]
			}
			if len(next) != 0 {
				t.Errorf("%s: no row with %q:\n%s", where, next, ansi.Strip(out))
			}
		}
		m := paneShell(o, 100, 30, embedRec("", embeds...))
		check("pane", m)
		m, _ = copyShell(o, 100, 30, adaRec)
		feed(m, notice)
		check("notice", m)
		m = paneShell(o, 100, 30, embedRec("", embeds...))
		keys(m, "up", "v")
		check("view", m)
	}
}

// C17 (B5, B6): a card is at most two rows whatever its strings' size, and
// a second draw of the same snapshot renders none again.
func TestCardWorkBounds(t *testing.T) {
	long := strings.Repeat("long words ", 5000)
	// M4.6a, C20: a card that is no file's too.
	for _, e := range []map[string]any{
		upl(long, "https://f.example/"+long, og(map[string]any{"description": "about " + long, "video": map[string]any{"type": long}})),
		emb(long, long, "https://"+strings.Repeat("h.", 5000)+"example/"+long, og(map[string]any{"site_name": "about " + long})),
	} {
		m := paneShell(Options{}, 100, 30, embedRec("", e))
		plainScreen(m)
		p := m.panes[m.cur]
		if len(p.bodies) != 1 {
			t.Fatalf("%d bodies", len(p.bodies))
		}
		for k, b := range p.bodies {
			if len(b.lines) != 2 {
				t.Errorf("%d rows", len(b.lines))
			}
			first := &b.lines[0]
			plainScreen(m)
			if again := p.bodies[k]; &again.lines[0] != first {
				t.Error("rendered again")
			}
		}
	}
}

// C17 (DESIGN §9.10): the open v view builds the message, and so cleans its
// cards, once per snapshot: not at a draw, a scroll key, another width
// or a change of the reactions, which are drawn all the same.
func TestCardViewWorkBounds(t *testing.T) {
	r := embedRec(strings.TrimSuffix(strings.Repeat("line\n", 40), "\n"),
		upl("one", "https://f.example/1", og(map[string]any{"description": "about one"})))
	m := paneShell(Options{}, 100, 12, r)
	plainScreen(m)
	built := func(name string, want int, do func()) {
		t.Helper()
		before := m.messageBuilds
		do()
		plainScreen(m)
		if got := m.messageBuilds - before; got != want {
			t.Errorf("%s: %d messages built, want %d", name, got, want)
		}
	}
	shows := func(name string, want ...string) {
		t.Helper()
		s := strings.Join(viewText(m), "\n")
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Errorf("%s: no %q:\n%s", name, w, s)
			}
		}
	}
	built("open", 1, func() { viewOn(t, m, r.id) })
	shows("open", "▤ one", "about one")
	built("a second draw", 0, func() {})
	for _, k := range []string{"j", "k", "space", "b", "G", "g"} {
		built(k, 0, func() { keys(m, k) })
	}
	// The pane under the view builds its own body for the new width.
	built("resize", 1, func() { feed(m, tea.WindowSizeMsg{Width: 60, Height: 12}) })
	shows("resize", "▤ one", "about one")

	// The pane under the view keeps its own body: a new snapshot is built
	// for each of the two at most, and for neither at the next draw.
	r.reactions = map[string][]string{"carol": {"👀"}}
	built("a reaction", 0, func() { feed(m, serverMsg{0, viewOf(r)}) })
	shows("a reaction", "👀 carol")
	r2 := embedRec("short", upl("two", "", nil))
	r2.log = r.id + 1
	before := m.messageBuilds
	feed(m, serverMsg{0, viewOf(r2)})
	plainScreen(m)
	if n := m.messageBuilds - before; n < 1 || n > 2 {
		t.Errorf("a new snapshot: %d messages built", n)
	}
	shows("a new snapshot", "▤ two  uploading…")
	built("a draw after it", 0, func() {})

	// Closed and opened on another message, it shows that one.
	other := embedRec("", upl("three", "u", nil))
	other.id, other.log = r.id+1000, 0
	keys(m, "esc")
	feed(m, serverMsg{0, viewOf(r2, other)})
	plainScreen(m)
	keys(m, "G")
	viewOn(t, m, other.id)
	shows("another message", "▤ three")
	keys(m, "esc")
	viewOn(t, m, r.id)
	shows("the first again", "▤ two")
}

// C18: nothing is fetched: a message with files, drawn, selected and opened
// in the v view, starts no request and no browser.
func TestCardFetchesNothing(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	b := &browser{}
	m, _ := copyShell(Options{Browser: b.option()}, 100, 30, embedRec("", upl("a.png", srv.URL+"/a", og(map[string]any{
		"image": map[string]any{"url": srv.URL + "/preview"}, "url": srv.URL, "video": map[string]any{"url": srv.URL + "/v"}}))))
	plainScreen(m)
	for _, k := range []string{"up", "v"} {
		silent(t, keys(m, k))
		plainScreen(m)
	}
	if hits.Load() != 0 || len(b.got) != 0 {
		t.Errorf("%d requests, browser %q", hits.Load(), b.got)
	}
}

// Any embed, as sent: a card's rows stay within the width, and where there
// is room the hint is drawn exactly when `o` lists the address (B4, B14).
func FuzzReadEmbed(f *testing.F) {
	sized := func(w, h string) string {
		return `{"kind":"upload","og":{"image":{"url":"https://f.example/a","width":` + w + `,"height":` + h + `}}}`
	}
	for _, s := range []string{
		`{"kind":"upload","title":"a","url":"https://f.example/a","og":{"title":"t","description":"d","video":{"type":"video/mp4"}}}`,
		`{"kind":"upload","og":{"audio":{},"video":3},"title":7,"url":" "}`,
		`{"kind":"upload","og":[1],"url":"\u001b[m"}`, `{"kind":"image","title":null}`, `[1]`, `"x"`, `null`, `{`,
		`{"kind":"upload","title":"` + hostile.JSON(hostile.All) + `","url":"u","url":""}`,
		sized(`320`, `180`), sized(`1`, `9223372036854775807`), sized(`1.5`, `2`), sized(`3.2e2`, `180.0`),
		sized(`1e400`, `1`), sized(`99999999999999999999`, `9007199254740993.0`), sized(`0`, `-0`), sized(`-3`, `4`),
		sized(`"320"`, `180`), sized(`true`, `[1]`), sized(`{}`, `null`), sized(`1e-9`, `1`),
	} {
		f.Add([]byte(s), 40)
	}
	f.Fuzz(func(t *testing.T, raw []byte, width int) {
		e := readEmbed(raw)
		e.label()
		// M4.3b, B6: a stated size counts whole or not at all.
		if e.size != (image.Point{}) {
			if e.size.X < 1 || e.size.Y < 1 {
				t.Fatalf("size %v", e.size)
			}
			if cols, rows := previewBox(e.size, defaultCell, width%200); cols < 1 || cols > maxPreviewCols || rows < 1 || rows > maxPreviewRows {
				t.Fatalf("size %v: a box of %d by %d", e.size, cols, rows)
			}
		}
		c := e.card()
		if e.kind != "upload" {
			c = e.otherCard()
		}
		o := render.Options{Width: width % 200}
		lines := render.Body(render.Message{Cards: []render.Card{c}}, o)
		if len(lines) < 1 || len(lines) > 2 {
			t.Fatalf("%d rows", len(lines))
		}
		for _, l := range lines {
			if l.Width() > max(o.Width, 8) {
				t.Fatalf("width %d: %q", o.Width, l.Text())
			}
		}
		if e.kind != "upload" {
			return
		}
		listed := len(addressed(&proto.Body{Embeds: proto.Some([]jsontext.Value{raw})})) == 1
		row := render.Body(render.Message{Cards: []render.Card{c}}, render.Options{Width: 200})[0].Text()
		if hint, pending := strings.HasSuffix(row, "  o: link"), strings.HasSuffix(row, "  uploading…"); hint != listed || pending == listed {
			t.Fatalf("listed %v: %q", listed, row)
		}
	})
}
