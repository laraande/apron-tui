package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// tail watches its room when a listing names it as
// joined with no row, once until a RoomList shows it a row, and again when
// a later listing names it with no row; a RoomList alone never watches.
func TestTailerWatchesAgainWhenARoomListLacksItsRoom(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	var watched []string
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, want: "deploys",
		watch: func(id string) { watched = append(watched, id) }}
	row := func(ids ...string) client.RoomList {
		rl := client.RoomList{Listed: true}
		for _, id := range ids {
			rl.Rooms = append(rl.Rooms, client.RoomRow{Room: client.Room{ID: id}})
		}
		return rl
	}
	// Before the listing resolved the room: nothing to watch.
	tl.event(row("a"))
	if len(watched) != 0 {
		t.Fatalf("watched %v before the room is known", watched)
	}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "general"}, {ID: "z9", Title: "deploys"}}, NoRow: []string{"z9"}})
	tl.event(row("a")) // the same absence: no second watch
	if len(watched) != 1 {
		t.Fatalf("watched %v, want one", watched)
	}
	tl.event(row("a", "z9")) // the session gave it a row
	// A relisting cut it again: the listing names it with no row.
	tl.event(row("a"))
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "general"}, {ID: "z9", Title: "deploys"}}, NoRow: []string{"z9"}})
	tl.event(row("a"))
	if len(watched) != 2 || watched[1] != "z9" {
		t.Errorf("watched %v, want z9 again, once", watched)
	}
	// it left (its row went with no listing naming it): not watched.
	tl.event(row("a", "z9"))
	tl.event(row("a"))
	if len(watched) != 2 {
		t.Errorf("watched %v: a room that left is not watched", watched)
	}
	// A RoomList of a connection with no listing says nothing.
	tl.event(row("z9"))
	tl.event(client.RoomList{})
	if len(watched) != 2 {
		t.Errorf("watched %v after an unlisted RoomList", watched)
	}
}

// tail --resume of a room past the session's room limit: the first run
// watches it, gets it by itself and saves its position; the second finds it
// among the rooms with a saved position, which keep their rows, pages after
// the position and prints the message it missed; the checkpoint never
// passes it. A real session.
func TestTailResumePastRoomLimitPrintsMissedMessage(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	cfgs := make(chan client.Config, 2)
	opts := tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}, rooms: 3, cfgs: cfgs}
	var recs []string
	list := func(latest string) string {
		recs = nil
		for i := range 30 {
			title := fmt.Sprintf("Room%02d", i)
			if i == 5 {
				title = "Deploys"
			}
			l := "10"
			if i == 5 {
				l = latest
			}
			recs = append(recs, fmt.Sprintf(`{"room_id":"g%02d","title":%q,"log_id":"1","latest_log_id":"%s","history_log_id":"1"}`, i, title, l))
		}
		return `{"joined":[` + strings.Join(recs, ",") + `]}`
	}
	signIn := func(c *fakeserver.Conn, latest string, relist bool) {
		c.SendServer(tailServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
		c.Reply(c.Expect("room_list").ID, list(latest))
		if relist {
			// g05 is past the limit and has no saved position: tail watches
			// it, and the session asks for that one room.
			f := c.Expect("room_list")
			if !strings.Contains(string(f.Params), `"room_id":"g05"`) {
				t.Errorf("room_list %s, want g05 alone", f.Params)
			}
			c.Reply(f.ID, `{"joined":[`+recs[5]+`]}`)
		}
	}
	r := startTailWith(t, opts, "--resume", srv.URL, "#Deploys")
	c := srv.Accept()
	// Its watch of g05 builds no RoomView, which no pane would take (found
	// by the code review).
	if cfg := <-cfgs; !cfg.NoView {
		t.Error("tail's session builds RoomViews: NoView unset")
	}
	signIn(c, "10", true)
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("20", "20", "g05", `{"user_id":"bob"}`, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "g05", "20")
	r.cancel()
	r.wait(t)

	r = startTailWith(t, opts, "--resume", srv.URL, "#Deploys")
	c = srv.Accept()
	signIn(c, "40", false)
	hr := c.Expect("history")
	if !strings.Contains(string(hr.Params), `"room_id":"g05"`) || !strings.Contains(string(hr.Params), `"after":"21"`) {
		t.Errorf("history %s, want g05 after 21 (C0+1)", hr.Params)
	}
	c.Reply(hr.ID, `{"messages":[`+msg("30", "30", "g05", `{"user_id":"bob"}`, `,"body":{"text":"missed"}`)+
		`],"first_log_id":"21","last_log_id":"40","more":false,"latest_log_id":"40","history_log_id":"1"}`)
	waitFor(t, r.stdout, "missed")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "g05", "40")
	r.cancel()
	r.wait(t)
}

