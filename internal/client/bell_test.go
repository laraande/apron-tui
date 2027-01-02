package client

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// bellEvents collects the events so far: the Notify events in order, and the
// latest Unread per room.
func bellEvents(h *harness) ([]Notify, map[string]Unread) {
	var out []Notify
	reads := map[string]Unread{}
	for {
		synctest.Wait()
		read := 0
	pass:
		for {
			select {
			case e := <-h.events:
				read++
				switch e := e.(type) {
				case Notify:
					out = append(out, e)
				case Unread:
					e.Reset = false
					e.Epoch = 0 // TestN3_* check it
					reads[e.RoomID] = e
				}
			default:
				break pass
			}
		}
		if read == 0 {
			return out, reads
		}
	}
}

// edit is a later snapshot of message id, by user, mentioning mentions.
func edit(id, lg, room, user string, mentions ...string) string {
	b := `{"message_id":"` + id + `","log_id":"` + lg + `","room_id":"` + room + `","from":{"user_id":"` + user + `"},"body":{"text":"x"`
	if len(mentions) > 0 {
		b += `,"mentions":["` + mentions[0] + `"]`
	}
	return b + `}}`
}

// docs/DESIGN.md §8.11: a live creation not from you rings when it
// mentions you, replies to a message of yours, or is in a private room.
func TestNotifyLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		bellEvents(h)
		steps := []struct {
			name, raw string
			want      []Notify
		}{
			{"plain", from("110", "a", "bob"), []Notify{{RoomID: "a", Why: WhyJoined, UserID: "bob"}}},
			{"a mention", from("120", "a", "bob", "ada"), []Notify{{RoomID: "a", Why: WhyMention | WhyJoined, UserID: "bob"}}},
			{"your own, mentioning you", from("130", "a", "ada", "ada"), nil},
			{"your message", from("140", "a", "ada"), nil},
			{"a reply to yours", `{"message_id":"150","log_id":"150","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"140"},"body":{"text":"x"}}`, []Notify{{RoomID: "a", Why: WhyReply | WhyJoined, UserID: "bob"}}},
			{"a reply to bob's", `{"message_id":"160","log_id":"160","room_id":"a","from":{"user_id":"carol"},"reply_to":{"message_id":"110"},"body":{"text":"x"}}`, []Notify{{RoomID: "a", Why: WhyJoined, UserID: "carol"}}},
			{"a reply to one not held", `{"message_id":"170","log_id":"170","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"5"},"body":{"text":"x"}}`, []Notify{{RoomID: "a", Why: WhyJoined, UserID: "bob"}}},
			{"the mention again", from("120", "a", "bob", "ada"), nil},
			{"an edit that keeps the mention", edit("120", "180", "a", "bob", "ada"), nil},
			{"a tombstone", `{"message_id":"190","log_id":"190","room_id":"a","from":{"user_id":"bob"},"deleted":true,"body":{"mentions":["ada"]}}`, nil},
		}
		for _, s := range steps {
			c.Notify("message", s.raw)
			if got, _ := bellEvents(h); !slices.Equal(got, s.want) {
				t.Errorf("%s: %+v, want %+v", s.name, got, s.want)
			}
		}
	})
}

func TestNotifyPrivateRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(`{"room_id":"p","log_id":"1","title":"","private":true,"latest_log_id":"100","history_log_id":"1"}`), nil)
		hr := c.Take("history", `{"room_id":"p"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "p", "bob")))
		if got, _ := bellEvents(h); len(got) != 0 {
			t.Errorf("the first recovery rang: %+v", got)
		}
		c.Notify("message", from("110", "p", "bob"))
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "p", Why: WhyPrivate | WhyJoined, UserID: "bob"}}) {
			t.Errorf("private room: %+v", got)
		}
	})
}

// docs/DESIGN.md §8.11: records from a recovery never ring one by one; a
// recovery after the first that brought mentions rings once. What a
// buffer held during it counts with it, and in its counts (M4.5c, B4); a
// live message's event has none.
func TestN100_MissedRingsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "130", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Notify("message", from("140", "a", "bob", "ada"))
		c.Reply(hr.ID, page("110", "130", false, "130", "1", from("110", "a", "bob", "ada"), from("120", "a", "bob", "ada"), from("130", "a", "bob")))
		rings, reads := bellEvents(h)
		if !slices.Equal(rings, []Notify{{RoomID: "a", Why: WhyMention | WhyJoined, Missed: true, Messages: 4, Mentions: 3, Others: 1}}) {
			t.Errorf("rings: %+v", rings)
		}
		if u := reads["a"]; u.Mentions != 3 {
			t.Errorf("unread: %+v", u)
		}
		// A live message's event has no counts.
		c.Notify("message", from("145", "a", "bob", "ada"))
		if rings, _ := bellEvents(h); !slices.Equal(rings, []Notify{{RoomID: "a", Why: WhyMention | WhyJoined, UserID: "bob"}}) {
			t.Errorf("live: %+v", rings)
		}
		// Without mentions, a reconnect rings for the joined room only.
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "150", "1")), nil)
		hr = c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("150", "150", false, "150", "1", from("150", "a", "bob")))
		if rings, _ := bellEvents(h); !slices.Equal(rings, []Notify{{RoomID: "a", Why: WhyJoined, Missed: true, Messages: 1, Others: 1}}) {
			t.Errorf("no mentions: %+v", rings)
		}
		// An unread message deleted during the recovery is not taken off
		// the new ones.
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "170", "1")), nil)
		hr = c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("160", "170", false, "170", "1",
			`{"message_id":"150","log_id":"160","room_id":"a","from":{"user_id":"bob"},"deleted":true}`,
			from("170", "a", "bob", "ada")))
		if rings, _ := bellEvents(h); !slices.Equal(rings, []Notify{{RoomID: "a", Why: WhyMention, Missed: true, Messages: 1, Mentions: 1}}) {
			t.Errorf("one deleted meanwhile: %+v", rings)
		}
	})
}

// N99 (the user's decision for M2.2f2): a live edit that adds you to the
// mentions of a message already read rings, and counts as an unread
// mention until the room is read; the room opens at it.
func TestN99_EditMentionBelowRRingsAndIsUnread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", from("110", "a", "bob"))
		c.Notify("message", from("120", "a", "bob"))
		bellEvents(h)
		h.read("ada", "a", 120)
		c.Notify("message", edit("110", "130", "a", "bob", "ada"))
		rings, reads := bellEvents(h)
		if !slices.Equal(rings, []Notify{{RoomID: "a", Why: WhyMention, Edited: 110, UserID: "bob"}}) {
			t.Errorf("rings: %+v", rings)
		}
		if u := reads["a"]; u != (Unread{RoomID: "a", R: 120, Count: 1, Mentions: 1, Edited: 110, EditedMentions: 1}) {
			t.Errorf("after the edit: %+v", u)
		}
		// An edit that takes the mention away again: no longer unread.
		c.Notify("message", edit("110", "140", "a", "bob"))
		if _, reads := bellEvents(h); reads["a"] != (Unread{RoomID: "a", R: 120}) {
			t.Errorf("mention taken back: %+v", reads["a"])
		}
		c.Notify("message", edit("110", "150", "a", "bob", "ada"))
		bellEvents(h)
		// Drawn: read.
		h.s.ReadEdited("a", 110, h.epoch("a"))
		if _, reads := bellEvents(h); reads["a"] != (Unread{RoomID: "a", R: 120}) {
			t.Errorf("after Read: %+v", reads["a"])
		}
		// After R, an edit that adds the mention counts as any mention.
		c.Notify("message", from("160", "a", "bob"))
		c.Notify("message", edit("160", "170", "a", "bob", "ada"))
		rings, reads = bellEvents(h)
		want := []Notify{{RoomID: "a", Why: WhyJoined, UserID: "bob"}, {RoomID: "a", Why: WhyMention, Edited: 160, UserID: "bob"}}
		if !slices.Equal(rings, want) || reads["a"] != (Unread{RoomID: "a", R: 120, Count: 1, Mentions: 1}) {
			t.Errorf("after R: %+v %+v", rings, reads["a"])
		}
	})
}

// Found by the code and spec reviews: a message in the default room
// (no room_id) rings nothing: no pane or mark shows that room.
func TestNotifyDefaultRoomSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Notify("message", `{"message_id":"110","log_id":"110","from":{"user_id":"bob"},"body":{"text":"x","mentions":["ada"]}}`)
		if got, _ := bellEvents(h); len(got) != 0 {
			t.Errorf("the default room rang: %+v", got)
		}
	})
}

// A reply rings when its embedded reply_to snapshot says the message is
// yours, held as a row or not (found by the code review: the comment said
// otherwise).
func TestNotifyReplyToEmbeddedYours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Notify("message", `{"message_id":"110","log_id":"110","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"50","log_id":"50","room_id":"a","from":{"user_id":"ada"},"body":{"text":"old"}},"body":{"text":"x"}}`)
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "a", Why: WhyReply | WhyJoined, UserID: "bob"}}) {
			t.Errorf("reply to an embedded message of yours: %+v", got)
		}
	})
}

