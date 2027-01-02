package ui

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Cards for the embeds that are no file (slice M4.6a,
// docs/briefs/M4.6a.md).

// emb is an embed of kind with the members of more; kind "" for none.
func emb(kind, title, url string, more map[string]any) map[string]any {
	e := upl(title, url, more)
	delete(e, "kind")
	if kind != "" {
		e["kind"] = kind
	}
	return e
}

func jsonOf(t *testing.T, e map[string]any) jsontext.Value {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rawEmbed(t *testing.T, e map[string]any) embed {
	t.Helper()
	return readEmbed(jsonOf(t, e))
}

// C4 (B2): every embed but an `append` is a card, and no label; an `append`
// keeps its label in its place.
func TestOtherCardKinds(t *testing.T) {
	kinds := []string{"iframe", "html", "image", "poll", "terminal", "actions", ""}
	var embeds []map[string]any
	var want []string
	for i, k := range kinds {
		embeds = append(embeds, emb(k, fmt.Sprintf("t%d", i), "", nil))
		name := k
		if k == "" {
			name = "embed"
		}
		want = append(want, fmt.Sprintf("▏ ▤ t%d  %s", i, name))
		if i == 2 {
			embeds = append(embeds, emb("append", "grows", "https://f.example/a", nil))
			want = append(want, "▏ [append: grows]")
		}
	}
	wantRows(t, "kinds", cardRows(t, Options{}, 100, embedRec("", embeds...)), want...)

	// A kind that is a number, and an embed that is no object.
	m, _ := copyShell(Options{}, 100, 30, adaRec)
	feed(m, fileNotice(`{"kind":7,"title":"num"}`, `5`, `"text"`, `null`))
	s := plainScreen(m)
	for _, w := range []string{"▤ num  embed", "▤ embed"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q:\n%s", w, s)
		}
	}
	if strings.Count(s, "▤ embed") != 3 || strings.Contains(s, "[") {
		t.Errorf("not a card each:\n%s", s)
	}
}

// C5 (B3): the title is title, else og.title, else the kind's name, the
// first that shows something; it and the name are cut at 64 cells. N200:
// title wins over og.title, for every kind.
func TestN200_OtherCardTitle(t *testing.T) {
	blank := "\u200b \x1b[1m"
	long := strings.Repeat("x", 80)
	for name, tc := range map[string]struct {
		kind, title, og, want string
	}{
		"title":        {"poll", "A", "B", "A"},
		"og.title":     {"poll", "", "B", "B"},
		"kind":         {"poll", "", "", "poll"},
		"blank title":  {"poll", blank, "B", "B"},
		"blank both":   {"poll", blank, blank, "poll"},
		"no kind":      {"", "", "", "embed"},
		"blank kind":   {blank, "", "", "embed"},
		"long title":   {"poll", long, "", strings.Repeat("x", 63) + "…"},
		"long kind":    {long, "", "", strings.Repeat("x", 63) + "…"},
		"kind no word": {"chat.example", "", "", "embed"},
		"terminal og":  {"terminal", "", "Shell", "Shell"},
		"actions none": {"actions", "", "", "actions"},
	} {
		e := emb(tc.kind, tc.title, "", og(map[string]any{"title": tc.og}))
		if got := rawEmbed(t, e).otherCard().Title.String(); got != tc.want {
			t.Errorf("%s: title %q, want %q", name, got, tc.want)
		}
	}
	if got := rawEmbed(t, emb(long, "t", "", nil)).otherCard().Kind; got.Width() != 64 {
		t.Errorf("a long kind: %d cells", got.Width())
	}
}

// C7 (B5): the kind's name is there or not.
func TestOtherCardKindName(t *testing.T) {
	blank := "\u200b"
	for _, kind := range []string{"poll", "terminal", "actions"} {
		plain := kind != "poll"
		for name, tc := range map[string]struct {
			title string
			og    map[string]any
			shown bool
		}{
			"no og":            {"T", nil, true},
			"og.title":         {"T", map[string]any{"title": "x"}, plain},
			"og.description":   {"T", map[string]any{"description": "x"}, plain},
			"blank og.title":   {"T", map[string]any{"title": blank}, true},
			"blank og.desc":    {"T", map[string]any{"description": blank}, true},
			"og.site_name":     {"T", map[string]any{"site_name": "x"}, true},
			"title is kind":    {kind, nil, false},
			"og.title is kind": {"", map[string]any{"title": kind}, false},
		} {
			c := rawEmbed(t, emb(kind, tc.title, "", og(tc.og))).otherCard()
			if got := c.Kind.String() == kind; got != tc.shown || c.Kind.String() != "" && c.Kind.String() != kind {
				t.Errorf("%s, %s: kind %q, want shown %v", kind, name, c.Kind.String(), tc.shown)
			}
		}
	}
}

// C8 (B6): the host.
func TestOtherCardHost(t *testing.T) {
	for name, tc := range map[string]struct {
		url, want string
		link      bool
	}{
		"https":        {"https://status.chat.example/a", "status.chat.example", true},
		"http":         {"http://h.example", "h.example", true},
		"port":         {"https://h.example:8443/x", "h.example:8443", true},
		"look-alike":   {"https://ex\u0430mple.com/", "xn--exmple-4nf.com", true},
		"user before":  {"https://chat.example:pw@evil.example/", "evil.example", true},
		"unreadable":   {"https://a b.example/", "", true},
		"relative":     {"/path/x", "", true},
		"other scheme": {"ftp://h.example/x", "", true},
		"mailto":       {"mailto:a@h.example", "", true},
		"blank":        {"  ", "", false},
		"none":         {"", "", false},
	} {
		c := rawEmbed(t, emb("poll", "T", tc.url, nil)).otherCard()
		if c.Host.String() != tc.want || c.Link != tc.link {
			t.Errorf("%s: host %q link %v, want %q %v", name, c.Host.String(), c.Link, tc.want, tc.link)
		}
		for _, kind := range []string{"terminal", "actions"} {
			c := rawEmbed(t, emb(kind, "T", tc.url, nil)).otherCard()
			if c.Host.String() != "" || c.Link != tc.link {
				t.Errorf("%s, %s: host %q link %v", name, kind, c.Host.String(), c.Link)
			}
		}
	}
}

// C10 (B8, B12): with room for the whole row, `o: link` is on a card exactly
// where `o` lists its address, and no card but a file's says uploading.
func TestOtherCardHintWhereListed(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	kinds := []string{"iframe", "poll", "terminal", "actions", "", "upload", "x"}
	urls := []string{"", " ", "https://h.example/a", "u", "\x1b[m", "\u00a0", "ftp://x", "https://u@h.example"}
	words := []string{"", "t", "\u200b", "a b"}
	for range 500 {
		e := emb(kinds[r.IntN(len(kinds))], words[r.IntN(4)], urls[r.IntN(len(urls))],
			og(map[string]any{"title": words[r.IntN(4)], "description": words[r.IntN(4)]}))
		raw := jsonOf(t, e)
		got := readEmbed(raw)
		_, cards := embedRows(&proto.Body{Embeds: proto.Some([]jsontext.Value{raw})})
		if len(cards) != 1 {
			t.Fatalf("%s: %d cards", raw, len(cards))
		}
		row := render.Body(render.Message{Cards: cards}, render.Options{Width: 200})[0].Text()
		listed := len(addressed(&proto.Body{Embeds: proto.Some([]jsontext.Value{raw})})) == 1
		if hint := strings.HasSuffix(row, "  o: link"); hint != listed {
			t.Fatalf("%s: listed %v, row %q", raw, listed, row)
		}
		if got.kind != "upload" && strings.Contains(row, "uploading") {
			t.Fatalf("%s: row %q", raw, row)
		}
	}
}

// C11 (B9): the second row.
func TestOtherCardSecondRow(t *testing.T) {
	blank := "\u200b "
	for name, tc := range map[string]struct {
		og   map[string]any
		want string // the second row, "" for none
	}{
		"description":      {map[string]any{"description": "D", "site_name": "S"}, "▏   D"},
		"site_name":        {map[string]any{"site_name": "S"}, "▏   S"},
		"blank desc":       {map[string]any{"description": blank, "site_name": "S"}, "▏   S"},
		"neither":          {map[string]any{"description": blank, "site_name": blank}, ""},
		"desc is title":    {map[string]any{"description": "T", "site_name": "S"}, "▏   S"},
		"both the title":   {map[string]any{"description": "T", "site_name": "T"}, ""},
		"not text":         {map[string]any{"description": 3, "site_name": []any{}}, ""},
		"markup as itself": {map[string]any{"description": "**a**"}, "▏   **a**"},
	} {
		got := oneCard(t, emb("poll", "T", "", og(tc.og)))
		if tc.want == "" && len(got) != 1 || tc.want != "" && (len(got) != 2 || got[1] != tc.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	// A file's card has no og.site_name.
	wantRows(t, "a file", oneCard(t, upl("T", "https://f.example/x", og(map[string]any{"site_name": "S"}))), "▏ ▤ T  o: link")
}

// N209, C28 (B3): a kind is named only where it is a plain word, so that none
// reads as the host the card reads from the address; `terminal` and `actions`
// show no host on any server.
func TestN209_OtherCardKindAndHost(t *testing.T) {
	for _, tc := range []struct{ kind, url, want string }{
		{"chat.example", "https://evil.example/", "▏ ▤ T  embed  evil.example  o: link"},
		{"chat.example", "chat.example/x", "▏ ▤ T  embed  o: link"},
		{"a:1", "", "▏ ▤ T  embed"},
		{"two words", "", "▏ ▤ T  embed"},
		{"p\u043ell", "", "▏ ▤ T  embed"}, // a Cyrillic o
		{"poll\u200b", "", "▏ ▤ T  embed"},
		{"x-poll_2", "", "▏ ▤ T  x-poll_2"},
		{"terminal", "https://evil.example/", "▏ ▤ T  terminal  o: link"},
		{"actions", "https://evil.example/", "▏ ▤ T  actions  o: link"},
	} {
		wantRows(t, tc.kind, oneCard(t, emb(tc.kind, "T", tc.url, nil)), tc.want)
	}
	// As the title too, and a title `embed` is not repeated.
	wantRows(t, "a host as the title", oneCard(t, emb("chat.example", "", "https://evil.example/", nil)), "▏ ▤ embed  evil.example  o: link")
	// The one-line labels keep the kind as sent (B14).
	if got := rawEmbed(t, emb("chat.example", "T", "", nil)).label().String(); got != "chat.example: T" {
		t.Errorf("label %q", got)
	}
	// What og holds but for its title, description and site's name is not shown.
	media := og(map[string]any{"image": map[string]any{"url": "https://h.example/p", "alt": "ALT"}, "video": map[string]any{"type": "video/mp4"}})
	wantRows(t, "og media", oneCard(t, emb("poll", "", "", media)), "▏ ▤ poll")
}

// N210: a `terminal` that waits for its writer, and one that ended with its
// output kept, are the same card, with no word on their state.
func TestN210_TerminalCardSaysNoState(t *testing.T) {
	for name, more := range map[string]map[string]any{"waiting": nil, "ended": {"output": "ok\r\n"}} {
		wantRows(t, name, oneCard(t, emb("terminal", "make test", "", more)), "▏ ▤ make test  terminal")
	}
}

// N170, C13 (B10): a card's rows count towards the fold and hide under it.
func TestN170_OtherCardFolds(t *testing.T) {
	r := embedRec(strings.TrimSuffix(strings.Repeat("line\n", 29), "\n"),
		emb("poll", "x", "https://f.example/x", og(map[string]any{"description": "about"})))
	m := paneShell(Options{}, 100, 80, r)
	if s := plainScreen(m); !strings.Contains(s, "… 21 more lines · Enter") || strings.Contains(s, "▤") || strings.Contains(s, "about") {
		t.Errorf("29 lines and a card of two rows:\n%s", s)
	}
	keys(m, "esc", "enter", "1")
	if s := plainScreen(m); !strings.Contains(s, "▤ x") || !strings.Contains(s, "about") {
		t.Errorf("unfolded:\n%s", s)
	}
}

// C14 (B11): the text view shows the card whole, without the hint.
func TestOtherCardView(t *testing.T) {
	title := "a very long title of an embed that wraps"
	host := "a-long-host-name.status.chat.example:8443"
	for _, w := range []int{100, 20} {
		m := paneShell(Options{}, 100, 30, embedRec("", emb("poll", title, "https://"+host+"/x", nil)))
		keys(m, "up", "v")
		m.width = w
		got := strings.Join(viewText(m), "")
		plain := strings.ReplaceAll(got, " ", "")
		for _, want := range []string{title, host, "poll"} {
			if !strings.Contains(plain, strings.ReplaceAll(want, " ", "")) {
				t.Errorf("width %d: no %q in %q", w, want, viewText(m))
			}
		}
		if strings.Contains(got, "o: link") || strings.Contains(got, "…") {
			t.Errorf("width %d: %q", w, viewText(m))
		}
	}
}

// ownPieces are what the cards of TestOtherCardStandInBlanks draw after the
// title, or on a row of their own, the host whole or cut.
var ownPieces = regexp.MustCompile(`(  poll)?(  (evil\.example|…[a-z.]+))?(  o: link)?$`)

// C29 (B4): in a terminal without Unicode mode 2027, the blank that pads a
// stand-in makes no two blanks with the title's own, so no
// stand-in puts a part of a title where a host stands; each row is as wide as
// the layout made it.
func TestOtherCardStandInBlanks(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	words := []string{"\U0001F1FA", "\U0001F1FA\U0001F1F8", "\u0915\u0903", "\u0928\u093f", "\u2764\ufe0f", "1\ufe0f\u20e3",
		"\U0001F468\u200d\U0001F469\u200d\U0001F467", "日本", "\u1100\u1161", "a", "bank.example", " ", " ", " "}
	doubled := 0
	for i := range 5000 {
		var b strings.Builder
		for range 1 + r.IntN(9) {
			b.WriteString(words[r.IntN(len(words))])
		}
		sent := rawEmbed(t, emb("poll", b.String()+"z", "https://evil.example/", nil)).otherCard()
		c := sent
		c.Title = standInTitle(c.Title)
		if strings.Contains(sanitize.StandIns(sent.Title, wcAlike).String(), "  ") {
			doubled++
		}
		msg := render.Message{Cards: []render.Card{c}}
		o := render.Options{Width: 20 + i%80}
		for where, rows := range map[string][]render.Line{"pane": render.Body(msg, o), "view": render.View(msg, o)} {
			for _, rl := range rows {
				l := fromRender(rl, false, nil)
				got := ansi.Strip(l.styled(false, false))
				if w := ansi.StringWidthWc(got); w != l.width() {
					t.Fatalf("%s: %+q drawn %d cells wide, laid out %d: %+q", where, b.String(), w, l.width(), got)
				}
				title := strings.TrimPrefix(strings.TrimPrefix(got, "▏ "), "▤ ")
				if strings.HasPrefix(title, "    ") {
					title = title[2:] // the kind's name and the host on their own row (B11)
				}
				if strings.Contains(ownPieces.ReplaceAllString(title, ""), "  ") {
					t.Fatalf("%s at %d: %+q drawn with two blanks: %+q", where, o.Width, b.String(), got)
				}
			}
		}
	}
	if doubled < 200 {
		t.Errorf("only %d titles had a stand-in padded before a blank", doubled)
	}
}

// C14 (B11): in the text view no row of a description or a site's name starts
// further in than its 2 cells, whatever in it draws nothing and wherever it
// wraps, with Unicode mode 2027 and without: so none stands where the host does.
func TestOtherCardViewSecondRowIndent(t *testing.T) {
	blanks := []string{" ", "\u3000", "\u2800", "\u115f", "\u1160", "\u3164", "\uffa0", "\u2065", "\ufff0", "\u200b", "\u034f",
		"\u0301", "\u0903", "\u093f", "\ufe0f", "\U0001D159", "\U00013441", "\U00013442"}
	drawsNothing := func(r rune) bool { return slices.Contains(blanks[:11], string(r)) || r >= 0x13441 && r <= 0x1d159 }
	atBreak := 0
	for _, b := range blanks {
		for _, fill := range []string{b + b, b + b + b + b, " " + b + " " + b, " " + b + b} {
			for n := range 30 {
				s := strings.Repeat("a", n) + fill + "bank.example"
				for _, member := range []string{"description", "site_name"} {
					c := rawEmbed(t, emb("poll", "Sign in to your account now", "https://a b.evil.example/", og(map[string]any{member: s}))).otherCard()
					if c.Host.String() != "" {
						t.Fatalf("a host: %q", c.Host)
					}
					rows := render.View(render.Message{Cards: []render.Card{c}}, render.Options{Width: 20})
					second := false
					for _, rl := range rows {
						second = second || strings.HasPrefix(rl.Text(), "  ") && !strings.HasPrefix(rl.Text(), "    poll")
						if !second {
							continue
						}
						for _, grapheme := range []bool{false, true} {
							got := ansi.Strip(fromRender(rl, false, nil).styled(false, grapheme))
							rest, ok := strings.CutPrefix(got, "  ")
							if !ok || rest == "" || drawsNothing([]rune(rest)[0]) {
								t.Fatalf("%s %+q, mode %v: row %+q", member, s, grapheme, got)
							}
							if strings.HasPrefix(rest, "bank") {
								atBreak++
							}
						}
					}
					if !second {
						t.Fatalf("%s %+q: no second row", member, s)
					}
				}
			}
		}
	}
	if atBreak < 1000 {
		t.Errorf("only %d rows started after a break", atBreak)
	}
}

// C29 (B4): the pane and the text view draw a card's title so until the
// terminal reports the mode, and as sent from then on.
func TestOtherCardTitleByMode(t *testing.T) {
	title := "Bank \U0001F1FA bank.example"
	rec := embedRec("", emb("poll", title, "https://evil.example/", nil))
	mode := tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}
	for name, open := range map[string][]string{"pane": nil, "view": {"up", "v"}} {
		m := paneShell(Options{}, 100, 30, rec)
		keys(m, open...)
		has(t, name+" without the mode", m, "▤ Bank U bank.example  poll  evil.example")
		feed(m, mode)
		has(t, name+" with the mode", m, "▤ "+title+"  poll  evil.example")
	}
	// Other text keeps its stand-ins as they were.
	m := paneShell(Options{}, 100, 30, embedRec(title, upl(title, "https://f.example/a", nil)))
	has(t, "the text", m, "▏ Bank U  bank.example")
	has(t, "a file", m, "▤ Bank U  bank.example")
}

// C15 (B12): `o` lists the addresses of other kinds among the files', with
// names; one the text has once; an `append`'s not; a message with such a card
// alone offers its links in the menu.
func TestLinksOtherEmbeds(t *testing.T) {
	m := linksOn(t, Options{}, 100, 30, embedRec("https://same.example/",
		emb("iframe", "Deploys", "https://status.example/", nil),
		emb("poll", "", "https://vote.example/", og(map[string]any{"title": "Lunch"})),
		file("a.txt", "https://f.example/a"),
		emb("poll", "Same", "https://same.example/", nil),
		emb("append", "grows", "https://secret.example/", nil),
		emb("terminal", "", "https://t.example/", nil),
		emb("actions", "", "https://act.example/", nil)))
	want := []string{"https://same.example/ (Same)", "https://status.example/ (Deploys)", "https://vote.example/ (Lunch)",
		"https://f.example/a (a.txt)", "https://t.example/", "https://act.example/"}
	if got := listed(m); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	// The menu of a message with one such card alone.
	m, _ = copyShell(Options{}, 100, 30, embedRec("", emb("iframe", "Deploys", "https://status.example/", nil)))
	keys(m, "up", "enter")
	if s := plainScreen(m); !strings.Contains(s, "Open link") {
		t.Errorf("no row for links:\n%s", s)
	}
}

// actionsCommands is an `actions` embed with commands (spec C.3).
const actionsCommands = `{"kind":"actions","title":"Pick one","url":"https://a.example/",` +
	`"commands":[{"label":"JOINLABEL","command":"/join #secretroom"},{"label":"OTHERLABEL","command":"/kick bob"}]}`

// C16 (B13): an `actions` embed is a card only: no label or command of it is
// shown, and nothing is sent.
func TestOtherCardActionsSendNothing(t *testing.T) {
	body := jsontext.Value(actionsCommands)
	var e map[string]any
	if err := proto.Unmarshal(body, &e); err != nil {
		t.Fatal(err)
	}
	m, s := copyShell(Options{}, 100, 30, embedRec("", e))
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"},
		Body: &proto.Body{Embeds: proto.Some([]jsontext.Value{body})}}}})
	check := func(step string) {
		t.Helper()
		screen := ansi.Strip(m.View().Content)
		for _, not := range []string{"JOINLABEL", "OTHERLABEL", "secretroom", "/kick"} {
			if strings.Contains(screen, not) {
				t.Errorf("%s: %q shown:\n%s", step, not, screen)
			}
		}
		if len(s.posts)+len(s.cmds) != 0 {
			t.Errorf("%s: sent %v %v", step, s.posts, s.cmds)
		}
	}
	check("drawn")
	for _, sel := range [][]string{{"up"}, {"up", "k"}} {
		keys(m, sel...)
		check("selected")
		for _, k := range []string{"enter", "o", "v", "p", "y"} {
			keys(m, k)
			check(k)
			keys(m, "esc")
			if !m.selecting() {
				keys(m, sel...)
			}
		}
		for nth, where := range []string{"the message", "the notice"} {
			keys(m, "esc", "esc") // no row selected, which a tap would open
			x, y := cellOf(t, m, "▤ Pick one", nth)
			feed(m, tapAt(x, y)...)
			check("a tap in " + where)
			if it := m.selItem(); it == nil || it.notice != (nth == 1) {
				t.Errorf("a tap in %s did not select it", where)
			}
		}
		keys(m, "esc", "esc")
	}
}