// a title that no joined room has, which tail takes as a room id
// it never joined, is not watched when a RoomList lacks it.
func TestTailerDoesNotWatchAnUnresolvedTitle(t *testing.T) {
	var eb syncBuf
	var watched []string
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: time.Now, loc: time.UTC, want: "nosuch",
		watch: func(id string) { watched = append(watched, id) }}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "general"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "a"}}}})
	tl.event(client.RoomList{Listed: true})
	if len(watched) != 0 {
		t.Errorf("watched %v, want none", watched)
	}
}

// tail --resume with no '#room' resumes only the joined rooms that got a
// row: one past the room limit is not recovered, so it is not counted.
// With '#room' the room it picks is watched, gets a row and is resumed.
func TestTailerResumeCountsOnlyRoomsWithARow(t *testing.T) {
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	joined := []client.Room{{ID: "a", Title: "general"}, {ID: "z9", Title: "deploys"}}
	for _, tc := range []struct{ want, line string }{
		{"", "tail: resuming 1 room from the positions saved by --resume=default\n"},
		{"deploys", "tail: resuming 1 room from the positions saved by --resume=default\n"},
	} {
		var eb syncBuf
		tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, want: tc.want,
			watch: func(string) {},
			res:   &resumer{name: "default", c0: map[string]map[string]proto.LogID{"ada": {"a": 5, "z9": 7}}, told: map[string]bool{}}}
		tl.event(client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"rooms", "history"}}})
		tl.event(client.SignedIn{You: proto.User{UserID: "ada"}})
		tl.event(client.StateChanged{State: client.Live})
		tl.event(client.RoomsListed{Joined: joined, NoRow: []string{"z9"}})
		if got := eb.String(); strings.Count(got, tc.line) != 1 {
			t.Errorf("want %q: not once %q:\n%s", tc.want, tc.line, got)
		}
	}
}

// tail --resume over two runs with the listing order reversed prints every
// log_id exactly once: the room that has a position keeps its row ahead of
// the rest, a room with no position prints live only and saves nothing.
func TestTailResumeTwoRunsPrintsEachOnce(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	opts := tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}, rooms: 3}
	list := func(reverse bool, latest string) string {
		var recs []string
		for i := range 30 {
			l := "10"
			if i == 0 {
				l = latest
			}
			recs = append(recs, fmt.Sprintf(`{"room_id":"g%02d","title":"Room%02d","log_id":"1","latest_log_id":"%s","history_log_id":"1"}`, i, i, l))
		}
		if reverse {
			slices.Reverse(recs)
		}
		return `{"joined":[` + strings.Join(recs, ",") + `]}`
	}
	signIn := func(c *fakeserver.Conn, reverse bool, latest string) {
		c.SendServer(tailServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
		c.Reply(c.Expect("room_list").ID, list(reverse, latest))
	}
	// Run 1: g00 has a row (first in the order); g20 has none.
	r := startTailWith(t, opts, "--resume", srv.URL)
	c := srv.Accept()
	signIn(c, false, "10")
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("20", "20", "g00", `{"user_id":"bob"}`, `,"body":{"text":"first"}`))
	c.Notify("message", msg("21", "21", "g20", `{"user_id":"bob"}`, `,"body":{"text":"second"}`))
	waitFor(t, r.stdout, "second")
	waitFor(t, r.stdout, "first")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "g00", "20")
	r.cancel()
	r.wait(t)
	out1 := r.stdout.String()
	// Run 2, reversed: g00 has a position, so it keeps its row though it is
	// last; g20 has none and is cut.
	r = startTailWith(t, opts, "--resume", srv.URL)
	c = srv.Accept()
	signIn(c, true, "30")
	hr := c.Expect("history")
	if !strings.Contains(string(hr.Params), `"room_id":"g00"`) || !strings.Contains(string(hr.Params), `"after":"21"`) {
		t.Errorf("history %s, want g00 after 21", hr.Params)
	}
	c.Reply(hr.ID, `{"messages":[`+msg("30", "30", "g00", `{"user_id":"bob"}`, `,"body":{"text":"third"}`)+
		`],"first_log_id":"21","last_log_id":"30","more":false,"latest_log_id":"30","history_log_id":"1"}`)
	waitFor(t, r.stdout, "third")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "g00", "30")
	c.Notify("message", msg("40", "40", "g20", `{"user_id":"bob"}`, `,"body":{"text":"fourth"}`))
	c.Notify("message", msg("41", "41", "g00", `{"user_id":"bob"}`, `,"body":{"text":"fifth"}`))
	waitFor(t, r.stdout, "fourth")
	waitFor(t, r.stdout, "fifth")
	r.cancel()
	r.wait(t)
	all := out1 + r.stdout.String()
	for _, w := range []string{"first", "second", "third", "fourth", "fifth"} {
		if n := strings.Count(all, w); n != 1 {
			t.Errorf("%q printed %d times over the two runs:\n%s", w, n, all)
		}
	}
}