// M4.5c B3, B4 (found by the code review): a recovery's counts are of the
// messages themselves, not of how the room's counts moved, which still decide
// Why. An unread message that an edit made mention you is a mention and no new
// message. Where a ring goes, the unread ones deleted meanwhile take nothing
// off the counts. One that stopped counting between two pages and counts again
// is in the counts only where the room's count had fallen below its start.
func TestN100_MissedCountsEachMessage(t *testing.T) {
	edited := edit("150", "160", "p", "bob", "ada")
	deleted := `{"message_id":"150","log_id":"160","room_id":"p","from":{"user_id":"bob"},"deleted":true}`
	alsoDeleted := `{"message_id":"155","log_id":"165","room_id":"p","from":{"user_id":"bob"},"deleted":true}`
	moved := func(lg, room, prev, body string) string {
		return `{"message_id":"150","log_id":"` + lg + `","room_id":"` + room + `","prev_room_id":"` + prev + `","from":{"user_id":"bob"},"body":{"text":"x"` + body + `}}`
	}
	away, back := moved("160", "q", "p", ""), moved("170", "p", "q", "")
	plain, mention := []string{from("150", "p", "bob")}, []string{from("150", "p", "bob", "ada")}
	for _, tc := range []struct {
		name   string
		unread []string // when the connection drops
		page   []string
		page2  []string // a second page, if any
		want   Notify
	}{
		{"an edit alone", plain, []string{edited}, nil,
			Notify{Why: WhyMention, Mentions: 1}},
		{"an edit and a new message", plain, []string{edited, from("170", "p", "bob")}, nil,
			Notify{Why: WhyMention | WhyPrivate | WhyJoined, Messages: 1, Mentions: 1, Others: 1}},
		{"an edit, a new message and a new mention", plain, []string{edited, from("170", "p", "bob"), from("180", "p", "bob", "ada")}, nil,
			Notify{Why: WhyMention | WhyPrivate | WhyJoined, Messages: 2, Mentions: 2, Others: 1}},
		{"one deleted and two new", plain, []string{deleted, from("170", "p", "bob"), from("180", "p", "bob")}, nil,
			Notify{Why: WhyPrivate | WhyJoined, Messages: 2, Others: 2}},
		{"a mention deleted, a new one and two new", mention, []string{deleted, from("170", "p", "bob", "ada"), from("175", "p", "bob"), from("180", "p", "bob")}, nil,
			Notify{Why: WhyPrivate | WhyJoined, Messages: 3, Mentions: 1, Others: 2}},
		{"two deleted, a new mention and a new message", append(slices.Clone(plain), from("155", "p", "bob")),
			[]string{deleted, alsoDeleted, from("170", "p", "bob", "ada"), from("180", "p", "bob")}, nil,
			Notify{Why: WhyMention, Messages: 2, Mentions: 1, Others: 1}},
		{"one that counts again", plain, []string{away}, []string{back},
			Notify{Why: WhyPrivate | WhyJoined, Messages: 1, Others: 1}},
		{"one that counts again and a new mention", plain, []string{away}, []string{back, from("180", "p", "bob", "ada")},
			Notify{Why: WhyMention | WhyPrivate | WhyJoined, Messages: 2, Mentions: 1, Others: 1}},
		{"a mention that counts again", mention, []string{away}, []string{moved("170", "p", "q", `,"mentions":["ada"]`)},
			Notify{Why: WhyMention | WhyPrivate | WhyJoined, Messages: 1, Mentions: 1}},
		{"one that mentions you again", mention, []string{edit("150", "160", "p", "bob")}, []string{edit("150", "170", "p", "bob", "ada")},
			Notify{Why: WhyMention, Mentions: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := func(latest string) string {
					return `{"room_id":"p","log_id":"1","private":true,"latest_log_id":"` + latest + `","history_log_id":"1"}`
				}
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				connect(t, c, listing(p("100")), nil)
				hr := c.Take("history", `{"room_id":"p"}`)
				c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "p", "bob")))
				for _, raw := range tc.unread {
					c.Notify("message", raw)
				}
				bellEvents(h)
				c.Close()
				h.nextBackoff()
				c = srv.Accept()
				connect(t, c, listing(p("180")), nil)
				hr = c.Take("history", `{"room_id":"p"}`)
				if tc.page2 == nil {
					c.Reply(hr.ID, page("160", "180", false, "180", "1", tc.page...))
				} else {
					c.Reply(hr.ID, page("160", "165", true, "180", "1", tc.page...))
					hr = c.Take("history", `{"room_id":"p","after":"166"}`)
					c.Reply(hr.ID, page("166", "180", false, "180", "1", tc.page2...))
				}
				tc.want.RoomID, tc.want.Missed, tc.want.Private = "p", true, true
				if got, _ := bellEvents(h); !slices.Equal(got, []Notify{tc.want}) {
					t.Errorf("got %+v, want %+v", got, tc.want)
				}
			})
		})
	}
}

// The user's decision (M2.2f2 review): a room joined while running rings
// once when its first load ends, if it is private or mentions you.
func TestN100_JoinedRoomRingsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Notify("room_update", `{"joined":[{"room_id":"p","log_id":"200","private":true,"latest_log_id":"210","history_log_id":"200"}]}`)
		hr := c.Take("history", `{"room_id":"p"}`)
		c.Notify("message", from("220", "p", "bob"))
		c.Reply(hr.ID, page("210", "210", false, "210", "200", from("210", "p", "bob")))
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "p", Why: WhyPrivate | WhyJoined, Missed: true, Private: true, FirstLoad: true, Messages: 2, Others: 2}}) {
			t.Errorf("a private room joined: %+v", got)
		}
		c.Notify("room_update", `{"joined":[`+roomRec("q", "310", "300")+`]}`)
		hr = c.Take("history", `{"room_id":"q"}`)
		c.Reply(hr.ID, page("310", "310", false, "310", "300", from("310", "q", "bob")))
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "q", Why: WhyJoined, Missed: true, FirstLoad: true, Messages: 1, Others: 1}}) {
			t.Errorf("a public room joined, no mention: %+v", got)
		}
		c.Notify("room_update", `{"joined":[`+roomRec("r", "410", "400")+`]}`)
		hr = c.Take("history", `{"room_id":"r"}`)
		c.Reply(hr.ID, page("410", "410", false, "410", "400", from("410", "r", "bob", "ada")))
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "r", Why: WhyMention | WhyJoined, Missed: true, FirstLoad: true, Messages: 1, Mentions: 1}}) {
			t.Errorf("a public room joined, mentioning you: %+v", got)
		}
	})
}

