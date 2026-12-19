package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// F39, C45: tail watches its room again when a later RoomList shows it with
// no row (a room_update refused it past the room limit), once for each
// change.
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
	tl.event(row("a"))       // a room_update refused it later
	tl.event(row("a"))
	if len(watched) != 2 || watched[1] != "z9" {
		t.Errorf("watched %v, want z9 again, once", watched)
	}
	// A RoomList of a connection with no listing says nothing.
	tl.event(row("z9"))
	tl.event(client.RoomList{})
	if len(watched) != 2 {
		t.Errorf("watched %v after an unlisted RoomList", watched)
	}
}

// F36, C42: tail --resume of a room past the session's room limit, which
// the store dropped, pages after its saved position and prints the message
// it missed; the checkpoint never passes it. A real session.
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
	signIn := func(c *fakeserver.Conn, latest string) {
		c.SendServer(tailServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
		c.Reply(c.Expect("room_list").ID, list(latest))
		// g05 is past the limit and older than what the store keeps: the
		// watch finds it dropped and lists again.
		c.Reply(c.Expect("room_list").ID, list(latest))
	}
	r := startTailWith(t, opts, "--resume", srv.URL, "#Deploys")
	c := srv.Accept()
	// Its watch of g05 builds no RoomView, which no pane would take (found
	// by the code review).
	if cfg := <-cfgs; !cfg.NoView {
		t.Error("tail's session builds RoomViews: NoView unset")
	}
	signIn(c, "10")
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("20", "20", "g05", `{"user_id":"bob"}`, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "g05", "20")
	r.cancel()
	r.wait(t)

	r = startTailWith(t, opts, "--resume", srv.URL, "#Deploys")
	c = srv.Accept()
	signIn(c, "40")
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