// C17 (B14): the one-line places keep their labels.
func TestOtherCardOneLinePlaces(t *testing.T) {
	msg := proto.Message{From: &proto.User{UserID: "~server"}, Body: &proto.Body{Embeds: proto.Some([]jsontext.Value{
		jsontext.Value(`{"kind":"iframe","title":"Deploys","url":"https://h.example/"}`),
		jsontext.Value(`{"kind":"poll"}`)})}}
	if got := logNoticeText(msg).String(); got != "~server: [iframe: Deploys] [poll]" {
		t.Errorf("the status bar and log: %q", got)
	}
	var a cmdAnswer
	a.add(msg)
	if got := fmt.Sprint(a.lines); !strings.Contains(got, "[iframe: Deploys] [poll]") {
		t.Errorf("a command's answer: %s", got)
	}
	if got := embedLabels(msg.Body); len(got) != 2 || got[0].String() != "iframe: Deploys" {
		t.Errorf("a link's quote: %v", got)
	}
}

// C18 (B15): with other cards before and between files, what is about a file
// stays with it.
func TestOtherCardBesideFiles(t *testing.T) {
	poll := func(n string) map[string]any { return emb("poll", n, "https://vote.example/"+n, nil) }
	rec1 := picRec(1, "x", poll("before"), pics("a")[0], poll("between"), pics("b")[0], poll("after"))
	m, _ := picShell(Options{}, 100, 60, rec1, picRec(2, "last"))
	s := plainScreen(m)
	for _, w := range []string{"▤ a  p: preview · o: link", "▤ b  p: preview · o: link", "▤ before  poll  vote.example  o: link"} {
		if !strings.Contains(s, w) {
			t.Fatalf("no %q:\n%s", w, s)
		}
	}
	// A tap on a card of another embed selects.
	x, y := cellOf(t, m, "▤ between", 0)
	feed(m, tapAt(x, y)...)
	if !m.selecting() || len(m.previews) != 0 || m.selItem() == nil {
		t.Errorf("a tap on another card: mode %v, %d open", m.top(), len(m.previews))
	}
	// A tap on the hint opens the files'.
	tapWords(t, m, "p: preview")
	for m.previewAsks[0] != nil {
		picAnswer(t, m, pictureSize)
	}
	rows := screenRows(m)
	at := func(s string) int {
		return slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, s) })
	}
	a, between, b, after := at("▤ a  "), at("▤ between"), at("▤ b  "), at("▤ after")
	if a < 0 || between-a < 3 || b != between+1 || after-b < 3 {
		t.Errorf("the previews stand at a %d, between %d, b %d, after %d:\n%s", a, between, b, after, plainScreen(m))
	}
	// The name over each picture is its own.
	keys(m, "v")
	has(t, "first", m, "a · 1 of 2")
	keys(m, "tab")
	has(t, "second", m, "b · 2 of 2")
	keys(m, "esc")
	// A file's card under a fold is hidden with its preview, and p unfolds.
	long := picRec(1, strings.TrimSuffix(strings.Repeat("line\n\n", 16), "\n\n"), poll("before"), pics("a")[0])
	m, _ = picShell(Options{}, 100, 60, long)
	hasNot(t, "folded", m, "▤ a", "p: preview")
	keys(m, "up", "p")
	has(t, "unfolded", m, "▤ a  p: close", "▤ before")
}

