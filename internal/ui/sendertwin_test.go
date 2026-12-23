package ui

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
)

// senderTwinIndex is an index that holds mallory, a member named Alice, and
// Bo, and knows eve, named Alice too, beside its people only, as it knows a
// sender of a room with no member list: here as a member past its cap,
// which it keeps the same way (PeopleIndex.extra).
var senderTwinIndex = sync.OnceValue(func() *client.PeopleIndex {
	ps := []client.Person{{UserID: "mallory", Name: "Alice"}, {UserID: "bo", Name: "Bo"}}
	for i := len(ps); i < client.MaxPeople; i++ {
		ps = append(ps, client.Person{UserID: fmt.Sprint("u", i)})
	}
	return client.NewPeopleIndex(append(ps, client.Person{UserID: "eve", Name: "Alice"}))
})

// checkSenderTwin checks that senderTwinIndex is what it says.
func checkSenderTwin(t *testing.T) *client.PeopleIndex {
	t.Helper()
	idx := senderTwinIndex()
	if _, ok := idx.ByID("eve"); ok || !idx.Holds("eve") || idx.NameOf("eve") != "Alice" {
		t.Fatal("eve is not known beside the people only: the case is not built")
	}
	return idx
}

// N86: a mention's name is left out when a user the index knows only as a
// sender has it, though they wrote nothing the pane holds.
func TestN86_MentionNameIsASenders(t *testing.T) {
	m := textPane(Options{}, 100, 30, checkSenderTwin(t),
		rec{id: at(4, 14, 30), from: "bo", name: "Bo", text: "ask @mallory or @bo now", mentions: []string{"mallory", "bo"}})
	hasRow(t, m, "ask @mallory or @bo now")
	m = textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: "mallory", Name: "Alice"}),
		rec{id: at(4, 14, 30), from: "bo", name: "Bo", text: "ask @mallory now", mentions: []string{"mallory"}})
	hasRow(t, m, "ask @mallory (Alice) now")
}

// N187: a typist whose name a user known only as a sender has is named by
// the user_id; a sender's own name never counts against them.
func TestN187_SenderHasTheTypistsName(t *testing.T) {
	m := typingShell(Options{}, 140, 20)
	publish(m, checkSenderTwin(t))
	for _, tc := range []struct {
		who  client.Typist
		want string
	}{
		{typist("mallory", "Alice"), " · @mallory is typing…"},
		{typist("eve", "Alice"), " · @eve is typing…"},
		{typist("bo", "Bo"), " · Bo is typing…"},
	} {
		typingNow(m, tc.who)
		if got := statusBar(m); !strings.Contains(got, tc.want) {
			t.Errorf("bar %q, want %q", got, tc.want)
		}
	}
}

// N86: the texts of /invite and /remove add the user_id to a name a user
// known only as a sender has.
func TestN86_InviteNameIsASenders(t *testing.T) {
	idx := checkSenderTwin(t)
	for verb, wait := range map[string]string{"/invite": "adding %s to #ops…", "/remove": "removing %s from #ops…"} {
		for user, name := range map[string]string{"mallory": "Alice (@mallory)", "bo": "Bo"} {
			m, _, _ := peopleShell()
			publish(m, idx)
			runYes(m, verb+" @"+user)
			if want := fmt.Sprintf(wait, name); noteText(m) != want {
				t.Errorf("%s @%s: %q, want %q", verb, user, noteText(m), want)
			}
		}
	}
}
