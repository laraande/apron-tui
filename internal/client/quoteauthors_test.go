package client

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The newest user_id of each quoted author the UI names (fix
// quoted-id-change, docs/briefs/fix-quoted-id-change.md).

// newestNow waits out the coalescing and gives the newest IDs of the last
// Quotes told since the last look, nil when none was told.
func newestNow(h *harness) map[string]string {
	got := quotesNow(h)
	if len(got) == 0 {
		return nil
	}
	return got[len(got)-1].Newest
}

func wantNewest(t *testing.T, h *harness, what string, want map[string]string) {
	t.Helper()
	if got := newestNow(h); !maps.Equal(got, want) || (got == nil) != (want == nil) {
		t.Errorf("%s: told %v, want %v", what, got, want)
	}
}

const (
	linkG1   = `{"new":{"user_id":"bob","name":"Bob"},"old":{"user_id":"g1"}}`
	linkBob2 = `{"new":{"user_id":"bob2","name":"Bob"},"old":{"user_id":"bob"}}`
)

func joinG1(log, more string) string {
	return `{"memberships":[{"log_id":"` + log + `","room_id":"general","members":[{"user":{"user_id":"g1","name":"Bob"},"joined":true}` + more + `]}]}`
}

// N87: the newest ID is told at once when an author is named, between
// connections too, and after each change.
func TestN87_QuoteAuthorsToldAtOnceAndAfterChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named", map[string]string{"g1": "g1"})
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named again", nil)
		c.Notify("user", linkG1)
		wantNewest(t, h, "a change", map[string]string{"g1": "bob"})
		c.Notify("user", linkBob2)
		wantNewest(t, h, "a second change", map[string]string{"g1": "bob2"})
		c.Notify("message", quoteMsg("general", 200, 200, "unrelated", ""))
		wantNewest(t, h, "an unrelated message", nil)
		c.Close()
		h.waitState(Backoff)
		h.s.NameQuoteAuthors([]string{"bob", "g1"})
		wantNewest(t, h, "between connections", map[string]string{"g1": "bob2", "bob": "bob2"})
	})
}

// N87, N94: each way a link changes, for a named author.
func TestN87_QuoteAuthorsNewestByFrame(t *testing.T) {
	type frame struct{ method, params string }
	user := func(p string) frame { return frame{"user", p} }
	update := func(p string) frame { return frame{"room_update", p} }
	linked := []frame{user(linkG1)}
	for what, tc := range map[string]struct {
		before []frame
		named  string
		frame  frame
		drop   bool   // the link is let go, with no frame
		want   string // "" when nothing is told
	}{
		"new with old":                {named: "g1", frame: user(linkG1), want: "bob"},
		"new with old, no name":       {named: "g1", frame: user(`{"new":{"user_id":"bob"},"old":{"user_id":"g1"}}`), want: "bob"},
		"you, old your ID":            {named: "u1", frame: user(`{"you":{"user_id":"lars","name":"Ada"},"old":{"user_id":"u1"}}`), want: "lars"},
		"new, old your ID":            {named: "u1", frame: user(`{"new":{"user_id":"lars","name":"Ada"},"old":{"user_id":"u1"}}`), want: "lars"},
		"old once you have the new":   {named: "g1", frame: user(`{"new":{"user_id":"u1","name":"Ada"},"old":{"user_id":"g1"}}`)},
		"a later change":              {before: linked, named: "g1", frame: user(linkBob2), want: "bob2"},
		"new without old, not linked": {named: "g1", frame: user(`{"new":{"user_id":"bob","name":"Bob"}}`)},
		"new of the earlier ID":       {before: linked, named: "g1", frame: user(`{"new":{"user_id":"g1","name":"Bob"}}`), want: "g1"},
		"new, another's old":          {before: linked, named: "g1", frame: user(`{"new":{"user_id":"g1"},"old":{"user_id":"guest_9"}}`), want: "g1"},
		"taken back":                  {before: linked, named: "g1", frame: user(`{"new":{"user_id":"g1","name":"Bob"},"old":{"user_id":"bob"}}`), want: "g1"},
		"old is an earlier ID":        {before: linked, named: "g1", frame: user(`{"new":{"user_id":"carl","name":"Carl"},"old":{"user_id":"g1"}}`), want: "carl"},
		"a live join":                 {before: linked, named: "g1", frame: update(joinG1("900", "")), want: "g1"},
		"a join again":                {before: []frame{update(joinG1("900", "")), user(linkG1)}, named: "g1", frame: update(joinG1("900", ""))},
		"a late join":                 {before: []frame{update(joinG1("900", "")), user(linkG1)}, named: "g1", frame: update(joinG1("899", ""))},
		"a join of several":           {before: linked, named: "g1", frame: update(joinG1("900", `,{"user":{"user_id":"dan"},"joined":true}`))},
		"a users object":              {before: linked, named: "g1", frame: update(`{"users":[{"user_id":"g1","name":"Bob"}]}`)},
		"a listing":                   {before: linked, named: "g1", frame: update(`{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"100","history_log_id":"1","members":[{"user_id":"g1","name":"Bob"}]}]}`)},
		"another's account removed":   {before: linked, named: "g1", frame: user(`{"new":{},"old":{"user_id":"bob"}}`), want: "g1"},
		"the link let go":             {before: linked, named: "g1", drop: true, want: "g1"},
	} {
		inBubble(t, what, func(t *testing.T) {
			h, c := askLive(t)
			for _, f := range tc.before {
				c.Notify(f.method, f.params)
			}
			collect(h)
			h.s.NameQuoteAuthors([]string{tc.named})
			quotesNow(h)
			if tc.drop {
				onLoop(h, func(l *loop) { l.st.users.unlink("g1") })
			} else {
				c.Notify(tc.frame.method, tc.frame.params)
			}
			var want map[string]string
			if tc.want != "" {
				want = map[string]string{tc.named: tc.want}
			}
			wantNewest(t, h, what, want)
		})
	}
}