// The user's decision (M2.2f2 review): a later recovery rings once for
// new messages in a private room, not only for mentions.
func TestN100_MissedPrivateRings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		p := func(latest string) string {
			return `{"room_id":"p","log_id":"1","private":true,"latest_log_id":"` + latest + `","history_log_id":"1"}`
		}
		connect(t, c, listing(p("100")), nil)
		hr := c.Take("history", `{"room_id":"p"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "p", "bob")))
		bellEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(p("110")), nil)
		hr = c.Take("history", `{"room_id":"p"}`)
		c.Reply(hr.ID, page("110", "110", false, "110", "1", from("110", "p", "bob")))
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "p", Why: WhyPrivate | WhyJoined, Missed: true, Private: true, Messages: 1, Others: 1}}) {
			t.Errorf("a private room after a reconnect: %+v", got)
		}
	})
}

// Found by the code and spec reviews: a recovery cut short by a
// connection without history does not leave a stale base, which rang
// again later for mentions that had rung live.
func TestN100_MissedNotStaleAfterUntrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "105", "1")), nil)
		c.Take("history", `{"room_id":"a"}`)
		bellEvents(h) // the recovery runs
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		// A server without history: the room's recovery stops.
		c.SendServer(roomsServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		c.Notify("message", from("110", "a", "bob", "ada"))
		if got, _ := bellEvents(h); !slices.Equal(got, []Notify{{RoomID: "a", Why: WhyMention | WhyJoined, UserID: "bob"}}) {
			t.Errorf("live, no history: %+v", got)
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "110", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("110", "110", false, "110", "1", from("110", "a", "bob", "ada")))
		for _, n := range bellEvents2(h) {
			if n.Why&WhyMention != 0 {
				t.Errorf("rang again for a mention that rang live: %+v", n)
			}
		}
	})
}

// The user's decision (M2.2f2 review): each edited mention stays unread
// until the UI says it drew that message (ReadEdited); a Read of the room
// does not clear it.
func TestN99_EditedMentionClearsOnlyWhenDrawn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		for _, id := range []string{"110", "120", "130"} {
			c.Notify("message", from(id, "a", "bob"))
		}
		bellEvents(h)
		h.read("ada", "a", 130)
		bellEvents(h)
		c.Notify("message", edit("110", "140", "a", "bob", "ada"))
		c.Notify("message", edit("120", "150", "a", "bob", "ada"))
		rings, reads := bellEvents(h)
		if len(rings) != 2 || rings[1].Edited != 120 || reads["a"] != (Unread{RoomID: "a", R: 130, Count: 2, Mentions: 2, Edited: 110, EditedMentions: 2}) {
			t.Fatalf("after two edits: %+v %+v", rings, reads["a"])
		}
		c.Notify("message", from("160", "a", "bob"))
		bellEvents(h)
		h.read("ada", "a", 160)
		if _, reads := bellEvents(h); reads["a"] != (Unread{RoomID: "a", R: 160, Count: 2, Mentions: 2, Edited: 110, EditedMentions: 2}) {
			t.Errorf("a Read cleared edited mentions: %+v", reads["a"])
		}
		h.s.ReadEdited("a", 110, h.epoch("a"))
		if _, reads := bellEvents(h); reads["a"] != (Unread{RoomID: "a", R: 160, Count: 1, Mentions: 1, Edited: 120, EditedMentions: 1}) {
			t.Errorf("110 drawn: %+v", reads["a"])
		}
		h.s.ReadEdited("a", 120, h.epoch("a"))
		if _, reads := bellEvents(h); reads["a"] != (Unread{RoomID: "a", R: 160}) {
			t.Errorf("120 drawn: %+v", reads["a"])
		}
	})
}

// Found by the code review: edited mentions are the user_id's they were
// made for; another user_id counts again without them.
func TestN99_EditedMentionsGoWithUserID(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{History: true}), userID: "ada", readsYou: "ada"}
	rs := st.newRead("a", 100, false, "test")
	st.editMention("a", 50)
	st.userID = "eve"
	var got []Unread
	(&Session{}).syncUnread(st, func(e Event) {
		if u, ok := e.(Unread); ok {
			u.Epoch = 0 // TestN3_* check it
			got = append(got, u)
		}
	})
	if len(rs.edited) != 0 {
		t.Errorf("edited kept for another user_id: %v", rs.edited)
	}
}

func bellEvents2(h *harness) []Notify { n, _ := bellEvents(h); return n }

// §4.5.3, the user's decision for M2.2f2 (as the web client's Pause): a
// mute of everything silences the bell until it ends or is cleared; a
// room's mute goes with the ring, for the UI to let mentions through;
// each sign-in drops the mutes kept (§4.5.4).
func TestNotifyMutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100On(t, statusServer, nil)
		bellEvents(h)
		c.Notify("status", `{"mute":60}`)
		c.Notify("message", from("110", "a", "bob", "ada"))
		if got := bellEvents2(h); len(got) != 0 {
			t.Errorf("paused: %+v", got)
		}
		time.Sleep(61 * time.Second)
		c.Notify("message", from("120", "a", "bob", "ada"))
		if got := bellEvents2(h); len(got) != 1 {
			t.Errorf("after the pause ended: %+v", got)
		}
		c.Notify("status", `{"mute":true}`)
		c.Notify("message", from("130", "a", "bob"))
		c.Notify("status", `{"mute":false}`)
		c.Notify("message", from("140", "a", "bob"))
		if got := bellEvents2(h); !slices.Equal(got, []Notify{{RoomID: "a", Why: WhyJoined, UserID: "bob"}}) {
			t.Errorf("paused, then resumed: %+v", got)
		}
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Notify("message", from("150", "a", "bob"))
		if got := bellEvents2(h); !slices.Equal(got, []Notify{{RoomID: "a", Why: WhyJoined, Muted: true, UserID: "bob"}}) {
			t.Errorf("room muted: %+v", got)
		}
		c.Notify("status", `{"mute":true}`)
		// A new sign-in drops the mutes; the server sends those in effect.
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectOn(t, c, statusServer, listing(roomRec("a", "150", "1")), nil)
		bellEvents(h)
		c.Notify("message", from("160", "a", "bob"))
		if got := bellEvents2(h); !slices.Equal(got, []Notify{{RoomID: "a", Why: WhyJoined, UserID: "bob"}}) {
			t.Errorf("after a sign-in: %+v", got)
		}
	})
}

// §4.5.1: a chosen dnd silences the bell, as a mute does.
func TestNotifyDND(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(statusServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "a", "bob")))
		bellEvents(h)
		c.Notify("message", from("110", "a", "bob", "ada"))
		if got := bellEvents2(h); len(got) != 0 {
			t.Errorf("dnd: %+v", got)
		}
	})
}

// Found by the re-check of the review fixes: dnd chosen or ended in
// another client comes as a user notification with you (§4.5.2).
func TestNotifyDNDChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100On(t, statusServer, nil)
		bellEvents(h)
		c.Notify("user", `{"you":{"user_id":"ada","status":"dnd"}}`)
		c.Notify("message", from("110", "a", "bob", "ada"))
		if got := bellEvents2(h); len(got) != 0 {
			t.Errorf("dnd chosen: %+v", got)
		}
		c.Notify("user", `{"you":{"user_id":"ada","status":"online"}}`)
		c.Notify("message", from("120", "a", "bob", "ada"))
		if got := bellEvents2(h); len(got) != 1 {
			t.Errorf("dnd ended: %+v", got)
		}
	})
}

// scopeEvents collects the events so far: the latest RoomScope per room,
// the Quiet events in order, and the latest Unread per room.
func scopeEvents(h *harness) (map[string]RoomScope, []Quiet, map[string]Unread) {
	scopes, reads := map[string]RoomScope{}, map[string]Unread{}
	var quiet []Quiet
	for {
		synctest.Wait()
		read := 0
	pass:
		for {
			select {
			case e := <-h.events:
				read++
				switch e := e.(type) {
				case RoomScope:
					scopes[e.RoomID] = e
				case Quiet:
					quiet = append(quiet, e)
				case Unread:
					e.Reset = false
					e.Epoch = 0 // TestN3_* check it
					reads[e.RoomID] = e
				}
			default:
				break pass
			}
		}
		if read == 0 {
			return scopes, quiet, reads
		}
	}
}

// The record of docs/DESIGN.md §8.11 (M2.2f4) counts each unread message
// once: a mention, else a reply to a message of yours, else the room's.
func TestUnreadReplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Notify("message", from("110", "a", "ada"))
		c.Notify("message", `{"message_id":"120","log_id":"120","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"110"},"body":{"text":"x"}}`)
		c.Notify("message", `{"message_id":"130","log_id":"130","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"110"},"body":{"text":"x","mentions":["ada"]}}`)
		c.Notify("message", `{"message_id":"140","log_id":"140","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"100"},"body":{"text":"x"}}`)
		_, _, reads := scopeEvents(h)
		if u := reads["a"]; u.Count != 3 || u.Mentions != 1 || u.Replies != 1 {
			t.Errorf("unread: %+v, want 3 with 1 mention and 1 reply", u)
		}
		h.read("ada", "a", 120)
		if _, _, reads := scopeEvents(h); reads["a"].Replies != 0 || reads["a"].Count != 2 {
			t.Errorf("read past the reply: %+v", reads["a"])
		}
		// Your message gone: a reply to it no longer counts as one.
		c.Notify("message", `{"message_id":"150","log_id":"150","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"110"},"body":{"text":"x"}}`)
		c.Notify("message", `{"message_id":"110","log_id":"160","room_id":"a","from":{"user_id":"ada"},"deleted":true}`)
		c.Notify("message", `{"message_id":"170","log_id":"170","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"110"},"body":{"text":"x"}}`)
		if _, _, reads := scopeEvents(h); reads["a"].Replies != 1 {
			t.Errorf("a reply to a deleted message: %+v, want only the one before", reads["a"])
		}
	})
}

