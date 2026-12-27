package client

import (
	"testing"
	"testing/synctest"
)

// wroteAs is a message of room a that records its author as uid, named name.
func wroteAs(id, uid, name string) string {
	return `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"a","from":{"user_id":"` + uid + `","name":"` + name + `"},"body":{"text":"hi"}}`
}

// N86: a user whose name only their messages give, in a room with no member
// list, counts by that name: a member who took it is told apart from them.
// Through the loop: the frames as a server sends them.
func TestN86_SenderNamedOnlyInMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"b","log_id":"101","latest_log_id":"101","members":[{"user_id":"mallory","name":"Alice"},{"user_id":"bo","name":"Bo"}]}]}`)
		c.Notify("message", wroteAs("102", "eve", "Alice"))
		x := peopleLater(h)
		if !x.IsMember("a", "eve") || x.NameOf("mallory") != "Alice" {
			t.Fatalf("the case is not built: eve counts in a %v, mallory is %q", x.IsMember("a", "eve"), x.NameOf("mallory"))
		}
		if !x.NameShared("mallory") {
			t.Error("mallory is named Alice, as eve's messages name her: not told apart")
		}
		if x.NameShared("bo") {
			t.Error("bo's name is no one else's")
		}
		if got := x.NameOf("eve"); got != "Alice" {
			t.Errorf("eve's name = %q, want the one her message records", got)
		}
	})
}

// N86: a sender the index counts already, whose newest message records
// another name, counts by the new one: the change marks a rebuild.
func TestN86_SenderRenamedInMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"b","log_id":"101","latest_log_id":"101","members":[{"user_id":"mallory","name":"Alice"}]}]}`)
		c.Notify("message", wroteAs("102", "eve", "Eve"))
		if x := peopleLater(h); !x.IsMember("a", "eve") || x.NameShared("mallory") {
			t.Fatalf("the case is not built: eve counts in a %v, mallory's name shared %v", x.IsMember("a", "eve"), x.NameShared("mallory"))
		}
		c.Notify("message", wroteAs("103", "eve", "Alice"))
		if x := peopleLater(h); !x.NameShared("mallory") {
			t.Errorf("eve's newest message names her Alice; the index has %q", x.NameOf("eve"))
		}
	})
}