// N87: a sign-in again as the same user keeps the links, and tells nothing;
// a change after it reaches a named author.
func TestN87_QuoteAuthorsOverASignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("user", linkG1)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named", map[string]string{"g1": "bob"})
		c.Close()
		h.waitState(Backoff)
		c2 := h.srv.Accept()
		signInUser(t, c2, guestServer, "u1", generalList)
		h.waitState(Live)
		wantNewest(t, h, "signed in again", nil)
		c2.Notify("user", linkBob2)
		wantNewest(t, h, "a change after it", map[string]string{"g1": "bob2"})
	})
}

// N84: nothing is told of the newest IDs while the rooms of another account
// are not listed, whether a notification or a sign-in made it another, then
// they are told again (the links are the server's, not the account's); nor
// with NoView.
func TestN87_QuoteAuthorsNotTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("user", linkG1)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named", map[string]string{"g1": "bob"})
		c.Notify("user", `{"you":{"user_id":"u2"}}`)
		synctest.Wait()
		rl := c.Take("room_list", "")
		wantNewest(t, h, "another account, unlisted", nil)
		h.s.NameQuoteAuthors([]string{"g1", "x"})
		wantNewest(t, h, "named while unlisted", nil)
		c.Reply(rl.ID, generalList)
		wantNewest(t, h, "once listed", map[string]string{"g1": "bob", "x": "x"})
	})
	synctest.Test(t, func(t *testing.T) { // a sign-in as another user
		h, c := askLive(t)
		c.Notify("user", linkG1)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named", map[string]string{"g1": "bob"})
		c.Close()
		h.waitState(Backoff)
		c2 := h.srv.Accept()
		c2.SendServer(guestServer)
		a := c2.Expect("auth")
		c2.Reply(a.ID, `{"you":{"user_id":"u2"}}`)
		rl := c2.Expect("room_list")
		wantNewest(t, h, "signed in as another, unlisted", nil)
		h.s.NameQuoteAuthors([]string{"g1", "x"})
		wantNewest(t, h, "named while unlisted", nil)
		c2.Reply(rl.ID, generalList)
		wantNewest(t, h, "listed for another", map[string]string{"g1": "bob", "x": "x"})
	})
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.NoView = true })
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		collect(h)
		h.s.NameQuoteAuthors([]string{"g1"})
		c.Notify("user", linkG1)
		wantNewest(t, h, "NoView", nil)
	})
}

// N87: a change and its reverse, both before the next look, leave the author
// as before the first, and nothing is told.
func TestN87_QuoteAuthorsChangeAndReverse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named", map[string]string{"g1": "g1"})
		// Answered at once: the frames that follow wait for the next look.
		h.s.NameQuoteAuthors([]string{"g1", "g2"})
		got := eventsOf[Quotes](collect(h))
		if len(got) != 1 || !maps.Equal(got[0].Newest, map[string]string{"g1": "g1", "g2": "g2"}) {
			t.Fatalf("told %+v, want one answer at once", got)
		}
		state := func() (newest string, looks int) {
			synctest.Wait()
			onLoop(h, func(l *loop) { newest, looks = l.st.users.newest("g1"), l.st.quotes.looks })
			return newest, looks
		}
		_, looks := state()
		c.Notify("user", linkG1)
		if nu, n := state(); nu != "bob" || n != looks {
			t.Fatalf("after the change: newest %q, %d looks, want bob and none", nu, n-looks)
		}
		c.Notify("user", `{"new":{"user_id":"g1","name":"Bob"},"old":{"user_id":"bob"}}`)
		if nu, n := state(); nu != "g1" || n != looks {
			t.Fatalf("after the reverse: newest %q, %d looks, want g1 and none", nu, n-looks)
		}
		if got := quotesNow(h); len(got) != 0 {
			t.Errorf("told %+v, want nothing", got)
		}
		onLoop(h, func(l *loop) {
			if l.st.quotes.newest["g1"] != "g1" || l.st.quotes.looks == looks {
				t.Errorf("last told %v, after %d looks", l.st.quotes.newest, l.st.quotes.looks-looks)
			}
		})
	})
}