// RoomScope says what a room is for notify_about, and is sent again when
// a mute changes it (§4.5.3).
func TestRoomScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connectOn(t, c, statusServer, listing(`{"room_id":"p","log_id":"1","title":"","private":true,"latest_log_id":"100","history_log_id":"1"}`), nil)
		hr := c.Take("history", `{"room_id":"p"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "p", "bob")))
		scopes, _, _ := scopeEvents(h)
		if got, want := scopes["p"], (RoomScope{RoomID: "p", Private: true, Joined: true}); got != want {
			t.Errorf("scope %+v, want %+v", got, want)
		}
		c.Notify("status", `{"room_id":"p","mute":true}`)
		c.Notify("message", from("110", "p", "bob"))
		if scopes, _, _ := scopeEvents(h); !scopes["p"].Muted {
			t.Errorf("muted: %+v", scopes["p"])
		}
		c.Notify("status", `{"room_id":"p","mute":false}`)
		c.Notify("message", from("120", "p", "bob"))
		if scopes, _, _ := scopeEvents(h); scopes["p"].Muted {
			t.Errorf("unmuted: %+v", scopes["p"])
		}
		c.Notify("status", `{"room_id":"p","mute":60}`)
		c.Notify("message", from("130", "p", "bob"))
		if sc, _, _ := scopeEvents(h); !sc["p"].MutedAt(time.Now()) || sc["p"].MutedAt(time.Now().Add(61*time.Second)) {
			t.Errorf("muted for a minute: %+v", sc["p"])
		}
	})
}

// Quiet follows dnd and a mute of everything (§4.5.1, §4.5.3), and a
// timed mute ends on its own.
func TestQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100On(t, statusServer, nil)
		if _, q, _ := scopeEvents(h); len(q) != 0 {
			t.Errorf("quiet at start: %+v", q)
		}
		c.Notify("user", `{"you":{"user_id":"ada","status":"dnd"}}`)
		c.Notify("message", from("110", "a", "bob"))
		c.Notify("user", `{"you":{"user_id":"ada","status":"online"}}`)
		c.Notify("message", from("120", "a", "bob"))
		if _, q, _ := scopeEvents(h); !slices.Equal(q, []Quiet{{On: true, DND: true}, {}}) {
			t.Errorf("dnd: %+v", q)
		}
		c.Notify("status", `{"mute":60}`)
		c.Notify("message", from("130", "a", "bob"))
		_, q, _ := scopeEvents(h)
		if len(q) != 1 || !q[0].At(time.Now()) || q[0].At(time.Now().Add(61*time.Second)) {
			t.Errorf("muted for a minute: %+v", q)
		}
		c.Notify("status", `{"mute":true}`)
		c.Notify("message", from("140", "a", "bob"))
		if _, q, _ := scopeEvents(h); !slices.Equal(q, []Quiet{{On: true, Paused: true}}) {
			t.Errorf("muted: %+v", q)
		}
		// Both at once, for the Preferences overlay (slice M2.2h1): dnd
		// outlasts a timed pause.
		c.Notify("status", `{"mute":60}`)
		c.Notify("user", `{"you":{"user_id":"ada","status":"dnd"}}`)
		c.Notify("message", from("150", "a", "bob"))
		_, q, _ = scopeEvents(h)
		if n := len(q); n == 0 || !q[n-1].DND || !q[n-1].Paused || !q[n-1].At(time.Now().Add(time.Hour)) {
			t.Errorf("dnd and paused: %+v", q)
		}
	})
}

// RoomScope follows a change of the room's record, and a turn where no
// record changed decodes none: sendScope runs for each room after each
// turn (the Pi budget; found by the code review).
func TestRoomScopeDecodesOnlyChanges(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{}), wasLive: true}
	s := &Session{}
	var scopes []RoomScope
	sync := func() {
		s.syncUnread(st, func(e Event) {
			if sc, ok := e.(RoomScope); ok {
				scopes = append(scopes, sc)
			}
		})
	}
	st.store.ApplyRoom([]byte(`{"room_id":"d","log_id":"1","title":"","private":false}`), store.FromFrame)
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	sync()
	work := st.recordWork
	for range 10 {
		sync()
	}
	if st.recordWork != work {
		t.Errorf("decoded %d records on turns without a change", st.recordWork-work)
	}
	st.store.ApplyRoom([]byte(`{"room_id":"d","log_id":"2","title":"","private":true}`), store.FromFrame)
	sync()
	if len(scopes) != 2 || scopes[0].Private || !scopes[1].Private {
		t.Errorf("scopes %+v, want public then private", scopes)
	}
}

// N102: a sign-in drops the mutes, and the server sends those in effect
// after the auth result (§4.5.4), with no end marker. Quiet and RoomScope
// keep their last values until the connection is Live, so a reconnect
// while muted does not show the counts for a moment.
func TestN102_MutesKeptOverSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100On(t, statusServer, nil)
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Notify("message", from("110", "a", "bob"))
		scopes, q, _ := scopeEvents(h)
		if !slices.Equal(q, []Quiet{{On: true, Paused: true}}) || !scopes["a"].Muted {
			t.Fatalf("muted: %+v %+v", q, scopes)
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectOn(t, c, statusServer, listing(roomRec("a", "110", "1")), func() {
			// Between the auth result and the listing: the mutes come.
			if scopes, q, _ := scopeEvents(h); len(q) != 0 || len(scopes) != 0 {
				t.Errorf("before the mutes came: quiet %+v, scopes %+v", q, scopes)
			}
			c.Notify("status", `{"mute":true}`)
			c.Notify("status", `{"room_id":"a","mute":true}`)
		})
		if scopes, q, _ := scopeEvents(h); len(q) != 0 || len(scopes) != 0 {
			t.Errorf("after the reconnect: quiet %+v, scopes %+v, want nothing new", q, scopes)
		}
		// Unmuted on the next sign-in: sent once Live.
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectOn(t, c, statusServer, listing(roomRec("a", "110", "1")), nil)
		if scopes, q, _ := scopeEvents(h); !slices.Equal(q, []Quiet{{}}) || scopes["a"].Muted {
			t.Errorf("unmuted: quiet %+v, scopes %+v", q, scopes)
		}
	})
}

// N100: a recovery rings once for mentions and new messages, not for
// replies (their target may not be held); the record (M2.2f4) still
// counts a recovered reply whose target is held (found by the spec
// review).
func TestN100_MissedReplyCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", from("105", "a", "ada"))
		bellEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "110", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("110", "110", false, "110", "1",
			`{"message_id":"110","log_id":"110","room_id":"a","from":{"user_id":"bob"},"reply_to":{"message_id":"105"},"body":{"text":"x"}}`))
		rings, reads := bellEvents(h)
		if !slices.Equal(rings, []Notify{{RoomID: "a", Why: WhyJoined, Missed: true, Messages: 1, Others: 1}}) {
			t.Errorf("rings: %+v, want no reply ring", rings)
		}
		if u := reads["a"]; u.Replies != 1 || u.Count != 1 {
			t.Errorf("unread: %+v, want the reply counted", u)
		}
	})
}

// N103: a timed room mute ends by the client's clock, counted from when
// the seconds arrived, with no event from the server; a mute: false
// before then ends it at once (§4.5.3).
func TestN103_TimedMuteEndsLocally(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connectOn(t, c, statusServer, listing(`{"room_id":"p","log_id":"1","title":"","private":true,"latest_log_id":"100","history_log_id":"1"}`), nil)
		hr := c.Take("history", `{"room_id":"p"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "p", "bob")))
		c.Notify("status", `{"room_id":"p","mute":60}`)
		c.Notify("message", from("110", "p", "bob"))
		sc, _, _ := scopeEvents(h)
		if end := time.Now().Add(time.Minute); !sc["p"].MutedUntil.Equal(end) || !sc["p"].MutedAt(end.Add(-time.Second)) || sc["p"].MutedAt(end) {
			t.Errorf("a minute from now: %+v", sc["p"])
		}
		c.Notify("status", `{"room_id":"p","mute":false}`)
		c.Notify("message", from("120", "p", "bob"))
		if sc, _, _ := scopeEvents(h); sc["p"].Muted {
			t.Errorf("mute: false: %+v", sc["p"])
		}
	})
}

