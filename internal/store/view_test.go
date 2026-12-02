package store

import (
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

// rowsString renders rows compactly: message ids ("^" marks an earlier
// message), and local rows by name.
func rowsString(rows []Row) string {
	var parts []string
	for _, r := range rows {
		switch r.Kind {
		case RowMessage:
			s := r.Msg.ID.String()
			if r.Earlier {
				s += "^"
			}
			parts = append(parts, s)
		case RowGap:
			parts = append(parts, fmt.Sprintf("gap(%d-%d)", r.From, r.To))
		case RowOlder:
			parts = append(parts, "older")
		case RowStart:
			parts = append(parts, "start")
		case RowDiscarded:
			parts = append(parts, "discarded")
		case RowFailure:
			parts = append(parts, fmt.Sprintf("failure(%d)", r.From))
		case RowNoHistory:
			parts = append(parts, "nohistory")
		}
	}
	return strings.Join(parts, " ")
}

// §12 M0 [V-P-1]: a room without a segment shows every delivered message
// homed in it, in message_id order; a snapshot that arrived only inside a
// reply_to is not a row.
func TestDirectModeShowsDelivered(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "r"))
	s.ApplyMessage(msg(9, 12, "r"))
	s.ApplyMessage(jsontext.Value(`{"message_id":"20","log_id":"20","room_id":"r","body":{},"reply_to":{"message_id":"5","log_id":"6","room_id":"r","body":{}}}`))
	mode, rows := s.View("r")
	if mode != Direct || rowsString(rows) != "9 10 20" {
		t.Errorf("mode %v rows %s", mode, rowsString(rows))
	}
	s.MarkNoHistory("r")
	s.ApplyMessage(msg(30, 30, "r"))
	if _, rows := s.View("r"); rowsString(rows) != "9 10 20 nohistory 30" {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// N25: an embedded snapshot installs, and wins or loses by the replay rule,
// but is a row only once delivered as a record of its own.
func TestN25_EmbeddedSnapshotIsNotARow(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(jsontext.Value(`{"message_id":"20","log_id":"20","room_id":"r","body":{},"reply_to":{"message_id":"5","log_id":"8","room_id":"r","body":{"text":"edited"}}}`))
	if m, ok := s.Message(5); !ok || m.Delivered || m.Log != 8 {
		t.Fatalf("embedded snapshot: %+v %v", m, ok)
	}
	if _, rows := s.View("r"); rowsString(rows) != "20" {
		t.Errorf("rows %s", rowsString(rows))
	}
	// The creation arrives later and loses to the edit, but delivers it.
	if !s.ApplyMessage(msg(5, 5, "r")) {
		t.Error("delivery of a known message reported no change")
	}
	m, _ := s.Message(5)
	if !m.Delivered || m.Log != 8 {
		t.Errorf("after delivery: %+v", m)
	}
	if _, rows := s.View("r"); rowsString(rows) != "5 20" {
		t.Errorf("rows %s", rowsString(rows))
	}
	// A newer embedded snapshot keeps it delivered.
	s.ApplyMessage(jsontext.Value(`{"message_id":"21","log_id":"21","room_id":"r","body":{},"reply_to":{"message_id":"5","log_id":"9","room_id":"r","body":{}}}`))
	if m, _ := s.Message(5); !m.Delivered || m.Log != 9 {
		t.Errorf("after newer embed: %+v", m)
	}
}

// §12 M0 [V-P-1]: failed mode with tip [50, 100] shows a delivered message
// at 130 and the failure row at 100; without a tip it shows every delivered
// message under the failure row.
func TestFailedMode(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	for _, i := range []int{40, 60, 90, 130} {
		s.ApplyMessage(msg(i, i, "r"))
	}
	if mode, rows := s.View("r"); mode != Loading || rows != nil {
		t.Errorf("mode %v rows %s", mode, rowsString(rows))
	}
	s.SetFailed("r", true)
	if mode, rows := s.View("r"); mode != Failed || rowsString(rows) != "failure(0) 40 60 90 130" {
		t.Errorf("no tip: mode %v rows %s", mode, rowsString(rows))
	}
	s.Cover("r", 50, 100)
	mode, rows := s.View("r")
	if mode != Failed || rowsString(rows) != "older 60 90 failure(100) 130" {
		t.Errorf("tip: mode %v rows %s", mode, rowsString(rows))
	}
	s.SetFailed("r", false)
	if mode, _ := s.View("r"); mode != Covered {
		t.Errorf("after recovery: mode %v", mode)
	}
}

// Covered mode: gap rows between segments, the older row above the oldest,
// the start row once the floor is reached, and the tip open at the top.
func TestCoveredModeRows(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	for _, i := range []int{10, 20, 30, 40, 50, 60} {
		s.ApplyMessage(msg(i, i, "r"))
	}
	s.Cover("r", 15, 25)
	s.Cover("r", 45, 50)
	if _, rows := s.View("r"); rowsString(rows) != "older 20 gap(26-44) 50 60" {
		t.Errorf("rows %s", rowsString(rows))
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"1","latest_log_id":"60","history_log_id":"12"}`), FromFrame)
	s.Trim("r", 12)
	s.Cover("r", 12, 14)
	if _, rows := s.View("r"); rowsString(rows) != "start 20 gap(26-44) 50 60" {
		t.Errorf("rows %s", rowsString(rows))
	}
	s.Cover("r", 26, 44)
	if _, rows := s.View("r"); rowsString(rows) != "start 20 30 40 50 60" {
		t.Errorf("merged rows %s", rowsString(rows))
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"1","latest_log_id":"60","history_log_id":"35"}`), FromFrame)
	s.Trim("r", 35)
	s.MarkDiscarded("r")
	if _, rows := s.View("r"); rowsString(rows) != "start discarded 40 50 60" {
		t.Errorf("after floor rows %s", rowsString(rows))
	}
}