// The same authors named again after they were not are told again.
func TestN87_QuoteAuthorsNamedAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := askLive(t)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named", map[string]string{"g1": "g1"})
		h.s.NameQuoteAuthors(nil)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named anew", map[string]string{"g1": "g1"})
		h.s.NameQuoteAuthors(nil)
		wantNewest(t, h, "none named", nil)
		h.s.NameQuoteAuthors([]string{"g1"})
		wantNewest(t, h, "named after none", map[string]string{"g1": "g1"})
	})
}

// A look makes one lookup for each named ID, however many users and
// messages are held, and looks come at most every ViewEvery.
func TestN87_QuoteAuthorsWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		for i := 200; i < 500; i++ {
			c.Notify("message", quoteMsg("general", i, i, "x", ""))
			c.Notify("room_update", fmt.Sprintf(`{"users":[{"user_id":"w%d","name":"W"}]}`, i))
		}
		collect(h)
		h.s.NameQuoteAuthors([]string{"g1", "g2", "g3"})
		quotesNow(h)
		var before quotesSent
		onLoop(h, func(l *loop) { before = l.st.quotes })
		start := time.Now()
		for i := 500; i < 600; i++ {
			c.Notify("message", quoteMsg("general", i, i, "x", ""))
			time.Sleep(ViewEvery / 20)
		}
		synctest.Wait()
		most := int(time.Since(start)/ViewEvery) + 2
		onLoop(h, func(l *loop) {
			looks, lookups := l.st.quotes.looks-before.looks, l.st.quotes.lookups-before.lookups
			if lookups != 3*looks || looks == 0 || looks > most {
				t.Errorf("%d looks (at most %d), %d lookups", looks, most, lookups)
			}
		})
	})
}

// The view's wait and the quotes' do not wake each other: after one frame,
// an idle session that has authors or messages named builds the watched
// room's view, and looks, once or twice, not every ViewEvery.
func TestN87_QuoteAuthorsIdle(t *testing.T) {
	for what, name := range map[string]func(*Session){
		"authors":  func(s *Session) { s.NameQuoteAuthors([]string{"g1"}) },
		"messages": func(s *Session) { s.NameQuotes([]QuoteRef{{"general", 200}}) },
	} {
		inBubble(t, what, func(t *testing.T) {
			h, c := askLive(t)
			h.s.Watch("general")
			collect(h)
			time.Sleep(ViewEvery / 3) // the two waits are out of step
			name(h.s)
			collect(h)
			work := func() (builds, looks int) {
				onLoop(h, func(l *loop) { builds, looks = l.st.view.builds, l.st.quotes.looks })
				return builds, looks
			}
			builds, looks := work()
			c.Notify("message", quoteMsg("general", 200, 200, "x", ""))
			for range 50 {
				time.Sleep(ViewEvery)
				collect(h)
			}
			b, k := work()
			if b -= builds; b < 1 || b > 2 {
				t.Errorf("%d views built, want 1 or 2", b)
			}
			if k -= looks; k < 1 || k > 2 {
				t.Errorf("%d looks, want 1 or 2", k)
			}
		})
	}
}

// evictLive is askLive with small limits and nine messages in "general",
// which is in view, scrolled back past the limit: the store keeps them all
// until the pane is elsewhere.
func evictLive(t *testing.T) *harness {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(c *Config) {
		c.Limits = store.Limits{RoomMessages: 4, RoomMessagesKeep: 2, RoomMessagesMax: 50}
	})
	c := srv.Accept()
	namedLive(h, c, "u1", "Ada")
	h.s.Watch("general")
	h.s.Scrolled(200, 0, false)
	collect(h)
	for i := 200; i < 209; i++ {
		c.Notify("message", quoteMsg("general", i, i, "x", ""))
	}
	return h
}

func homed(h *harness, room string) (n int) {
	inspect(h, func(s *store.Store) { n = len(s.Homed(room)) })
	return n
}