// A thread whose record has a private of the wrong type is still a thread of
// its room, for the bell (parent, private) as for tracking (isThread).
func TestThreadWithMalformedPrivate(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	l := &loop{st: st, store: st.store}
	for _, r := range []string{
		`{"room_id":"p","log_id":"4","private":true}`,
		`{"room_id":"t","log_id":"5","parent_room_id":"p","private":"yes"}`,
		`{"private":"yes","room_id":"u","log_id":"5","parent_room_id":"p"}`,
		`{"room_id":"n","log_id":"6","parent_room_id":7}`,
	} {
		st.store.ApplyRoom(jsontext.Value(r), store.FromFrame)
	}
	for _, tt := range []struct {
		room, parent string
		private      bool
	}{{"p", "", true}, {"t", "p", true}, {"u", "p", true}, {"n", "", false}, {"unknown", "", false}} {
		if got := st.parent(tt.room); got != tt.parent {
			t.Errorf("parent(%q) = %q, want %q", tt.room, got, tt.parent)
		}
		if got := st.private(tt.room); got != tt.private {
			t.Errorf("private(%q) = %v, want %v", tt.room, got, tt.private)
		}
		if got := l.isThread(tt.room); got != (tt.parent != "") {
			t.Errorf("isThread(%q) = %v", tt.room, got)
		}
	}
}

