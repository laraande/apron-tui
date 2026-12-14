package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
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
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Ada")}}})
	feed(m, namedView(map[string]string{"ada": "Ada B", "x": "Ada"},
		rec{id: at(0, 9, 10), from: "ada", name: "Ada", text: "one"},
		rec{id: at(0, 9, 20), from: "x", name: "X", text: "two"}))
	s := plainScreen(m)
	for _, want := range []string{"Ada B  09:10", "Ada  09:20"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}
