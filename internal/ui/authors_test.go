package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// authorRecs is bo's message and ada's reply to it, and cy's, whose name
// is never kept.
func authorRecs() []rec {
	first := at(0, 9, 10)
	return []rec{
		{id: first, from: "bo", name: "Bobby", text: "first"},
		{id: at(0, 9, 20), from: "ada", name: "Ada", text: "a reply",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(first)}}},
		{id: at(0, 9, 30), from: "cy", name: "Cy", text: "third"},
	}
}

// namedView is the view of recs with the kept names.
func namedView(names map[string]string, recs ...rec) serverMsg {
	v := viewOf(recs...)
	v.Names = names
	return serverMsg{0, v}
}

// quoteRow is the screen's reply quote row, "" for none.
func quoteRow(s string) string {
	for l := range strings.SplitSeq(s, "\n") {
		if strings.Contains(l, "↪") {
			return l
		}
	}
	return ""
}

// N86, slice M2.4f1 B7 (C9): the header and the reply quote show an
// earlier message's author under the kept name, and a rename draws it
// under the new one, though the snapshots are unchanged.
func TestN86_AuthorsFollowRenames(t *testing.T) {
	m := paneShell(Options{}, 100, 30)
	feed(m, namedView(map[string]string{"bo": "Bo"}, authorRecs()...))
	s := plainScreen(m)
	if !strings.Contains(s, "Bo  09:10") || !strings.Contains(quoteRow(s), "↪ Bo: first") || strings.Contains(s, "Bobby") {
		t.Errorf("kept name not shown (quote %q):\n%s", quoteRow(s), s)
	}
	feed(m, namedView(map[string]string{"bo": "Robert"}, authorRecs()...))
	s = plainScreen(m)
	if !strings.Contains(s, "Robert  09:10") || !strings.Contains(quoteRow(s), "↪ Robert: first") || strings.Contains(s, "Bo  09:10") {
		t.Errorf("after a rename (quote %q):\n%s", quoteRow(s), s)
	}
}

// Slice M2.4f1 B3, B7 (C10): a kept user whose name was cleared shows as
// the user_id, not the recorded name, in the header and the quote; a user
// not kept shows the recorded name.
func TestKeptNameClearedShowsUserID(t *testing.T) {
	m := paneShell(Options{}, 100, 30)
	feed(m, namedView(map[string]string{"bo": ""}, authorRecs()...))
	s := plainScreen(m)
	if !strings.Contains(s, "bo  09:10") || strings.Contains(s, "Bobby") || !strings.Contains(quoteRow(s), "↪ bo: first") {
		t.Errorf("a name cleared (quote %q):\n%s", quoteRow(s), s)
	}
	if !strings.Contains(s, "Cy  09:30") {
		t.Errorf("a user not kept:\n%s", s)
	}
}

