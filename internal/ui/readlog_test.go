package ui

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The read-state log (Server.ReadLog) says where the divider goes and
// from what: the last run's saved cursor as loaded, this run's R, the
// divider when the room opens, and each cursor saved. Ids only: no
// message text.
func TestReadLogDividerAndSaves(t *testing.T) {
	recs := make([]rec, 6)
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: "bob", text: "SECRET-" + string(rune('a'+i))}
	}
	saved, newest := store.LogID(recs[2].id), store.LogID(recs[5].id)
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": saved}}}
	var buf bytes.Buffer
	servers, ev := twoServers()
	servers[0].State = st
	servers[0].ReadLog = slog.New(slog.NewJSONHandler(&buf, nil))
	m := shellWith(Options{}, 100, 24, servers, ev...)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
	feed(m, serverMsg{0, viewOf(recs...)})
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest}})
	keys(m, "a") // in view: read, and saved

	var lines []map[string]any
	for _, s := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var l map[string]any
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			t.Fatalf("line %q: %v", s, err)
		}
		lines = append(lines, l)
	}
	has := func(msg string, want map[string]any) bool {
		for _, l := range lines {
			if l["msg"] != msg {
				continue
			}
			ok := true
			for k, v := range want {
				if l[k] != v {
					ok = false
				}
			}
			if ok {
				return true
			}
		}
		return false
	}
	for _, w := range []struct {
		msg  string
		want map[string]any
	}{
		{"saved", map[string]any{"room": "g", "r": float64(saved)}},
		{"divider", map[string]any{"room": "g", "why": "opened", "div": float64(saved), "r": float64(newest), "saved": float64(saved), "own": float64(0)}},
		{"state-save", map[string]any{"room": "g", "r": float64(newest)}},
	} {
		if !has(w.msg, w.want) {
			t.Errorf("no %s line with %v in:\n%s", w.msg, w.want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "SECRET") || strings.Contains(buf.String(), "bob") {
		t.Errorf("message text or a user in the log:\n%s", buf.String())
	}
}

// N128: the divider line says which message of yours it moved to, by id.
func TestReadLogDividerOwn(t *testing.T) {
	from := []string{"bob", "bob", "bob", "bob", "ada", "bob"}
	recs := make([]rec, len(from))
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: from[i], text: "m"}
	}
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": store.LogID(recs[2].id)}}}
	var buf bytes.Buffer
	servers, ev := twoServers()
	servers[0].State = st
	servers[0].ReadLog = slog.New(slog.NewJSONHandler(&buf, nil))
	m := shellWith(Options{}, 100, 24, servers, ev...)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
	feed(m, serverMsg{0, viewOf(recs...)})
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id)}})
	var found bool
	for _, s := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var l map[string]any
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			t.Fatalf("line %q: %v", s, err)
		}
		if l["msg"] == "divider" {
			found = true
			if l["own"] != float64(recs[4].id) || l["div"] != float64(recs[4].id) {
				t.Errorf("divider line %v, want own and div %d", l, recs[4].id)
			}
		}
	}
	if !found {
		t.Errorf("no divider line:\n%s", buf.String())
	}
}