// §12 M0 [P-M1]: a test moves an old message into a room whose tip starts
// later and finds it shown, by its snapshot's log_id, as an earlier message.
// It leaves the source room.
func TestMoveOldMessageIntoLaterTip(t *testing.T) {
	s := New(Config{History: true})
	for _, room := range []string{"a", "b"} {
		s.SetTracked(room, true)
	}
	s.ApplyMessage(msg(100, 100, "a"))
	s.Cover("a", 50, 150)
	s.Cover("b", 500, 600)
	s.ApplyMessage(msg(520, 520, "b"))
	if _, rows := s.View("b"); rowsString(rows) != "older 520" {
		t.Fatalf("rows %s", rowsString(rows))
	}
	// The move snapshot arrives as a history record of b (or live).
	moved := `{"message_id":"100","log_id":"610","room_id":"b","prev_room_id":"a","body":{}}`
	res := decodeHistory(t, `{"messages":[`+moved+`],"first_log_id":"610","last_log_id":"610","more":false,"latest_log_id":"610","history_log_id":"1"}`)
	if _, _, err := s.ApplyHistory(&res, proto.History{RoomID: "b", After: "601", Before: "610"}); err != nil {
		t.Fatal(err)
	}
	if _, rows := s.View("b"); rowsString(rows) != "older 100^ 520" {
		t.Errorf("b rows %s", rowsString(rows))
	}
	if _, rows := s.View("a"); rowsString(rows) != "older" {
		t.Errorf("a rows %s", rowsString(rows))
	}
	// A stale page of the source room cannot pull it back.
	s.ApplyMessage(msg(100, 100, "a"))
	if m, _ := s.Message(100); m.RoomID != "b" {
		t.Errorf("message pulled back to %q", m.RoomID)
	}
}

