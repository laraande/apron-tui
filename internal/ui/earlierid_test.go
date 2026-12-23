package ui

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// newestView is the view of recs in the room m shows, signed in as you, with
// the kept names and the links from an earlier user_id to the account's
// newest one (RoomView.Newest).
func newestView(m *Shell, you string, names, newest map[string]string, recs ...rec) serverMsg {
	v := viewOf(recs...)
	v.RoomID, v.You, v.Names, v.Newest = m.cur.id, you, names, newest
	return serverMsg{m.cur.srv, v}
}

// adaLink links ada's guest ID to her new one.
var adaLink = map[string]string{"guest_1234": "ada"}

// N86, N87: an account's messages under an earlier user_id and under its
// newest one are one person's, so neither author line adds an ID; another
// account with the name is still told apart from both, each line with the
// ID its message has, and so is one whose name is the earlier ID.
func TestN86_EarlierIDIsOnePerson(t *testing.T) {
	old := rec{id: at(0, 9, 10), from: "guest_1234", name: "Ada", text: "one"}
	cur := rec{id: at(0, 9, 20), from: "ada", name: "Ada", text: "two"}
	eve := rec{id: at(0, 9, 30), from: "eve", name: "Ada", text: "three"}
	mal := rec{id: at(0, 9, 30), from: "mallory", name: "guest_1234", text: "three"}
	names := map[string]string{"guest_1234": "Ada", "ada": "Ada"}
	for what, tc := range map[string]struct {
		recs   []rec
		newest map[string]string
		you    string
		want   []string
	}{
		"both IDs":                 {[]rec{old, cur}, adaLink, "lars", []string{"Ada  09:10", "Ada  09:20"}},
		"your own":                 {[]rec{old, cur}, adaLink, "ada", []string{"Ada  09:10", "Ada  09:20"}},
		"not linked":               {[]rec{old, cur}, nil, "lars", []string{"Ada (@guest_1234)  09:10", "Ada (@ada)  09:20"}},
		"another Ada":              {[]rec{old, cur, eve}, adaLink, "lars", []string{"Ada (@guest_1234)  09:10", "Ada (@ada)  09:20", "Ada (@eve)  09:30"}},
		"another Ada, the old one": {[]rec{old, eve}, adaLink, "lars", []string{"Ada (@guest_1234)  09:10", "Ada (@eve)  09:30"}},
		"named as the earlier ID":  {[]rec{old, cur, mal}, adaLink, "lars", []string{"Ada  09:10", "Ada  09:20", "guest_1234 (@mallory)  09:30"}},
	} {
		t.Run(what, func(t *testing.T) {
			m := paneShell(Options{}, 100, 30)
			feed(m, newestView(m, tc.you, names, tc.newest, tc.recs...))
			for _, w := range tc.want {
				hasRow(t, m, w)
			}
		})
	}
}

// N87: a mention keeps its name while the pane holds the user's messages
// under an earlier user_id, also in the second in which the index still
// lists them under it; another account with the name still takes it.
func TestN87_MentionBesideAnEarlierID(t *testing.T) {
	old := rec{id: at(4, 14, 20), from: "guest_1234", name: "Ada L", text: "one"}
	cur := rec{id: at(4, 14, 21), from: "ada", name: "Ada L", text: "two"}
	eve := rec{id: at(4, 14, 22), from: "eve", name: "Ada L", text: "three"}
	ask := func(id string) rec {
		return rec{id: at(4, 14, 30), from: "bo", name: "Bo", text: "ask @" + id + " now", mentions: []string{id}}
	}
	for what, tc := range map[string]struct {
		index string
		recs  []rec
		want  string
	}{
		"the new ID":           {"ada", []rec{old, ask("ada")}, "ask @ada (Ada L) now"},
		"a late index":         {"guest_1234", []rec{old, cur, ask("guest_1234")}, "ask @guest_1234 (Ada L) now"},
		"another Ada wrote it": {"ada", []rec{old, eve, ask("ada")}, "ask @ada now"},
	} {
		t.Run(what, func(t *testing.T) {
			m := textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: tc.index, Name: "Ada L"}))
			feed(m, newestView(m, "lars", nil, adaLink, tc.recs...))
			hasRow(t, m, tc.want)
		})
	}
}

