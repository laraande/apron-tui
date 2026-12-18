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
		case RowRemoved:
			parts = append(parts, fmt.Sprintf("removed(%d)", r.Count))
		case RowMemory:
			parts = append(parts, "memory")
		case RowNoHistoryTop:
			parts = append(parts, "nohistorytop")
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
	if mode != Direct || rowsString(rows) != "nohistorytop 9 10 20" {
		t.Errorf("mode %v rows %s", mode, rowsString(rows))
	}
	s.MarkNoHistory("r")
	s.ApplyMessage(msg(30, 30, "r"))
	if _, rows := s.View("r"); rowsString(rows) != "nohistorytop 9 10 20 nohistory 30" {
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
	if _, rows := s.View("r"); rowsString(rows) != "nohistorytop 20" {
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
	if _, rows := s.View("r"); rowsString(rows) != "nohistorytop 5 20" {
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
	if _, rows := s.View("r"); rowsString(rows) != "discarded start 40 50 60" {
		t.Errorf("after floor rows %s", rowsString(rows))
	}
}

// §12 M0 [P-M1], N36: a test moves an old message into a room whose tip
// starts later and finds it shown, by its snapshot's log_id, as an earlier
// message, at its message_id. It leaves the source room.
func TestN36_MovedMessageSortsByMessageID(t *testing.T) {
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
// The failed flag goes too: a later join starts as a new room (§6.4
// "Leaving"), in loading mode, not failed.
func TestResetRoomDropsMarks(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "r"))
	s.MarkNoHistory("r")
	s.MarkDiscarded("r")
	s.SetTracked("r", true)
	s.SetFailed("r", true)
	s.ResetRoom("r")
	if mode, rows := s.View("r"); mode != Loading || len(rows) != 0 {
		t.Errorf("mode %v rows %s", mode, rowsString(rows))
	}
	s.SetTracked("r", false)
	// Only the top row of a room on a server without history is left.
	if mode, rows := s.View("r"); mode != Direct || rowsString(rows) != "nohistorytop" {
		t.Errorf("mode %v rows %s", mode, rowsString(rows))
	}
}

// Clearing a flag of an unknown room creates no room.
func TestSetFlagsUnknownRoom(t *testing.T) {
	s := New(Config{})
	s.SetTracked("x", false)
	s.SetFailed("x", false)
	if _, ok := s.Room("x"); ok {
		t.Error("room created")
	}
}

// §12 M0: history.json floor-advances-with-old-message-id-retained, as a
// pane: message 700 is shown with F = 850, by its edit at 875, as an
// earlier message; 710 at 810 is gone.
func TestFloorAdvancesOldMessageShown(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("general", true)
	s.ApplyRoom(jsontext.Value(`{"room_id":"general","log_id":"600","latest_log_id":"900","history_log_id":"850"}`), FromFrame)
	for _, m := range []string{
		`{"message_id":"700","log_id":"800","room_id":"general","from":{"user_id":"alice"},"body":{"text":"old edit"}}`,
		`{"message_id":"700","log_id":"875","room_id":"general","from":{"user_id":"alice"},"body":{"text":"recent edit"}}`,
		`{"message_id":"710","log_id":"810","room_id":"general","from":{"user_id":"bob"},"body":{"text":"expired"}}`,
	} {
		s.ApplyMessage(jsontext.Value(m))
	}
	s.Cover("general", 850, 900)
	if _, rows := s.View("general"); rowsString(rows) != "start 700^" {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// An empty tip {x, x-1} (a first recovery with history_log_id null): live
// messages at or above x show; in failed mode the failure row is at x-1.
func TestEmptyTip(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	s.RaiseFloor("r", 100)
	s.Cover("r", 100, 99)
	s.ApplyMessage(msg(100, 100, "r"))
	s.ApplyMessage(msg(120, 120, "r"))
	if mode, rows := s.View("r"); mode != Covered || rowsString(rows) != "start 100 120" {
		t.Errorf("covered: mode %v rows %s", mode, rowsString(rows))
	}
	s.SetFailed("r", true)
	if _, rows := s.View("r"); rowsString(rows) != "start failure(99) 100 120" {
		t.Errorf("failed: rows %s", rowsString(rows))
	}
}

// A message moved into a closed older segment shows there as an earlier
// message; one whose message_id lies in a gap sorts after the gap row, and
// in failed mode one whose log_id is above C sorts above the failure row.
func TestEarlierPlacement(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	s.Cover("r", 10, 20)
	s.Cover("r", 50, 60)
	s.ApplyMessage(jsontext.Value(`{"message_id":"5","log_id":"15","room_id":"r","prev_room_id":"q","body":{}}`))
	s.ApplyMessage(msg(30, 55, "r"))
	s.ApplyMessage(msg(35, 70, "r"))
	_, rows := s.View("r")
	if rowsString(rows) != "older 5^ gap(21-49) 30^ 35^" {
		t.Errorf("rows %s", rowsString(rows))
	}
	for _, r := range rows {
		if (r.Kind == RowGap || r.Kind == RowOlder) && !r.Loadable {
			t.Errorf("%v row not loadable while tracked", r.Kind)
		}
	}
	s.SetFailed("r", true)
	if _, rows := s.View("r"); rowsString(rows) != "older 5^ gap(21-49) 30^ 35^ failure(60)" {
		t.Errorf("failed: rows %s", rowsString(rows))
	}
	// History went away: the room keeps its segments, open tip, and its
	// failure row (slice M2.4c B1); no row loads or retries.
	s.SetTracked("r", false)
	mode, rows := s.View("r")
	if mode != Failed || rowsString(rows) != "older 5^ gap(21-49) 30^ 35^ failure(60)" {
		t.Errorf("mode %v rows %s", mode, rowsString(rows))
	}
	for _, r := range rows {
		if r.Loadable {
			t.Errorf("%v row loadable while not tracked", r.Kind)
		}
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
			want = inCov(cov, id) || inCov(cov, m.Log)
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

// A second floor move leaves one discarded row, at the new floor; Trim drops
// marks whose position it cut.
func TestDiscardedMarkReplaced(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	for _, i := range []int{40, 90} {
		s.ApplyMessage(msg(i, i, "r"))
	}
	s.Cover("r", 30, 100)
	for _, f := range []LogID{35, 80} {
		s.RaiseFloor("r", f)
		s.Trim("r", f)
		s.MarkDiscarded("r")
	}
	if _, rows := s.View("r"); rowsString(rows) != "discarded start 90" {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// The no-history row shows in a room that is not tracked, also once it has
// a segment (slice M2.4c B3), is not repeated at one position, and goes
// when Trim cuts the message it follows.
func TestNoHistoryMark(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(20, 20, "r"))
	s.MarkNoHistory("r")
	s.MarkNoHistory("r")
	if _, rows := s.View("r"); rowsString(rows) != "nohistorytop 20 nohistory" {
		t.Errorf("repeated: rows %s", rowsString(rows))
	}
	s.Cover("r", 10, 30)
	if mode, rows := s.View("r"); mode != Covered || rowsString(rows) != "older 20 nohistory" {
		t.Errorf("covered: mode %v rows %s", mode, rowsString(rows))
	}
	s.ClearCoverage("r")
	s.Trim("r", 21)
	s.ApplyMessage(msg(30, 30, "r"))
	if _, rows := s.View("r"); rowsString(rows) != "nohistorytop 30" {
		t.Errorf("after trim: rows %s", rowsString(rows))
	}
}

// A segment that starts at the first log_id reached the start, with or
// without a floor.
func TestStartAtFirstLogID(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 50)
	if _, rows := s.View("r"); rowsString(rows) != "start" {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// inCov is the covered rule written out on its own, so the property test
// does not share coverage.holds with View: in a segment, or at or above the
// tip's Lo.
func inCov(cov []Segment, l LogID) bool {
	if l >= cov[len(cov)-1].Lo {
		return true
	}
	for _, g := range cov {
		if g.Lo <= l && l <= g.Hi {
			return true
		}
	}
	return false
}

// §3.5.4: a message records the message_id its reply_to names, bare or a
// snapshot, so the pane can quote the target; anything else names none.
func TestReplyTo(t *testing.T) {
	s := New(Config{})
	for _, c := range []struct {
		id    int
		reply string
		want  LogID
	}{
		{1, `{"message_id":"5"}`, 5},
		{2, `{"message_id":"6","log_id":"7","room_id":"r","body":{}}`, 6},
		{3, `null`, 0},
		{4, `{"message_id":"x"}`, 0},
		{5, `"5"`, 0},
		{6, `{}`, 0},
	} {
		s.ApplyMessage(jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"r","body":{},"reply_to":%s}`, c.id+10, c.id+10, c.reply)))
		m, _ := s.Message(LogID(c.id + 10))
		if m.ReplyTo != c.want {
			t.Errorf("reply_to %s: ReplyTo = %d, want %d", c.reply, m.ReplyTo, c.want)
		}
	}
	s.ApplyMessage(msg(30, 30, "r"))
	if m, _ := s.Message(30); m.ReplyTo != 0 {
		t.Errorf("no reply_to: ReplyTo = %d", m.ReplyTo)
	}
}

// The discarded row is above the start row also when a message shown by
// an earlier message_id comes next (the M2.2e spec review).
func TestDiscardedAboveStartAndEarlier(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	s.Cover("r", 1, 200)
	s.RaiseFloor("r", 100)
	s.Trim("r", 100)
	s.MarkDiscarded("r")
	s.ApplyMessage(msg(50, 150, "r")) // message 50, edited at 150
	s.ApplyMessage(msg(160, 160, "r"))
	if _, rows := s.View("r"); !strings.HasPrefix(rowsString(rows), "discarded start ") {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// Slice M2.4c B1: a failed room untracked with a segment stays Failed, its
// failure row not loadable (no retry); one without a segment is Direct. A
// completed recovery (SetFailed false) and ResetRoom end it, as before.
func TestFailedUntrackedStaysFailed(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	s.Cover("r", 10, 20)
	s.ApplyMessage(msg(15, 15, "r"))
	s.SetFailed("r", true)
	_, rows := s.View("r")
	if f := rows[len(rows)-1]; f.Kind != RowFailure || !f.Loadable {
		t.Fatalf("tracked: rows %s, last %+v", rowsString(rows), f)
	}
	s.SetTracked("r", false)
	mode, rows := s.View("r")
	if mode != Failed || rowsString(rows) != "older 15 failure(20)" {
		t.Fatalf("untracked: mode %v rows %s", mode, rowsString(rows))
	}
	if f := rows[len(rows)-1]; f.Loadable {
		t.Error("untracked failure row is loadable")
	}
	s.SetFailed("r", false)
	if mode := s.Mode("r"); mode != Covered {
		t.Errorf("recovered: mode %v", mode)
	}
	s.SetFailed("r", true)
	s.ResetRoom("r")
	if mode := s.Mode("r"); mode != Direct {
		t.Errorf("reset: mode %v", mode)
	}

	// No segment: Direct once untracked.
	s.SetTracked("n", true)
	s.SetFailed("n", true)
	if mode := s.Mode("n"); mode != Failed {
		t.Errorf("tracked, no segment: mode %v", mode)
	}
	s.SetTracked("n", false)
	if mode, rows := s.View("n"); mode != Direct || strings.Contains(rowsString(rows), "failure") {
		t.Errorf("untracked, no segment: mode %v rows %s", mode, rowsString(rows))
	}
}

// Slice M2.4c B3: the no-history row shows in every room that is not
// tracked, in Direct, Covered and Failed mode, and in none that is tracked.
func TestNoHistoryRowWhenUntracked(t *testing.T) {
	for _, tc := range []struct {
		name            string
		tracked, failed bool
		cover           bool
		want            string
	}{
		{"direct", false, false, false, "20 nohistory"},
		{"covered", false, false, true, "older 20 nohistory"},
		{"failed", false, true, true, "older 20 nohistory failure(30)"},
		{"tracked covered", true, false, true, "older 20"},
		{"tracked failed", true, true, true, "older 20 failure(30)"},
	} {
		s := New(Config{History: true})
		s.ApplyMessage(msg(20, 20, "r"))
		s.MarkNoHistory("r")
		if tc.cover {
			s.Cover("r", 10, 30)
		}
		s.SetFailed("r", tc.failed)
		// Set after the mark: B11 drops the marks of a room that becomes
		// tracked; this pins B3's filter on a mark set while tracked.
		s.room("r").mode.tracked = tc.tracked
		if _, rows := s.View("r"); rowsString(rows) != tc.want {
			t.Errorf("%s: rows %s, want %s", tc.name, rowsString(rows), tc.want)
		}
	}
}

// Slice M2.4c B11: SetTracked(true) drops the room's no-history marks, and
// they do not come back when it is untracked again.
func TestNoHistoryMarksGoWhenTracked(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyMessage(msg(20, 20, "r"))
	s.Cover("r", 10, 30)
	s.MarkNoHistory("r")
	if _, rows := s.View("r"); rowsString(rows) != "older 20 nohistory" {
		t.Fatalf("untracked: rows %s", rowsString(rows))
	}
	s.SetTracked("r", true)
	s.SetTracked("r", false)
	if _, rows := s.View("r"); rowsString(rows) != "older 20" {
		t.Errorf("tracked, then untracked again: rows %s", rowsString(rows))
	}
	// A later reconnect without history marks it anew.
	s.ApplyMessage(msg(25, 25, "r"))
	s.MarkNoHistory("r")
	if _, rows := s.View("r"); rowsString(rows) != "older 20 25 nohistory" {
		t.Errorf("marked anew: rows %s", rowsString(rows))
	}
}

// The "no history" row of a covered room sits at least at the top of its
// tip, so a read cursor on a message that moved out is still at or below
// it; it still draws after every message the room holds, and a repeated
// reconnect with nothing new adds no second row.
func TestMarkNoHistoryAtTipTop(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 10, 40)
	s.ApplyMessage(msg(20, 20, "r"))
	s.MarkNoHistory("r")
	s.MarkNoHistory("r")
	if _, rows := s.View("r"); rowsString(rows) != "older 20 nohistory" {
		t.Errorf("rows %s", rowsString(rows))
	}
	if !s.NoHistoryAfter("r", 40) || s.NoHistoryAfter("r", 41) {
		t.Error("row not at the tip's top, 40")
	}
	s.ApplyMessage(msg(50, 50, "r"))
	if _, rows := s.View("r"); rowsString(rows) != "older 20 nohistory 50" {
		t.Errorf("after a new message: rows %s", rowsString(rows))
	}
}

// The rule of TestMarkNoHistoryAtTipTop for a room with segments that is
// not covered or not untracked when marked: in failed mode the row ties
// with the failure row at C and draws above it, and a room still tracked
// at the reconnect (one without rooms, before it is untracked) keeps the
// row once untracked.
func TestMarkNoHistoryWithSegments(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("f", 10, 40)
	s.ApplyMessage(msg(20, 20, "f"))
	s.SetFailed("f", true)
	s.MarkNoHistory("f")
	if _, rows := s.View("f"); rowsString(rows) != "older 20 nohistory failure(40)" {
		t.Errorf("failed: rows %s", rowsString(rows))
	}
	if !s.NoHistoryAfter("f", 40) || s.NoHistoryAfter("f", 41) {
		t.Error("failed: row not at the tip's top, 40")
	}
	s.Cover("t", 10, 40)
	s.ApplyMessage(msg(22, 22, "t"))
	s.SetTracked("t", true)
	s.MarkNoHistory("t")
	s.SetTracked("t", false)
	if _, rows := s.View("t"); rowsString(rows) != "older 22 nohistory" {
		t.Errorf("tracked when marked: rows %s", rowsString(rows))
	}
	if !s.NoHistoryAfter("t", 40) {
		t.Error("tracked when marked: row not at the tip's top, 40")
	}
}
