package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// quotedAway runs f on a live session in room a, after the quote of a message
// of author (of room ops, no row of room a) was drawn there and has scrolled
// away. Before the quote is drawn, the server sent the user notifications of
// before. say sends a message of from, named name, to room a.
func quotedAway(t *testing.T, author, name string, before []string, f func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string))) {
	t.Helper()
	askFakeserver(t, func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
		c.Notify("room_update", `{"joined":[{"room_id":"ops","title":"ops","log_id":"101","latest_log_id":"102","history_log_id":"1"}]}`)
		pump()
		hr := c.Take("history", `{"room_id":"ops"}`)
		c.Reply(hr.ID, `{"messages":[{"message_id":"102","log_id":"102","room_id":"ops","from":{"user_id":"`+author+`","name":"`+name+`"},"body":{"text":"pager handover"}}],`+
			`"first_log_id":"102","last_log_id":"102","more":false,"latest_log_id":"102","history_log_id":"1"}`)
		pump()
		id := 102
		post := func(from, name, text string) {
			id++
			c.Notify("message", fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"a","from":{"user_id":"%s","name":"%s"},"body":{"text":"%s","format":"markdown"}}`, id, id, from, name, text))
		}
		for _, n := range before {
			c.Notify("user", n)
		}
		post("carol", "Carol", "see <apron:?room=ops&message=102>")
		for range 60 {
			post("dan", "Dan", "line")
		}
		pump()
		keys(m, "esc", "g")
		pump()
		if got := quotePane(m); !strings.Contains(got, "pager handover") {
			t.Fatalf("no quote at the top:\n%s", got)
		}
		keys(m, "G")
		pump()
		if got := quotePane(m); strings.Contains(got, "pager handover") || len(m.servers[0].quoteNamed) != 0 {
			t.Fatalf("the quote has not gone, named %v:\n%s", m.servers[0].quoteNamed, got)
		}
		if p := m.panes[m.cur]; len(p.authors) != 1 || p.authors[0].id != author {
			t.Fatalf("remembered %+v, want %s", p.authors, author)
		}
		f(m, c, pump, func(from, name string) {
			post(from, name, "the last line")
			pump()
			if got := quotePane(m); !strings.Contains(got, "the last line") {
				t.Fatalf("not at the newest message:\n%s", got)
			}
		})
	})
}

const guestToBob = `{"new":{"user_id":"bob","name":"Bob"},"old":{"user_id":"g1"}}`

// N87, N86: a quoted author whose user_id changes once the quote has scrolled
// away is one person, in each way the server tells the change.
func TestN87_QuotedAuthorChangesIDLater(t *testing.T) {
	for what, tc := range map[string]struct {
		before, after []string
		away          bool // another room is in view during the change
		writes        string
	}{
		"with a name":             {after: []string{guestToBob}, writes: "bob"},
		"without a name":          {after: []string{`{"new":{"user_id":"bob"},"old":{"user_id":"g1"}}`}, writes: "bob"},
		"twice":                   {after: []string{guestToBob, `{"new":{"user_id":"bob2","name":"Bob"},"old":{"user_id":"bob"}}`}, writes: "bob2"},
		"again after the quote":   {before: []string{guestToBob}, after: []string{`{"new":{"user_id":"bob2","name":"Bob"},"old":{"user_id":"bob"}}`}, writes: "bob2"},
		"with another room shown": {after: []string{guestToBob}, away: true, writes: "bob"},
	} {
		t.Run(what, func(t *testing.T) {
			quotedAway(t, "g1", "Bob", tc.before, func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string)) {
				if tc.away {
					m.goTo(roomRef{0, "ops"})
					pump()
				}
				for _, n := range tc.after {
					c.Notify("user", n)
				}
				pump()
				if tc.away {
					m.goTo(roomRef{0, "a"})
					pump()
				}
				say(tc.writes, "Bob")
				if got := quotePane(m); strings.Contains(got, "(@") {
					t.Errorf("one person counts as two:\n%s", got)
				}
			})
		})
	}
}

// N87, N70: the same for you, in both shapes of the notification.
func TestN87_QuotedYouChangeIDLater(t *testing.T) {
	for what, n := range map[string]string{
		"you with old": `{"you":{"user_id":"lars","name":"Ada"},"old":{"user_id":"ada"}}`,
		"new with old": `{"new":{"user_id":"lars","name":"Ada"},"old":{"user_id":"ada"}}`,
	} {
		t.Run(what, func(t *testing.T) {
			quotedAway(t, "ada", "Ada", nil, func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string)) {
				c.Notify("user", n)
				pump()
				c.Reply(c.Take("room_list", `{}`).ID, `{"joined":[{"room_id":"a","title":"a","log_id":"1","latest_log_id":"163","history_log_id":"1"},{"room_id":"ops","title":"ops","log_id":"101","latest_log_id":"102","history_log_id":"1"}]}`)
				pump()
				say("lars", "Ada")
				if got := quotePane(m); strings.Contains(got, "(@") {
					t.Errorf("you count as two:\n%s", got)
				}
			})
		})
	}
}

// N94, N86: the quoted author's earlier user_id is given to another account
// once the quote has scrolled away: the two are told apart, in each way the
// server names it as an account that exists.
func TestN94_QuotedAuthorsIDTakenLater(t *testing.T) {
	for what, tc := range map[string]struct{ method, params string }{
		"new":           {"user", `{"new":{"user_id":"g1","name":"Bob"}}`},
		"new, no name":  {"user", `{"new":{"user_id":"g1","status":"online"}}`},
		"new with old":  {"user", `{"new":{"user_id":"g1","name":"Bob"},"old":{"user_id":"guest_9"}}`},
		"a live joiner": {"room_update", `{"memberships":[{"log_id":"900","room_id":"ops","members":[{"user":{"user_id":"g1","name":"Bob"},"joined":true}]}]}`},
	} {
		t.Run(what, func(t *testing.T) {
			quotedAway(t, "g1", "Bob", []string{guestToBob}, func(m *Shell, c *fakeserver.Conn, pump func(), say func(from, name string)) {
				c.Notify(tc.method, tc.params)
				pump()
				say("bob", "Bob")
				if got := quotePane(m); !strings.Contains(got, "Bob (@bob)") {
					t.Errorf("two people count as one:\n%s", got)
				}
			})
		})
	}
}