// N86, slice M2.4f1 B6 (C11): two authors whose kept names match are told
// apart, though their recorded names differ.
func TestN86_KeptNamesToldApart(t *testing.T) {
	m := paneShell(Options{}, 100, 30)
	feed(m, namedView(map[string]string{"sam2": "Sam"},
		rec{id: at(0, 9, 10), from: "sam", name: "Sam", text: "one"},
		rec{id: at(0, 9, 20), from: "sam2", name: "Samuel", text: "two"}))
	s := plainScreen(m)
	for _, want := range []string{"Sam (@sam)  09:10", "Sam (@sam2)  09:20"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// Slice M2.4f1 (C12): a hostile kept name, as a users object gives it,
// reaches the header and the quote without a control, an escape or a
// bidi control; the marker after it is drawn in both.
func TestKeptNameHostile(t *testing.T) {
	run := func(name string) *Shell {
		var u proto.User
		if err := proto.Unmarshal([]byte(`{"user_id":"bo","name":"`+hostile.JSON(name)+`MARK"}`), &u); err != nil {
			t.Fatal(err)
		}
		m := paneShell(Options{}, 100, 30)
		feed(m, namedView(map[string]string{"bo": u.Name.V}, authorRecs()...))
		return m
	}
	plain := screen(run(""))
	m := run(hostile.All)
	s := screen(m)
	if got := strings.Count(ansi.Strip(s), "MARK"); got != 2 {
		t.Errorf("the marker is drawn %d times, want the header and the quote:\n%s", got, ansi.Strip(s))
	}
	hostile.Check(t, "kept name", s, hostile.Styles(plain))
}

// N86, slice M2.4f1 B6: you count under your kept name where the view has
// it, as your headers show it, not the signed-in one: another author kept
// as your old name is not told apart (found by the code review).
func TestN86_YouCountUnderKeptName(t *testing.T) {
	m := paneShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "u_1", Name: proto.Some("Ada")}}})
	feed(m, namedView(map[string]string{"u_1": "Ada B", "x": "Ada"},
		rec{id: at(0, 9, 10), from: "u_1", name: "Ada", text: "one"},
		rec{id: at(0, 9, 20), from: "x", name: "X", text: "two"}))
	s := plainScreen(m)
	for _, want := range []string{"Ada B  09:10", "Ada  09:20"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// N86 (docs/DESIGN.md §4.3): an author whose name is another author's
// user_id, or looks like it, is told apart in the header and the reply
// quote; the owner of the ID, and an author named as their own ID, are not.
func TestN86_AuthorNamedAsAnotherID(t *testing.T) {
	for _, name := range []string{"alice", "Alice", "\u0430lice"} {
		first := at(0, 9, 10)
		m := paneShell(Options{}, 100, 30)
		feed(m, serverMsg{0, viewOf(
			rec{id: first, from: "mallory", name: name, text: "first"},
			rec{id: at(0, 9, 20), from: "alice", name: "Alice Smith", text: "a reply",
				extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(first)}}},
			rec{id: at(0, 9, 30), from: "bo", name: "Bo", text: "third"})})
		s := plainScreen(m)
		for _, want := range []string{name + " (@mallory)  09:10", "Alice Smith  09:20", "Bo  09:30"} {
			if !strings.Contains(s, want) {
				t.Errorf("named %q: no %q:\n%s", name, want, s)
			}
		}
		if q := quoteRow(s); !strings.Contains(q, "↪ "+name+" (@mallory): first") {
			t.Errorf("named %q: quote %q", name, q)
		}
	}
}

// N86: so is an author whose name is your user_id, which is not your name.
func TestN86_AuthorNamedAsYourID(t *testing.T) {
	m := paneShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Zoe")}}})
	feed(m, serverMsg{0, viewOf(rec{id: at(0, 9, 10), from: "mallory", name: "ada", text: "hi"})})
	hasRow(t, m, "ada (@mallory)  09:10")
}

// N86: so is an author whose name is the user_id of someone the pane knows
// only as a quoted author: of a reply's target the view holds no row for,
// or of the message the draft replies to, gone from the view.
func TestN86_AuthorNamedAsAQuotedID(t *testing.T) {
	quoted := rec{id: at(0, 9, 10), from: "alice", name: "Alice Smith", text: "first"}
	mal := rec{id: at(0, 9, 20), from: "mallory", name: "alice", text: "hi"}
	build := func(t *testing.T, m *Shell) string {
		t.Helper()
		p := m.panes[m.cur]
		p.dirty = true
		s := plainScreen(m)
		for _, it := range p.items {
			if it.userID == "alice" {
				t.Fatalf("alice has a row of her own:\n%s", s)
			}
		}
		return s
	}
	t.Run("a reply's target", func(t *testing.T) {
		reply := rec{id: at(0, 9, 30), from: "bo", name: "Bo", text: "a reply",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(quoted.id)}}}
		v := viewOf(quoted, mal, reply)
		v.Rows = v.Rows[1:]
		m := paneShell(Options{}, 100, 30)
		feed(m, serverMsg{0, v})
		s := build(t, m)
		if !strings.Contains(s, "alice (@mallory)  09:20") || !strings.Contains(quoteRow(s), "↪ Alice Smith: first") {
			t.Errorf("not told apart:\n%s", s)
		}
	})
	t.Run("a draft's copy", func(t *testing.T) {
		m := paneShell(Options{}, 100, 30)
		feed(m, serverMsg{0, viewOf(mal)})
		m.draftAt = m.cur
		m.reply = &replyDraft{id: store.LogID(quoted.id), have: true, msg: proto.Message{From: &proto.User{UserID: "alice", Name: proto.Some("Alice Smith")}}}
		if s := build(t, m); !strings.Contains(s, "alice (@mallory)  09:20") {
			t.Errorf("not told apart:\n%s", s)
		}
	})
}