// Slice M4.5a, C13 (B13, B14): the event of a live message and of an edit
// names the sender, by the newest user_id and the name the room shows: the
// kept one before the recorded one. A recovery's and a join's have no
// sender (TestN100_JoinedRoomRingsOnce checks which is which).
func TestNotifySender(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		bellEvents(h)
		named := func(id, lg, user, name string) string {
			return `{"message_id":"` + id + `","log_id":"` + lg + `","room_id":"a","from":{"user_id":"` + user + `","name":"` + name + `"},"body":{"text":"x","mentions":["ada"]}}`
		}
		sender := func(step, uid, name string) {
			t.Helper()
			got, _ := bellEvents(h)
			if len(got) != 1 || got[0].UserID != uid || got[0].Name != name || got[0].Missed || got[0].FirstLoad {
				t.Errorf("%s: %+v, want %q %q", step, got, uid, name)
			}
		}
		c.Notify("message", named("110", "110", "bob", "Bob"))
		sender("recorded", "bob", "Bob")
		c.Notify("user", `{"new":{"user_id":"bob","name":"Robert"}}`)
		c.Notify("message", named("120", "120", "bob", "Bob"))
		sender("kept", "bob", "Robert")
		c.Notify("message", named("130", "130", "cleo", "Cleo"))
		sender("another", "cleo", "Cleo")
		// An edit that adds you: the message's author.
		c.Notify("message", `{"message_id":"140","log_id":"140","room_id":"a","from":{"user_id":"dee","name":"Dee"},"body":{"text":"x"}}`)
		bellEvents(h)
		c.Notify("message", named("140", "150", "dee", "Dee"))
		sender("an edit", "dee", "Dee")
	})
}

