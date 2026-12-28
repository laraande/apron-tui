package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The newest user_id of the authors a pane remembers as quoted (fix
// quoted-id-change, docs/briefs/fix-quoted-id-change.md).

// newestAnswer is server i's answer with newest IDs beside its quotes.
func newestAnswer(m *Shell, i int, newest map[string]string, q ...client.QuotedMessage) {
	feed(m, serverMsg{i, client.Quotes{Messages: q, Newest: newest}})
}

// authorIDs is pane p's remembered authors as `server/id>newest`, sorted.
func authorIDs(p *paneData) []string {
	out := []string{}
	for _, a := range p.authors {
		out = append(out, fmt.Sprintf("%d/%.12s>%.12s", a.srv, a.id, a.newest))
	}
	slices.Sort(out)
	return out
}

func wantAuthors(t *testing.T, what string, p *paneData, want ...string) {
	t.Helper()
	if got := authorIDs(p); !slices.Equal(got, append([]string{}, want...)) {
		t.Errorf("%s: authors %q, want %q", what, got, want)
	}
}

// authorShell is quoteShell that keeps each naming of authors, as
// `server:ids`.
func authorShell(w, h int, recs []rec, servers ...labelSrv) (*Shell, *[]string) {
	m, _ := quoteShell(Options{}, w, h, nil, servers...)
	calls := &[]string{}
	m.nameQuoteAuthors = func(i int, ids []string) { *calls = append(*calls, fmt.Sprintf("%d:%s", i, strings.Join(ids, ","))) }
	showRecs(m, recs...)
	return m, calls
}

// toTop scrolls the pane to its first row.
func toTop(m *Shell) {
	if !m.selecting() {
		keys(m, "esc")
	}
	keys(m, "g")
}

// N87: with the quote gone, a users object and a listing that name the
// earlier ID change nothing, and an account that takes it back is one
// person, with no ID added.
func TestN87_QuotedAuthorNothingToTellApart(t *testing.T) {
	for what, tc := range map[string]struct{ method, params, writes string }{
		"a users object": {"room_update", `{"users":[{"user_id":"g1","name":"Bob"}]}`, "bob"},
		"a listing":      {"room_update", `{"joined":[{"room_id":"ops","title":"ops","log_id":"101","latest_log_id":"102","history_log_id":"1","members":[{"user_id":"g1","name":"Bob"}]}]}`, "bob"},
		"takes it back":  {"user", `{"new":{"user_id":"g1","name":"Bob"},"old":{"user_id":"bob"}}`, "g1"},
	} {
		t.Run(what, func(t *testing.T) {
			quotedAway(t, "g1", "Bob", []string{guestToBob}, func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string)) {
				c.Notify(tc.method, tc.params)
				pump()
				say(tc.writes, "Bob")
				if got := quotePane(m); strings.Contains(got, "(@") {
					t.Errorf("an ID is added:\n%s", got)
				}
			})
		})
	}
}

// N87: with the quote gone, an ID that nothing links is another person, and
// both get their ID.
func TestN87_QuotedAuthorNotLinked(t *testing.T) {
	quotedAway(t, "g1", "Bob", nil, func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string)) {
		c.Notify("user", `{"new":{"user_id":"bob","name":"Bob"}}`)
		pump()
		say("bob", "Bob")
		if got := quotePane(m); !strings.Contains(got, "Bob (@bob)") {
			t.Errorf("the new one:\n%s", got)
		}
		toTop(m)
		pump()
		if got := quotePane(m); !strings.Contains(got, "Bob (@g1)") {
			t.Errorf("the quoted one:\n%s", got)
		}
	})
}

// N87, N84: after another user_id of yours with no old, another account and
// your account's removal, the authors are forgotten and named no longer.
func TestN87_QuotedAuthorsForgotten(t *testing.T) {
	for what, change := range map[string]func(m *Shell, c *fakeserver.Conn){
		"you with no old": func(_ *Shell, c *fakeserver.Conn) { c.Notify("user", `{"you":{"user_id":"zed"}}`) },
		"a sign-in as another": func(m *Shell, _ *fakeserver.Conn) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "zed"}, Previous: "ada"}})
		},
		"your account removed": func(_ *Shell, c *fakeserver.Conn) { c.Notify("user", `{"new":{},"old":{"user_id":"ada"}}`) },
	} {
		t.Run(what, func(t *testing.T) {
			quotedAway(t, "g1", "Bob", nil, func(m *Shell, c *fakeserver.Conn, pump func(), _ func(from, name string)) {
				if got := m.servers[0].authorsNamed; !slices.Equal(got, []string{"g1"}) {
					t.Fatalf("named %v", got)
				}
				change(m, c)
				pump()
				for _, p := range m.panes {
					wantAuthors(t, what, p)
				}
				if got := m.servers[0].authorsNamed; len(got) != 0 {
					t.Errorf("still named %v", got)
				}
			})
		})
	}
}