// N86: a user's collision keys are worked out once a build of the pane, not
// once a message, and once a draw of the view overlay, not once a reaction.
// A count, not time.
func TestOwnersKeyedOncePerUser(t *testing.T) {
	var recs []rec
	for i := range 40 {
		id := []string{"ada", "bo"}[i%2]
		recs = append(recs, rec{id: at(0, 9, i), from: id, name: strings.ToUpper(id), text: "x"})
	}
	recs[39].reactions = map[string][]string{}
	for i := range 20 {
		recs[39].reactions[fmt.Sprint("r", i)] = []string{"👀", "🎉", "🚀"}
	}
	m := paneShell(Options{}, 100, 30, recs...)
	m.View()
	p := m.panes[m.cur]
	p.keyed, p.dirty = 0, true
	m.View()
	if p.keyed < 2 || p.keyed > 3 { // ada, bo, and you
		t.Errorf("a build worked out the keys of %d users, want each of 2 or 3 once", p.keyed)
	}
	p.keyed = 0
	reactorOwners(p, &p.items[len(p.items)-1])
	if p.keyed != 20 {
		t.Errorf("the view overlay worked out the keys of %d reactors, want 20, once each", p.keyed)
	}
}

const uuidA, uuidB = "3f2a9c10-7b1e-4c55-9d02-aa10ffee1234", "77777777-7b1e-4c55-9d02-aa10ffee9999"

// longNames are names that pushed the user_id after them out of the text,
// each with the other user it is told apart from, and what every cut of it
// starts with.
var longNames = map[string]struct {
	name  string
	other client.Person
	id    string // of the user with the name
	start string // what every cut of the name starts with
}{
	"64 cells": {strings.Repeat("a", 64), client.Person{UserID: "eve", Name: strings.Repeat("a", 64)}, "mallory", "aaaaaaaaaaaaaaa"},
	"a UUID":   {uuidA, client.Person{UserID: uuidA, Name: "Vera"}, uuidB, "3f2a9c10-7b1e-4"},
	// 7 clusters of 291 bytes, two cells each: under Ident's bounds alone.
	"bytes": {strings.Repeat(strings.Repeat("\u1100", 96)+"\u1161", 7),
		client.Person{UserID: "eve", Name: strings.Repeat(strings.Repeat("\u1100", 96)+"\u1161", 7)}, "mallory", "\u1100"},
}

// N86 (docs/DESIGN.md §4.3): the user_id after a name is never pushed out by
// the name, in the header, the reply quote, and the view overlay's header
// and reactors: the name is cut.
func TestN86_LongNameKeepsID(t *testing.T) {
	for what, tc := range longNames {
		t.Run(what, func(t *testing.T) {
			first := at(0, 9, 10)
			v := viewOf(
				rec{id: first, from: tc.id, name: tc.name, text: "first", reactions: map[string][]string{tc.id: {"👀"}}},
				rec{id: at(0, 9, 20), from: tc.other.UserID, name: tc.other.Name, text: "a reply",
					extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(first)}}})
			v.Names = map[string]string{tc.id: tc.name, tc.other.UserID: tc.other.Name}
			m := paneShell(Options{}, 120, 30)
			feed(m, serverMsg{0, v})
			s := plainScreen(m)
			id := "… (@" + tc.id + ")"
			if !strings.Contains(s, id+"  09:10") {
				t.Errorf("header:\n%s", s)
			}
			if q := quoteRow(s); !strings.Contains(q, "↪ "+tc.start) || !strings.Contains(q, id+": first") {
				t.Errorf("quote %q", q)
			}
			viewOn(t, m, first)
			got := viewText(m)
			if !strings.HasPrefix(got[0], tc.start) || !strings.Contains(got[0], id+"  ") {
				t.Errorf("view header %q", got[0])
			}
			if last := got[len(got)-1]; !strings.HasPrefix(last, "👀 "+tc.start) || !strings.HasSuffix(last, id) {
				t.Errorf("who reacted %q", last)
			}
		})
	}
}