// N87: the event names the sender by the account's newest user_id, and by
// its kept name, for a message and an edit recorded under the earlier one.
func TestN87_NotifySenderNewestID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", `{"message_id":"110","log_id":"110","room_id":"a","from":{"user_id":"ken","name":"Ken"},"body":{"text":"x"}}`)
		c.Notify("user", `{"new":{"user_id":"kenji","name":"Kenji"},"old":{"user_id":"ken"}}`)
		bellEvents(h)
		for _, m := range []struct{ id, log string }{{"120", "120"}, {"110", "130"}} {
			c.Notify("message", `{"message_id":"`+m.id+`","log_id":"`+m.log+`","room_id":"a","from":{"user_id":"ken","name":"Ken"},"body":{"text":"x","mentions":["ada"]}}`)
			if got, _ := bellEvents(h); len(got) != 1 || got[0].UserID != "kenji" || got[0].Name != "Kenji" {
				t.Errorf("message %s at %s: %+v, want kenji, Kenji", m.id, m.log, got)
			}
		}
	})
}

// N168: a sender whose complete object has no name is named by the name
// the message records; one whose name was cleared is not.
func TestN168_NotifySenderAbsentName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"carol"}]}`)
		bellEvents(h)
		say := func(id, want string) {
			t.Helper()
			c.Notify("message", `{"message_id":"`+id+`","log_id":"`+id+`","room_id":"a","from":{"user_id":"carol","name":"Carol"},"body":{"text":"x","mentions":["ada"]}}`)
			if got, _ := bellEvents(h); len(got) != 1 || got[0].UserID != "carol" || got[0].Name != want {
				t.Errorf("message %s: %+v, want the name %q", id, got, want)
			}
		}
		say("110", "Carol")
		c.Notify("user", `{"new":{"user_id":"carol","name":""}}`)
		say("120", "")
	})
}

// N100, M4.5a B13: a room you were added to while the connection was down
// is a join too: its first load is a FirstLoad, beside a room that was
// joined before, whose recovery is not.
func TestN100_JoinedWhileDisconnectedIsAFirstLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		bellEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "110", "1"), roomRec("n", "210", "200")), nil)
		for range 2 {
			hr := c.Expect("history")
			if strings.Contains(string(hr.Params), `"n"`) {
				c.Reply(hr.ID, page("210", "210", false, "210", "200", from("210", "n", "bob", "ada")))
			} else {
				c.Reply(hr.ID, page("110", "110", false, "110", "1", from("110", "a", "bob", "ada")))
			}
		}
		got, _ := bellEvents(h)
		first := map[string]bool{}
		for _, n := range got {
			if !n.Missed {
				t.Errorf("a live ring: %+v", n)
			}
			first[n.RoomID] = n.FirstLoad
		}
		if len(got) != 2 || first["a"] || !first["n"] {
			t.Errorf("rings: %+v, want a as missed and n as a first load", got)
		}
	})
}