// N87, B12: each server's authors are named to its session and corrected by
// its answer alone.
func TestN87_QuotedAuthorOfAnotherServer(t *testing.T) {
	far := "https://link.apron.chat/#server=wss://north.example/&room=ops&message=" + fmt.Sprint(at(0, 8, 3))
	m, calls := authorShell(100, 30, []rec{genRec(1, "ada", "Ada", linkTo("ops", at(0, 8, 2))+" "+far)}, chat(), north())
	here, there := qm("ops", at(0, 8, 2), "g1", "Bob", "x"), qm("ops", at(0, 8, 3), "g1", "Bob", "y")
	tell(m, 0, here)
	tell(m, 1, there)
	if want := []string{"0:g1", "1:g1"}; !slices.Equal(*calls, want) {
		t.Fatalf("named %v, want %v", *calls, want)
	}
	there.Newest = "bob"
	newestAnswer(m, 1, map[string]string{"g1": "bob"}, there)
	wantAuthors(t, "one server's answer", m.panes[m.cur], "0/g1>", "1/g1>bob")
}

// N87: one answer corrects each pane that remembers the author.
func TestN87_QuotedAuthorInTwoPanes(t *testing.T) {
	text := linkTo("ops", at(0, 8, 2))
	m, _ := authorShell(100, 30, []rec{genRec(1, "ada", "Ada", text)})
	q := qm("ops", at(0, 8, 2), "g1", "Bob", "x")
	tell(m, 0, q)
	first := m.panes[m.cur]
	m.goTo(roomRef{0, "ops"})
	showRecs(m, genRec(2, "ada", "Ada", text))
	tell(m, 0, q)
	second := m.panes[m.cur]
	if first == second || len(first.authors) != 1 || len(second.authors) != 1 {
		t.Fatalf("not two panes with an author: %v %v", authorIDs(first), authorIDs(second))
	}
	q.Newest = "bob"
	newestAnswer(m, 0, map[string]string{"g1": "bob"}, q)
	wantAuthors(t, "in view", second, "0/g1>bob")
	wantAuthors(t, "not in view", first, "0/g1>bob")
}

// N87: the orders of an answer, the quote and the pane.
func TestN87_QuotedAuthorOrders(t *testing.T) {
	recs := []rec{genRec(1, "ada", "Ada", linkTo("ops", at(0, 8, 2)))}
	for i := 2; i < 60; i++ {
		recs = append(recs, genRec(i, "dan", "Dan", "line"))
	}
	m, calls := authorShell(100, 30, recs)
	keys(m, "esc", "g")
	q := qm("ops", at(0, 8, 2), "g1", "Bob", "x")
	q.Newest = "g2"
	tell(m, 0, q)
	p := m.panes[m.cur]
	// An answer without the author: the ID the quote gave stays.
	newestAnswer(m, 0, map[string]string{"zed": "x"}, q)
	wantAuthors(t, "not answered", p, "0/g1>g2")

	keys(m, "G")
	if len(m.servers[0].quoteNamed) != 0 {
		t.Fatalf("still named %v", m.servers[0].quoteNamed)
	}
	// A change while the quote was laid out, answered once it has gone.
	newestAnswer(m, 0, map[string]string{"g1": "bob"})
	wantAuthors(t, "after the quote", p, "0/g1>bob")
	newestAnswer(m, 0, map[string]string{"g1": "g1"})
	wantAuthors(t, "no link any more", p, "0/g1>")
	// An answer for a forgotten author.
	screen(m)
	rev := p.rev
	newestAnswer(m, 0, map[string]string{"gone": "x", "g1": "g1"})
	screen(m)
	if p.rev != rev || len(p.authors) != 1 {
		t.Errorf("a forgotten author: %d builds, %q", p.rev-rev, authorIDs(p))
	}
	// Nothing laid out: the authors stay named.
	n := len(*calls)
	feed(m, tea.WindowSizeMsg{Width: 10, Height: 3})
	if len(*calls) != n || !slices.Equal(m.servers[0].authorsNamed, []string{"g1"}) {
		t.Errorf("a tiny terminal named %v", (*calls)[n:])
	}
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	// Another pane and back.
	m.goTo(roomRef{0, "ops"})
	showRecs(m, genRec(1, "dan", "Dan", "nothing quoted"))
	m.goTo(roomRef{0, "general"})
	feed(m, tea.FocusMsg{})
	if want := []string{"0:g1", "0:", "0:g1"}; !slices.Equal(*calls, want) {
		t.Errorf("named %q, want %q", *calls, want)
	}
	// The server's quotes dropped, then the same authors again.
	*calls = nil
	m.dropQuotes(0)
	toTop(m)
	tell(m, 0, q)
	if want := []string{"0:", "0:g1"}; !slices.Equal(*calls, want) {
		t.Errorf("after a drop named %q, want %q", *calls, want)
	}
}