// tail says once per listing how many rooms with a saved position still got
// no row: none when none wait, and neither the room '#room' names (by id or
// by title, resolved against the listing) nor a room --room filters out.
// Real runs: the counts come from the client's listing, with a room limit
// of 3, so the saved rooms past the third wait.
func TestTailerSaysHowManyRoomsWait(t *testing.T) {
	// g00..g02 have rows; g03 (title ops) and g04 (title deploys) are past
	// the limit.
	for _, tc := range []struct {
		name  string
		saved []string // rooms with a saved position, in listing order
		args  []string
		line  string // the waiting line, "" for none
	}{
		{"two wait", []string{"g00", "g01", "g02", "g03", "g04"}, nil, "tail: 2 rooms past the room limit wait; name one with '#room' to print it\n"},
		{"one waits", []string{"g00", "g01", "g02", "g03"}, nil, "tail: 1 room past the room limit waits; name one with '#room' to print it\n"},
		{"none past the limit", []string{"g00", "g01", "g02"}, nil, ""},
		{"the named room by id is the only one", []string{"g00", "g01", "g02", "g04"}, []string{"#g04"}, ""},
		{"the named room by title is the only one", []string{"g00", "g01", "g02", "g04"}, []string{"#deploys"}, ""},
		{"a room the name filters out is not counted", []string{"g00", "g01", "g02", "g03", "g04"}, []string{"#ops"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			state := filepath.Join(t.TempDir(), "state")
			dir, err := persist.EnsureServerDir(state, srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			var rooms []string
			for _, id := range tc.saved {
				rooms = append(rooms, `"`+id+`":{"checkpoint":"5"}`)
			}
			pre := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{` + strings.Join(rooms, ",") + `}}}}`
			if err := persist.WritePrivate(persist.TailFile(dir, "default"), []byte(pre)); err != nil {
				t.Fatal(err)
			}
			var recs []string
			for i := range 10 {
				title := fmt.Sprintf("Room%02d", i)
				switch i {
				case 3:
					title = "ops"
				case 4:
					title = "deploys"
				}
				recs = append(recs, fmt.Sprintf(`{"room_id":"g%02d","title":%q,"log_id":"1","latest_log_id":"5","history_log_id":"1"}`, i, title))
			}
			opts := tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}, rooms: 3}
			r := startTailWith(t, opts, append([]string{"--resume"}, append(tc.args, srv.URL)...)...)
			c := srv.Accept()
			c.SendServer(tailServer)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
			c.Reply(c.Expect("room_list").ID, `{"joined":[`+strings.Join(recs, ",")+`]}`)
			waitFor(t, r.stderr, "tail: live")
			r.cancel()
			r.wait(t)
			got := r.stderr.String()
			n := strings.Count(got, "past the room limit wait")
			if tc.line == "" && n != 0 || tc.line != "" && (n != 1 || !strings.Contains(got, tc.line)) {
				t.Errorf("want %q once, got %d lines:\n%s", tc.line, n, got)
			}
		})
	}
}