// ResetRoom drops the pane marks: their positions are in a log that is no
// longer the room's (N3) or a room the user left.
func TestResetRoomDropsMarks(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "r"))
	s.MarkNoHistory("r")
	s.MarkDiscarded("r")
	s.ResetRoom("r")
	if _, rows := s.View("r"); len(rows) != 0 {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// At most maxMarks marks are kept; the oldest go first.
func TestMarksBounded(t *testing.T) {
	s := New(Config{})
	for i := range maxMarks + 5 {
		s.ApplyMessage(msg(i+1, i+1, "r"))
		s.MarkNoHistory("r")
	}
	_, rows := s.View("r")
	n, first := 0, -1
	for i, r := range rows {
		if r.Kind == RowNoHistory {
			n++
			if first < 0 {
				first = i
			}
		}
	}
	if n != maxMarks || rows[first-1].Msg.ID != 6 {
		t.Errorf("%d marks, first after %v", n, rows[first-1].Msg.ID)
	}
}

// Property: whatever the records, segments, floor, and mode inputs, View
// shows only delivered messages homed in the room, each once; the covered
// rule decides which outside direct mode; rows are in position order; and a
// room with segments has exactly one older-or-start row, one gap row per
// pair of segments, and in failed mode one failure row.
func TestViewProperties(t *testing.T) {
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 3))
		s := New(Config{History: true})
		for range 30 {
			room := []string{"a", "b"}[rng.IntN(2)]
			id := 1 + rng.IntN(200)
			lg := id + rng.IntN(40)
			switch rng.IntN(8) {
			case 0, 1, 2:
				s.ApplyMessage(msg(id, lg, room))
			case 3:
				s.ApplyMessage(jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"body":{},"reply_to":{"message_id":"%d","log_id":"%d","room_id":%q,"body":{}}}`, lg+300, lg+300, room, id, lg, room)))
			case 4:
				s.Cover(room, LogID(id), LogID(id+rng.IntN(30)))
			case 5:
				if f := LogID(1 + rng.IntN(150)); s.RaiseFloor(room, f) {
					s.Trim(room, f)
					s.MarkDiscarded(room)
				}
			case 6:
				s.SetTracked(room, rng.IntN(3) > 0)
				s.SetFailed(room, rng.IntN(2) == 0)
			case 7:
				s.MarkNoHistory(room)
			}
		}
		for _, room := range []string{"a", "b"} {
			checkView(t, seed, s, room)
		}
	}
}

func checkView(t *testing.T, seed uint64, s *Store, room string) {
	t.Helper()
	mode, rows := s.View(room)
	cov := s.Segments(room)
	if mode == Loading {
		if rows != nil || len(cov) != 0 {
			t.Fatalf("seed %d: loading with rows or segments", seed)
		}
		return
	}
	seen := map[LogID]bool{}
	counts := map[RowKind]int{}
	for i, r := range rows {
		counts[r.Kind]++
		if i > 0 {
			a, b := rows[i-1].key, r.key
			if a.pos > b.pos || a.pos == b.pos && a.rank > b.rank {
				t.Fatalf("seed %d: rows out of order: %s", seed, rowsString(rows))
			}
		}
		if r.Kind != RowMessage {
			continue
		}
		m := r.Msg
		if !m.Delivered || m.RoomID != room || seen[m.ID] {
			t.Fatalf("seed %d: bad row %+v", seed, m)
		}
		seen[m.ID] = true
	}
	for id, m := range s.homed[room] {
		want := m.Delivered
		if want && mode != Direct && len(cov) > 0 {
			want = coverage(cov).holds(id) || coverage(cov).holds(m.Log)
		}
		if want != seen[id] {
			t.Fatalf("seed %d: mode %v message %d (log %d) shown %v, want %v; cov %v", seed, mode, id, m.Log, seen[id], want, cov)
		}
	}
	wantEnds, wantFail := 0, 0
	if len(cov) > 0 {
		wantEnds = 1
	}
	if mode == Failed {
		wantFail = 1
	}
	if counts[RowOlder]+counts[RowStart] != wantEnds || counts[RowGap] != max(len(cov)-1, 0) || counts[RowFailure] != wantFail {
		t.Fatalf("seed %d: mode %v cov %v rows %s", seed, mode, cov, rowsString(rows))
	}
}