// F6: with nothing changed, draws and the same answer name nothing and build
// nothing, also with an author past the byte bound.
func TestN87_QuotedAuthorNothingChanged(t *testing.T) {
	for what, id := range map[string]string{"fits": "g2", "past the bound": strings.Repeat("u", maxQuotedBytes)} {
		t.Run(what, func(t *testing.T) {
			m, calls := authorShell(100, 30, []rec{genRec(1, "ada", "Ada",
				linkTo("ops", at(0, 8, 2))+" "+linkTo("ops", at(0, 8, 3)))})
			a, b := qm("ops", at(0, 8, 2), "g1", "Bob", "x"), qm("ops", at(0, 8, 3), id, "Cy", "y")
			newest := map[string]string{"g1": "g1"}
			newestAnswer(m, 0, newest, a, b)
			screen(m)
			p := m.panes[m.cur]
			rev, n := p.rev, len(*calls)
			for range 3 {
				feed(m, tea.FocusMsg{})
				newestAnswer(m, 0, newest, a, b)
				screen(m)
				keys(m, "up", "down")
			}
			if p.rev != rev || len(*calls) != n || p.dirty {
				t.Errorf("%d builds, named %.40q", p.rev-rev, (*calls)[n:])
			}
		})
	}
}

// F5, docs/DESIGN.md §4.6: a newer ID counts in the authors' bytes. One
// past the bound is not remembered and drops no other; one that fits pushes
// out others, those on screen last. Later draws build nothing.
func TestN87_QuotedAuthorNewerIDBytes(t *testing.T) {
	setup := func() (*Shell, *paneData, client.QuotedMessage, client.QuotedMessage) {
		m, _ := authorShell(100, 30, []rec{genRec(1, "ada", "Ada",
			linkTo("ops", at(0, 8, 2))+" "+linkTo("ops", at(0, 8, 3)))})
		a, b := qm("ops", at(0, 8, 2), "a1", "Ann", "x"), qm("ops", at(0, 8, 3), "b1", "Ben", "y")
		tell(m, 0, a, b)
		p := m.panes[m.cur]
		// One quoted before, whose quote has gone.
		p.authors = append([]quotedAuthor{{srv: 0, id: "c1", name: "cee", idKey: "c1"}}, p.authors...)
		return m, p, a, b
	}
	steady := func(t *testing.T, m *Shell, p *paneData) {
		t.Helper()
		screen(m)
		rev, was := p.rev, authorIDs(p)
		for range 3 {
			feed(m, tea.FocusMsg{})
			keys(m, "up", "down")
			screen(m)
		}
		if p.rev != rev || p.dirty || !slices.Equal(authorIDs(p), was) {
			t.Errorf("%d builds, %q", p.rev-rev, authorIDs(p))
		}
	}
	huge := strings.Repeat("h", maxQuotedBytes+1)
	t.Run("past the bound, off screen", func(t *testing.T) {
		m, p, a, b := setup()
		newestAnswer(m, 0, map[string]string{"c1": huge}, a, b)
		wantAuthors(t, "after", p, "0/a1>", "0/b1>")
		steady(t, m, p)
	})
	t.Run("past the bound, on screen", func(t *testing.T) {
		m, p, a, b := setup()
		a.Newest = huge
		newestAnswer(m, 0, map[string]string{"a1": huge}, a, b)
		wantAuthors(t, "after", p, "0/b1>", "0/c1>")
		steady(t, m, p)
	})
	t.Run("past the bound, in a pane not in view", func(t *testing.T) {
		m, p, a, b := setup()
		m.goTo(roomRef{0, "ops"})
		showRecs(m, genRec(1, "dan", "Dan", "nothing quoted"))
		newestAnswer(m, 0, map[string]string{"c1": huge}, a, b)
		wantAuthors(t, "after", p, "0/a1>", "0/b1>")
	})
	t.Run("fits", func(t *testing.T) {
		m, p, a, b := setup()
		used := 0
		for _, x := range p.authors {
			if x.id != "c1" {
				used += x.size()
			}
		}
		a.Newest = strings.Repeat("n", maxQuotedBytes-used-1)
		newestAnswer(m, 0, map[string]string{"a1": a.Newest}, a, b)
		wantAuthors(t, "after", p, "0/a1>nnnnnnnnnnnn", "0/b1>")
		steady(t, m, p)
	})
}

// F2, D§9.2: a newer ID with an escape sequence or a bidi override, learned
// after the quote has gone, reaches the header only sanitized.
func TestN87_QuotedAuthorHostileNewerID(t *testing.T) {
	const wire, id = `b\u001b]52;c;QQ==\u0007\u202eob`, "b\x1b]52;c;QQ==\a\u202eob"
	quotedAway(t, "g1", "Bob", nil, func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string)) {
		c.Notify("user", `{"new":{"user_id":"`+wire+`","name":"Bob"},"old":{"user_id":"g1"}}`)
		pump()
		p := m.panes[m.cur]
		if len(p.authors) != 1 || p.authors[0].newest != id {
			t.Fatalf("authors %q", authorIDs(p))
		}
		say("eve", "Bob")
		say(wire, "Bob")
		got := screen(m)
		if strings.Contains(got, "\x1b]52") || strings.ContainsAny(got, "\a\u202e") {
			t.Errorf("raw bytes on the screen:\n%q", got)
		}
		if !strings.Contains(quotePane(m), "Bob (@b") {
			t.Errorf("no ID told apart:\n%s", quotePane(m))
		}
	})
}