// N187: a typist's own messages under an earlier user_id don't count
// against their name; those of an ID the client does not link do, and so
// does another account's name.
func TestN187_EarlierIDInThePaneIsTheTypist(t *testing.T) {
	bob := rec{id: at(0, 9, 0), from: "bob", name: "Bob", text: "one"}
	old := rec{id: at(0, 9, 5), from: "guest_1234", name: "Ada", text: "two"}
	cur := rec{id: at(0, 9, 6), from: "ada", name: "Ada", text: "three"}
	eve := rec{id: at(0, 9, 7), from: "eve", name: "Ada", text: "four"}
	for what, tc := range map[string]struct {
		recs   []rec
		newest map[string]string
		want   string
	}{
		"under the earlier ID": {[]rec{bob, old}, adaLink, " · Ada is typing…"},
		"under both IDs":       {[]rec{bob, old, cur}, adaLink, " · Ada is typing…"},
		"under the new ID":     {[]rec{bob, cur}, nil, " · Ada is typing…"},
		"not linked":           {[]rec{bob, old}, nil, " · @ada is typing…"},
		"another Ada":          {[]rec{bob, old, eve}, adaLink, " · @ada is typing…"},
		"none of theirs":       {[]rec{bob}, nil, " · Ada is typing…"},
	} {
		t.Run(what, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			publish(m, generalIndex(client.Person{UserID: "ada", Name: "Ada"}))
			feed(m, newestView(m, "lars", nil, tc.newest, tc.recs...))
			typingNow(m, tAda)
			if got := statusBar(m); !strings.Contains(got, tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
}

// N86, N87: in the view overlay a reactor under the newest user_id and the
// author under an earlier one are one person; another account is not.
func TestN86_ViewEarlierIDIsOnePerson(t *testing.T) {
	names := map[string]string{"guest_1234": "Ada", "ada": "Ada", "eve": "Ada"}
	for what, tc := range map[string]struct {
		reactor   string
		head, who string
	}{
		"the same account": {"ada", "Ada  ", "👀 Ada"},
		"another":          {"eve", "Ada (@guest_1234)  ", "👀 Ada (@eve)"},
	} {
		t.Run(what, func(t *testing.T) {
			m := paneShell(Options{}, 100, 24)
			feed(m, newestView(m, "lars", names, adaLink, rec{id: at(0, 9, 15), from: "guest_1234", name: "Ada", text: "shipped",
				reactions: map[string][]string{tc.reactor: {"👀"}}}))
			viewOn(t, m, at(0, 9, 15))
			got := viewText(m)
			if !strings.HasPrefix(got[0], tc.head) {
				t.Errorf("header %q, want %q first", got[0], tc.head)
			}
			if last := got[len(got)-1]; last != tc.who {
				t.Errorf("who reacted %q, want %q", last, tc.who)
			}
		})
	}
}

// N87: one account's two IDs among the reactors are both named by its name,
// as the count of two says.
func TestN87_ViewReactedUnderBothIDs(t *testing.T) {
	names := map[string]string{"guest_1234": "Ada", "ada": "Ada"}
	m := paneShell(Options{}, 100, 24)
	feed(m, newestView(m, "lars", names, adaLink, rec{id: at(0, 9, 15), from: "bo", name: "Bo", text: "shipped",
		reactions: map[string][]string{"guest_1234": {"👀"}, "ada": {"👀"}}}))
	viewOn(t, m, at(0, 9, 15))
	got := viewText(m)
	if last := got[len(got)-1]; last != "👀 Ada, Ada" {
		t.Errorf("who reacted %q", last)
	}
}

// N87: a link of a user who only reacted changes no owner of the pane, and a
// mention of their earlier ID drawn already still follows it.
func TestN87_ReactorLinkRedrawsAMention(t *testing.T) {
	recs := []rec{
		{id: at(4, 14, 21), from: "ada", name: "Ada L", text: "two"},
		{id: at(4, 14, 30), from: "bo", name: "Bo", text: "ask @guest_1234 now", mentions: []string{"guest_1234"},
			reactions: map[string][]string{"guest_1234": {"👀"}}},
	}
	m := textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: "guest_1234", Name: "Ada L"}))
	feed(m, newestView(m, "lars", nil, nil, recs...))
	hasRow(t, m, "ask @guest_1234 now")
	feed(m, newestView(m, "lars", nil, adaLink, recs...))
	hasRow(t, m, "ask @guest_1234 (Ada L) now")
}

// N87: when the link arrives, what is drawn follows, with the messages as
// they were: the author lines, and a mention already drawn.
func TestN87_LinkRedrawsThePane(t *testing.T) {
	recs := []rec{
		{id: at(4, 14, 20), from: "guest_1234", name: "Ada L", text: "one"},
		{id: at(4, 14, 21), from: "ada", name: "Ada L", text: "two"},
		{id: at(4, 14, 30), from: "bo", name: "Bo", text: "ask @ada now", mentions: []string{"ada"}},
	}
	m := textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: "ada", Name: "Ada L"}))
	feed(m, newestView(m, "lars", nil, nil, recs...))
	hasRow(t, m, "Ada L (@guest_1234)  14:20")
	hasRow(t, m, "ask @ada now")
	feed(m, newestView(m, "lars", nil, adaLink, recs...))
	hasRow(t, m, "Ada L  14:20")
	hasRow(t, m, "Ada L  14:21")
	hasRow(t, m, "ask @ada (Ada L) now")
}

// N87: the author quoted by the draft's copy of a message the view lacks
// counts under the account while a row still shows that ID (here a
// reaction), as the view's links then name it. With no such row the view
// has no link, and the copy counts under its own ID.
func TestN87_QuotedEarlierID(t *testing.T) {
	cur := rec{id: at(0, 9, 20), from: "ada", name: "Ada", text: "two"}
	reacted := cur
	reacted.reactions = map[string][]string{"guest_1234": {"👀"}}
	for what, tc := range map[string]struct {
		row    rec
		newest map[string]string
		want   string
	}{
		"a row shows the ID": {reacted, adaLink, "Ada  09:20"},
		"no row shows it":    {cur, nil, "Ada (@ada)  09:20"},
	} {
		t.Run(what, func(t *testing.T) {
			m := paneShell(Options{}, 100, 30)
			feed(m, newestView(m, "lars", nil, tc.newest, tc.row))
			m.draftAt = m.cur
			m.reply = &replyDraft{id: 1, have: true, msg: proto.Message{From: &proto.User{UserID: "guest_1234", Name: proto.Some("Ada")}}}
			m.panes[m.cur].dirty = true
			hasRow(t, m, tc.want)
		})
	}
}