// N86: the name and the user_id share 64 cells: the ID gets up to 40 and is
// cut only past them, the name the rest. What fits is not cut.
func TestN86_NameAndIDShareCells(t *testing.T) {
	long := strings.Repeat("n", 64)
	for _, tc := range []struct{ name, id, want string }{
		{uuidA, uuidB, "3f2a9c10-7b1e-4c55-9d02… (@" + uuidB + ")"},
		{long, strings.Repeat("i", 40), strings.Repeat("n", 19) + "… (@" + strings.Repeat("i", 40) + ")"},
		{long, strings.Repeat("i", 41), strings.Repeat("n", 19) + "… (@" + strings.Repeat("i", 39) + "…)"},
		{long, strings.Repeat("i", 5000), strings.Repeat("n", 19) + "… (@" + strings.Repeat("i", 39) + "…)"},
		{strings.Repeat("n", 53), "mallory", strings.Repeat("n", 53) + " (@mallory)"},
		{strings.Repeat("n", 54), "mallory", strings.Repeat("n", 52) + "… (@mallory)"},
		{"\u202ealice\x1b[2J", "mal\u202elory", "alice (@mallory)"}, // sanitized still
	} {
		got := authorName(&proto.User{UserID: tc.id, Name: proto.Some(tc.name)}, true)
		if got.String() != tc.want || got.Width() > 64 {
			t.Errorf("%q of %q: %q (%d cells), want %q", tc.name, tc.id, got, got.Width(), tc.want)
		}
	}
	if got := authorName(&proto.User{UserID: "mallory", Name: proto.Some(long)}, false).String(); got != long {
		t.Errorf("no ID added: %q", got)
	}
}

// paddedNames are names padded with the blank U+2800, before, inside or
// after, that draw as shown does: the name of the other user, or their ID.
func paddedNames() map[string]struct {
	name, shown string
	other       client.Person
} {
	out := map[string]struct {
		name, shown string
		other       client.Person
	}{}
	vera := client.Person{UserID: "alice", Name: "Vera"}
	for _, n := range []int{58, 60, 200} {
		pad := strings.Repeat("\u2800", n)
		for what, tc := range map[string]struct {
			name, shown string
			other       client.Person
		}{
			"after":  {"alice" + pad, "alice", vera},
			"before": {pad + "alice", "alice", vera},
			"inside": {"Al" + pad + "Ice", "Al Ice", client.Person{UserID: "eve", Name: "Al Ice"}},
		} {
			out[fmt.Sprint(n, " ", what)] = tc
		}
	}
	return out
}

// N86 (docs/DESIGN.md §4.3): a name padded with U+2800 is told apart as the
// name without its padding is; one of U+2800 alone shows the user_id.
func TestN86_PaddedNameKeepsID(t *testing.T) {
	for what, tc := range paddedNames() {
		m := paneShell(Options{}, 100, 30)
		first := at(0, 9, 10)
		v := viewOf(
			rec{id: first, from: "mallory", name: tc.name, text: "first", reactions: map[string][]string{"mallory": {"👀"}}},
			rec{id: at(0, 9, 20), from: tc.other.UserID, name: tc.other.Name, text: "a reply",
				extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(first)}}})
		v.Names = map[string]string{"mallory": tc.name, tc.other.UserID: tc.other.Name}
		feed(m, serverMsg{0, v})
		s, want := plainScreen(m), tc.shown+" (@mallory)"
		if !strings.Contains(s, "│ "+want+"  09:10") || !strings.Contains(quoteRow(s), "↪ "+want+": first") {
			t.Errorf("%s: no %q:\n%s", what, want, s)
		}
		viewOn(t, m, first)
		if got := viewText(m); !strings.HasPrefix(got[0], want+"  ") || got[len(got)-1] != "👀 "+want {
			t.Errorf("%s: view %q", what, got)
		}
	}
	m := paneShell(Options{}, 100, 30)
	feed(m, serverMsg{0, viewOf(rec{id: at(0, 9, 10), from: "mallory", name: strings.Repeat("\u2800", 200), text: "hi"})})
	hasRow(t, m, "mallory  09:10")
}