// C19 (S-M11): hostile text in every string of a card draws clean, with the
// card after it.
func TestOtherCardHostile(t *testing.T) {
	h := hostile.All
	j := hostile.JSON(h)
	embeds := []map[string]any{
		emb(h+"KIND", h+"ONE", "https://f.example/"+h, og(map[string]any{"description": h + "DESC"})),
		emb("poll", "", h, og(map[string]any{"title": h + "TWO", "site_name": h + "SITE"})),
		// No og: the kind, no plain word, is `embed` after the title, then as
		// the title.
		emb(h+"KIND", "THREE", "", nil),
		emb(h+"ALONE", "", "", nil),
		emb("poll", "MARKER", "https://f.example/m", nil),
	}
	notice := fileNotice(
		`{"kind":"`+j+`KIND","title":"`+j+`ONE","url":"https://f.example/`+j+`","og":{"description":"`+j+`DESC"}}`,
		`{"kind":"poll","url":"`+j+`","og":{"title":"`+j+`TWO","site_name":"`+j+`SITE"}}`,
		`{"kind":"`+j+`KIND","title":"THREE"}`, `{"kind":"`+j+`ALONE"}`,
		`{"kind":"poll","title":"MARKER","url":"https://f.example/m"}`)
	plainRec := func() rec {
		return embedRec("", emb("k", "x", "https://f.example/", og(map[string]any{"description": "d"})), emb("poll", "y", "", nil))
	}
	for _, o := range []Options{{}, {ASCII: true, NoColor: true}} {
		allowed := map[string]bool{}
		allow := func(m *Shell) {
			for s := range hostile.Styles(m.View().Content) {
				allowed[s] = true
			}
		}
		plain := paneShell(o, 100, 30, plainRec())
		allow(plain)
		keys(plain, "up")
		allow(plain)
		keys(plain, "v")
		allow(plain)
		plain, _ = copyShell(o, 100, 30, adaRec)
		feed(plain, fileNotice(`{"kind":"k","title":"x","url":"u","og":{"description":"d"}}`, `{"kind":"poll","title":"y"}`))
		allow(plain)
		check := func(where string, m *Shell) {
			t.Helper()
			out := m.View().Content
			hostile.Check(t, where, out, allowed)
			next := []string{"ONE", "DESC", "TWO", "SITE", "THREE  embed", "embed", "MARKER"}
			for l := range strings.SplitSeq(ansi.Strip(out), "\n") {
				if len(next) > 0 && strings.Contains(l, next[0]) {
					next = next[1:]
				}
			}
			if len(next) != 0 {
				t.Errorf("%s: no row with %q:\n%s", where, next, ansi.Strip(out))
			}
		}
		check("pane", paneShell(o, 100, 30, embedRec("", embeds...)))
		m, _ := copyShell(o, 100, 30, adaRec)
		feed(m, notice)
		check("notice", m)
		m = paneShell(o, 100, 30, embedRec("", embeds...))
		keys(m, "up", "v")
		check("view", m)
	}
}

// C21: nothing is asked for a card that is no file's, with a picture named
// and auto_pictures at show.
func TestOtherCardFetchesNothing(t *testing.T) {
	image := og(map[string]any{"image": map[string]any{"url": picOrigin + "x"}})
	var embeds []map[string]any
	for _, k := range []string{"iframe", "html", "image", "poll", "terminal", "actions", "", "x"} {
		embeds = append(embeds, emb(k, "t"+k, picOrigin+"page", image))
	}
	m, f := showShell(100, 60, picRec(1, "", embeds...))
	keys(m, "right", "up", "p", "v", "esc")
	plainScreen(m)
	if len(f.asks) != 0 || len(f.large) != 0 || len(f.auto) != 0 {
		t.Errorf("asked %v %v %v", f.urls(), f.large, f.autoURLs())
	}
	// A file with the same picture is asked for, so the setting is on.
	m, f = showShell(100, 60, picRec(1, "", upl("a", picOrigin+"a", image)))
	keys(m, "right")
	plainScreen(m)
	if len(f.auto) == 0 {
		t.Error("nothing asked for a file")
	}
}