// wantIdle fails when the session goes on building views or looking at what
// is named with nothing to wake it.
func wantIdle(t *testing.T, h *harness) {
	t.Helper()
	work := func() (builds, looks int) {
		onLoop(h, func(l *loop) { builds, looks = l.st.view.builds, l.st.quotes.looks })
		return builds, looks
	}
	time.Sleep(2 * ViewEvery)
	collect(h)
	builds, looks := work()
	for range 50 {
		time.Sleep(ViewEvery)
		collect(h)
	}
	// The command that read the counts first may cost one of each, and one
	// more after its wait (TestN87_QuoteAuthorsIdle).
	if b, k := work(); b-builds > 2 || k-looks > 2 {
		t.Errorf("idle: %d views built, %d looks", b-builds, k-looks)
	}
}

// Eviction in the turn of the view's own wait: the view was built before
// it, so it is built once more, and the last one shows what the store
// holds.
func TestViewAfterEvictionInItsWait(t *testing.T) {
	for what, name := range map[string]func(*Session){
		"nothing named":   func(*Session) {},
		"an author named": func(s *Session) { s.NameQuoteAuthors([]string{"g1"}) },
	} {
		inBubble(t, what, func(t *testing.T) {
			h := evictLive(t)
			name(h.s)
			time.Sleep(2 * ViewEvery)
			var last RoomView
			look := func() {
				if vs := eventsOf[RoomView](collect(h)); len(vs) > 0 {
					last = vs[len(vs)-1]
				}
			}
			look()
			onLoop(h, func(*loop) {}) // builds the view, so the next arms its wait
			onLoop(h, func(l *loop) {
				// To the bottom; the loop takes the wait's message before
				// this poke.
				l.s.Scrolled(0, 0, true)
				<-l.s.watchPoke
			})
			if n := homed(h, "general"); n != 9 {
				t.Fatalf("%d messages held before the wait is over, want 9", n)
			}
			time.Sleep(ViewEvery)
			synctest.Wait()
			h.s.poke()
			for range 5 {
				look()
				time.Sleep(ViewEvery)
			}
			held, rows := homed(h, "general"), 0
			for _, r := range last.Rows {
				if r.Kind == store.RowMessage {
					rows++
				}
			}
			if held != 2 || rows != held {
				t.Errorf("the last view shows %d messages, the store holds %d, want 2", rows, held)
			}
			wantIdle(t, h)
		})
	}
}

// Eviction in the turn of the quotes' own wait: they were told before it,
// so they are looked at once more, and a message that went has no quote.
func TestQuotesAfterEvictionInTheirWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := evictLive(t)
		h.s.NameQuoteAuthors([]string{"g1"})
		quotesNow(h)
		// The switch looks at what is named and evicts nothing yet, so the
		// message named after it waits.
		h.s.Watch("other")
		collect(h)
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		if got := eventsOf[Quotes](collect(h)); len(got) != 0 {
			t.Fatalf("told %d before the wait is over", len(got))
		}
		time.Sleep(ViewEvery)
		var got []Quotes
		for range 5 {
			got = append(got, eventsOf[Quotes](collect(h))...)
			time.Sleep(ViewEvery)
		}
		if n := homed(h, "general"); n != 2 {
			t.Fatalf("%d messages held, want 2", n)
		}
		if len(got) != 2 || len(got[0].Messages) != 1 || len(got[1].Messages) != 0 {
			var told []string
			for _, q := range got {
				told = append(told, fmt.Sprint(heldIn(q)))
			}
			t.Errorf("told %v, want the quote, then none", told)
		}
		wantIdle(t, h)
	})
}

// A waiting Quotes that a newer one replaces loses no author's change: each
// tells the newest ID of every named author.
func TestN87_QuoteAuthorsReplacedInRelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		h.s.NameQuoteAuthors([]string{"g1", "g2"})
		quotesNow(h)
		c.Notify("user", linkG1)
		first := quotesNow(h)
		c.Notify("user", `{"new":{"user_id":"cy"},"old":{"user_id":"g2"}}`)
		second := quotesNow(h)
		if len(first) != 1 || len(second) != 1 {
			t.Fatalf("told %d and %d", len(first), len(second))
		}
		in, gate := make(chan Event), make(chan struct{})
		var sent []Quotes
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			Relay(ctx, in, func(e Event) {
				<-gate
				if q, ok := e.(Quotes); ok {
					sent = append(sent, q)
				}
			})
		}()
		in <- StateChanged{}
		in <- first[0]
		in <- second[0]
		close(gate)
		close(in)
		<-done
		if len(sent) != 1 || !maps.Equal(sent[0].Newest, map[string]string{"g1": "bob", "g2": "cy"}) {
			t.Fatalf("sent %+v", sent)
		}
	})
}
