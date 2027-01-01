package store

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

func id(s string) LogID {
	l, err := proto.ParseLogID(s)
	if err != nil {
		panic(err)
	}
	return l
}

func decodeHistory(t testing.TB, raw string) proto.HistoryResult {
	t.Helper()
	res, err := proto.DecodeResult[proto.HistoryResult](jsontext.Value(raw))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

type historyCase struct {
	Name     string           `json:"name"`
	Room     jsontext.Value   `json:"room"`
	Messages []jsontext.Value `json:"messages"`
	History  *struct {
		Result jsontext.Value `json:"result"`
	} `json:"history"`
	Checkpoint string         `json:"checkpoint"`
	Floor      string         `json:"floor"`
	Assertions map[string]any `json:"assertions"`
}

// TestHistoryFixture runs protocol/tests/fixtures/history.json.
func TestHistoryFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(fixtures, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Cases []historyCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) != 5 {
		t.Fatalf("%d cases, want 5", len(fx.Cases))
	}
	for _, c := range fx.Cases {
		t.Run(c.Name, func(t *testing.T) { runHistoryCase(t, c) })
	}
}

func runHistoryCase(t *testing.T, c historyCase) {
	a := c.Assertions
	if c.Room == nil {
		// Checkpoint cases: a tip ending at the checkpoint, then the floor.
		s := New(Config{History: true})
		cp, f := id(c.Checkpoint), id(c.Floor)
		s.Cover("r", cp-10, cp)
		s.raiseFloor("r", s.room("r"), f)
		s.Trim("r", f)
		segs := s.Segments("r")
		// A resume pages forward from max(C + 1, F) (§4.3.5 step 3).
		restart := len(segs) == 0
		if want := a["restart"].(bool); restart != want {
			t.Fatalf("restart = %v, want %v (segments %v)", restart, want, segs)
		}
		after := f
		if !restart {
			after = max(segs[len(segs)-1].Hi+1, f)
		}
		if got := after.String(); got != a["forward_recovery_after"] {
			t.Errorf("after = %s, want %v", got, a["forward_recovery_after"])
		}
		if want, ok := a["rebuild_from"]; ok && s.room("r").floor.String() != want {
			t.Errorf("rebuild from %s, want %v", s.room("r").floor, want)
		}
		return
	}
	s := New(Config{History: true})
	for _, m := range c.Messages {
		s.ApplyMessage(m)
	}
	if !s.ApplyRoom(c.Room, FromFrame) {
		t.Fatal("room record not applied")
	}
	var rec struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(c.Room, &rec); err != nil {
		t.Fatal(err)
	}
	room := rec.RoomID
	before := s.room(room).floor
	s.Trim(room, before) // docs/DESIGN.md §6.4 step 6: F grew
	res := decodeHistory(t, string(c.History.Result))
	info, _ := s.Room(room)
	req := proto.History{RoomID: room, Before: info.Latest.String()}
	p, grew, err := s.ApplyHistory(&res, req)
	if err != nil {
		t.Fatal(err)
	}
	if grew {
		s.Trim(room, p.Bound)
	}
	info, _ = s.Room(room)
	if v, ok := a["latest_log_id"]; ok && info.Latest.String() != v {
		t.Errorf("latest = %s, want %v", info.Latest, v)
	}
	if v, ok := a["effective_lower_bound"]; ok && info.Floor.String() != v {
		t.Errorf("floor = %s, want %v", info.Floor, v)
	}
	if a["floor_is_monotonic"] == true && info.Floor < before {
		t.Errorf("floor fell from %s to %s", before, info.Floor)
	}
	if a["empty"] == true && len(s.homed[room]) != 0 {
		t.Errorf("room has %d messages, want none", len(s.homed[room]))
	}
	if want, ok := a["retained_message_ids"].([]any); ok {
		var got []any
		for _, m := range sortedMsgs(s, room) {
			got = append(got, m.ID.String())
		}
		if !equalAny(got, want) {
			t.Errorf("retained %v, want %v", got, want)
		}
	}
	for _, d := range anySlice(a["discarded_log_ids"]) {
		for _, m := range s.homed[room] {
			if m.Log.String() == d {
				t.Errorf("snapshot at %s kept", d)
			}
		}
	}
}

func anySlice(v any) []string {
	var out []string
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			out = append(out, x.(string))
		}
	}
	return out
}

func equalAny(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// page builds a history result with the given bounds and more.
func page(first, last string, more bool) proto.HistoryResult {
	r := proto.HistoryResult{
		More:         proto.Some(more),
		LatestLogID:  proto.Some("900"),
		HistoryLogID: proto.Some("1"),
	}
	if first != "" {
		r.FirstLogID = proto.Some(first)
	}
	if last != "" {
		r.LastLogID = proto.Some(last)
	}
	return r
}

// TestValidatePage is the table of docs/DESIGN.md §12 M0 [P-m2, V-P-2].
func TestValidatePage(t *testing.T) {
	fwd := proto.History{RoomID: "r", After: "101", Before: "500"}
	back := proto.History{RoomID: "r", Before: "500"}
	tests := []struct {
		name string
		res  proto.HistoryResult
		req  proto.History
		ok   bool
	}{
		{"forward one record at after", page("101", "101", true), fwd, true},
		{"forward more at before", page("200", "500", true), fwd, false},
		{"forward more past before", page("200", "600", true), fwd, false},
		{"forward more below after", page("90", "100", true), fwd, false},
		{"forward last page", page("400", "500", false), fwd, true},
		{"forward empty", page("", "", false), fwd, true},
		{"backward newest page of a busy room", page("300", "500", true), back, true},
		{"backward past before", page("300", "501", true), back, false},
		{"backward past before, no more", page("300", "501", false), back, false},
		{"first without last", page("300", "", false), back, false},
		{"last without first", page("", "300", false), back, false},
		{"first above last", page("301", "300", false), back, false},
		{"more without bounds", page("", "", true), back, false},
		{"more without bounds, forward", page("", "", true), fwd, false},
		{"bad bound", page("0300", "400", false), back, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ValidatePage(&tt.res, tt.req)
			if (err == nil) != tt.ok {
				t.Errorf("err = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

// TestValidatePageShape covers the shape rules of docs/DESIGN.md §6.5 on
// whole results, as a server would send them.
func TestValidatePageShape(t *testing.T) {
	tests := []struct {
		raw string
		ok  bool
	}{
		{`{"more":false,"latest_log_id":"5","history_log_id":"1"}`, true},
		{`{"more":false,"latest_log_id":"5","history_log_id":null}`, true},
		{`{"latest_log_id":"5","history_log_id":"1"}`, false},
		{`{"more":null,"latest_log_id":"5","history_log_id":"1"}`, false},
		{`{"more":false,"history_log_id":"1"}`, false},
		{`{"more":false,"latest_log_id":"x","history_log_id":"1"}`, false},
		{`{"more":false,"latest_log_id":"5"}`, false},
		{`{"more":false,"latest_log_id":"5","history_log_id":"0"}`, false},
		{`{"more":false,"latest_log_id":"5","history_log_id":"1","messages":null}`, false},
		{`{"more":false,"latest_log_id":"5","history_log_id":"1","first_log_id":null,"last_log_id":null}`, false},
	}
	for _, tt := range tests {
		res, err := proto.DecodeResult[proto.HistoryResult](jsontext.Value(tt.raw))
		if err == nil {
			_, err = ValidatePage(&res, proto.History{})
		}
		if (err == nil) != tt.ok {
			t.Errorf("%s: err = %v, want ok = %v", tt.raw, err, tt.ok)
		}
	}
	for _, raw := range []string{
		`{"more":"yes","latest_log_id":"5","history_log_id":"1"}`,
		`{"more":false,"latest_log_id":"5","history_log_id":"1","rooms":{}}`,
	} {
		if _, err := proto.DecodeResult[proto.HistoryResult](jsontext.Value(raw)); err == nil {
			t.Errorf("%s decoded", raw)
		}
	}
}

// N24: the forward rule is never applied to a backward page; the newest
// page of a room with more than limit changes ends at before with more.
func TestN24_BackwardNewestPageWithMoreIsValid(t *testing.T) {
	res := page("401", "500", true)
	if _, err := ValidatePage(&res, proto.History{Before: "500"}); err != nil {
		t.Errorf("newest page rejected: %v", err)
	}
	if _, err := ValidatePage(&res, proto.History{After: "401", Before: "500"}); err == nil {
		t.Error("forward page ending at before with more accepted")
	}
}

// N24: a backward page is invalid only past its requested before.
func TestN24_BackwardPagePastBeforeIsInvalid(t *testing.T) {
	res := page("401", "501", false)
	if _, err := ValidatePage(&res, proto.History{Before: "500"}); err == nil {
		t.Error("backward page past before accepted")
	}
}

// An invalid page applies nothing.
func TestApplyHistoryInvalidAppliesNothing(t *testing.T) {
	s := New(Config{})
	res := decodeHistory(t, `{"messages":[{"message_id":"5","log_id":"5","room_id":"r"}],"first_log_id":"6","last_log_id":"5","more":false,"latest_log_id":"9","history_log_id":"7"}`)
	if _, _, err := s.ApplyHistory(&res, proto.History{RoomID: "r"}); err == nil {
		t.Fatal("accepted")
	}
	if _, ok := s.Message(5); ok {
		t.Error("message applied")
	}
	if info, _ := s.Room("r"); info.Floor != 0 {
		t.Error("floor moved")
	}
}

// N5: once the floor is known, message and reaction records below it are
// ignored, memberships are not, and the floor never falls.
func TestN5_RecordsBelowFloorIgnored(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"100","latest_log_id":"300","history_log_id":"200"}`), FromFrame)
	if s.ApplyMessage(jsontext.Value(`{"message_id":"150","log_id":"150","room_id":"r","body":{}}`)) {
		t.Error("message below floor applied")
	}
	if s.ApplyReactions(jsontext.Value(`{"log_id":"150","message_id":"120","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["x"]}]}`)) {
		t.Error("reaction set below floor applied")
	}
	if !s.ApplyMembership(jsontext.Value(`{"log_id":"150","room_id":"r","members":[{"user":{"user_id":"a"},"joined":true}]}`)) {
		t.Error("membership below floor ignored")
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"100","latest_log_id":"300","history_log_id":"50"}`), FromFrame)
	if info, _ := s.Room("r"); info.Floor != 200 {
		t.Errorf("floor = %d, want 200", info.Floor)
	}
	// A message whose winning snapshot is at or above the floor stays.
	s.ApplyMessage(jsontext.Value(`{"message_id":"190","log_id":"250","room_id":"r","body":{}}`))
	s.Trim("r", 200)
	if _, ok := s.Message(190); !ok {
		t.Error("message with an old id and a new snapshot trimmed")
	}
}

// N2: a room record without log_id always replaces; with history the
// server error is logged.
func TestN2_RoomRecordWithoutLogIDReplaces(t *testing.T) {
	for _, hist := range []bool{false, true} {
		var buf bytes.Buffer
		s := New(Config{History: hist, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
		s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"100","title":"A"}`), FromFrame)
		if !s.ApplyRoom(jsontext.Value(`{"room_id":"r","title":"B"}`), FromFrame) {
			t.Fatal("not applied")
		}
		info, _ := s.Room("r")
		if !strings.Contains(string(info.Record), `"B"`) || info.Log != 0 {
			t.Errorf("record = %s, log %d", info.Record, info.Log)
		}
		logged := strings.Contains(buf.String(), "without log_id")
		if logged != hist {
			t.Errorf("history=%v: logged = %v", hist, logged)
		}
		// null counts as absent.
		if !s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":null,"title":"N"}`), FromFrame) {
			t.Error("record with log_id null not applied")
		}
		// Then a record with a log_id replaces it in turn.
		s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"50","title":"C"}`), FromFrame)
		if info, _ := s.Room("r"); !strings.Contains(string(info.Record), `"C"`) {
			t.Errorf("record = %s", info.Record)
		}
	}
}

// Delivery fields are not part of the record: history's are ignored, a
// frame's latest value applies, and an absent one changes nothing (§4.2,
// §4.3.3).
func TestRoomDeliveryFields(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"100","latest_log_id":"300","history_log_id":"200","member_count":7}`), FromFrame)
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"110","latest_log_id":"900","history_log_id":"800"}`), FromHistory)
	info, _ := s.Room("r")
	if info.Latest != 300 || info.Floor != 200 || info.MemberCount != 7 || info.Log != 110 {
		t.Errorf("info = %+v", info)
	}
	if strings.Contains(string(info.Record), "latest_log_id") || strings.Contains(string(info.Record), "member_count") {
		t.Errorf("delivery fields kept in record %s", info.Record)
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"120"}`), FromFrame)
	if info, _ := s.Room("r"); info.Latest != 300 || info.MemberCount != 7 {
		t.Errorf("absent delivery field changed state: %+v", info)
	}
	// history_log_id null: the bound is latest_log_id + 1 of the same frame.
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"130","latest_log_id":"1000","history_log_id":null}`), FromFrame)
	if info, _ := s.Room("r"); info.Floor != 1001 || info.Head != 1000 {
		t.Errorf("info = %+v", info)
	}
}

func TestInvalidRecordsDropped(t *testing.T) {
	s := New(Config{})
	for _, raw := range []string{
		`[]`, `{"message_id":"0100","log_id":"100"}`, `{"message_id":"100","log_id":"99"}`,
		`{"message_id":"100","log_id":"100","room_id":"a b"}`, `{"message_id":"100"}`,
	} {
		if s.ApplyMessage(jsontext.Value(raw)) {
			t.Errorf("message %s applied", raw)
		}
	}
	for _, raw := range []string{`{"room_id":""}`, `{"room_id":"r","log_id":"x"}`, `{"room_id":"r","log_id":5}`} {
		if s.ApplyRoom(jsontext.Value(raw), FromFrame) {
			t.Errorf("room %s applied", raw)
		}
	}
	for _, raw := range []string{`{"log_id":"1","room_id":"r","members":[{"user":{"user_id":"a"}}]}`, `{"log_id":"1","room_id":"r","members":[{"user":{},"joined":true}]}`, `{"log_id":"x","room_id":"r"}`} {
		if s.ApplyMembership(jsontext.Value(raw)) {
			t.Errorf("membership %s applied", raw)
		}
	}
	for _, raw := range []string{`{"log_id":"1","message_id":"1","reactions":[{"from":{},"emojis":["x"]}]}`, `{"log_id":"1","message_id":"x"}`} {
		if s.ApplyReactions(jsontext.Value(raw)) {
			t.Errorf("reactions %s applied", raw)
		}
	}
}

// N32: a snapshot whose log_id is below its message_id breaks §2.2 and is
// dropped; Trim relies on log_id >= message_id.
func TestN32_SnapshotBelowMessageIDDropped(t *testing.T) {
	s := New(Config{})
	if s.ApplyMessage(jsontext.Value(`{"message_id":"100","log_id":"99","room_id":"r","body":{}}`)) {
		t.Error("applied")
	}
	if _, ok := s.Message(100); ok {
		t.Error("installed")
	}
}

// N34: an embedded reply_to snapshot below its room's floor still installs:
// it is a quote, not a row, and the server sent its content.
func TestN34_EmbeddedSnapshotBelowFloorInstalls(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"5","latest_log_id":"600","history_log_id":"400"}`), FromFrame)
	s.ApplyMessage(jsontext.Value(`{"message_id":"600","log_id":"600","room_id":"r","body":{},"reply_to":{"message_id":"100","log_id":"100","room_id":"r","body":{"text":"q"}}}`))
	if m, ok := s.Message(100); !ok || m.Delivered {
		t.Errorf("quote target: %+v %v", m, ok)
	}
	if s.ApplyMessage(msg(100, 100, "r")) {
		t.Error("delivered record below the floor applied")
	}
}

// N35: members: null is not a list; a list without member_count is not
// truncated, so an earlier count no longer applies.
func TestN35_MemberCount(t *testing.T) {
	s := New(Config{})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":[{"user_id":"a"}],"member_count":5000}`), FromFrame)
	if info, _ := s.Room("r"); info.MemberCount != 5000 {
		t.Errorf("count = %d", info.MemberCount)
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":null}`), FromFrame)
	if ms, _ := s.Members("r"); len(ms) != 1 {
		t.Errorf("members: null changed the list: %v", ms)
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":[{"user_id":"a"},{"user_id":"b"}]}`), FromFrame)
	if info, _ := s.Room("r"); info.MemberCount != -1 {
		t.Errorf("count = %d, want absent", info.MemberCount)
	}
	// The same list again is no change.
	if s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":[{"user_id":"a"},{"user_id":"b"}]}`), FromFrame) {
		t.Error("same frame reported a change")
	}
}

// N35: a list whose member_count is no number clears the count, as one
// without it does; a count that is no number without a list changes nothing.
func TestN35_BadMemberCount(t *testing.T) {
	for _, bad := range []string{`null`, `"7"`, `-1`, `1.5`, `{}`} {
		s := New(Config{})
		s.ApplyRoom(jsontext.Value(`{"room_id":"r","latest_log_id":"10","members":[{"user_id":"a"}],"member_count":3214}`), FromFrame)
		s.ApplyRoom(jsontext.Value(`{"room_id":"r","latest_log_id":"20","member_count":`+bad+`}`), FromFrame)
		if info, _ := s.Room("r"); info.MemberCount != 3214 {
			t.Errorf("%s without a list: count = %d, want 3214", bad, info.MemberCount)
		}
		s.ApplyRoom(jsontext.Value(`{"room_id":"r","latest_log_id":"30","members":[{"user_id":"a"},{"user_id":"b"}],"member_count":`+bad+`}`), FromFrame)
		info, _ := s.Room("r")
		if held, total := s.Accounts("r", own); info.MemberCount != -1 || len(held) != 2 || total != 2 {
			t.Errorf("%s with a list: count = %d, held %d, total %d, want none, 2 and 2", bad, info.MemberCount, len(held), total)
		}
	}
}

// N94: a membership is newer than what the store holds for the user in the
// room when it is past both the complete list's position and the kept
// membership.
func TestN94_MembershipNewer(t *testing.T) {
	s := New(Config{})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","latest_log_id":"10","members":[{"user_id":"a"},{"user_id":"b"}]}`), FromFrame)
	s.ApplyRoom(jsontext.Value(`{"room_id":"nopos","members":[{"user_id":"a"}]}`), FromFrame)
	for _, room := range []string{"r", "nopos", "nolist"} {
		s.ApplyMembership(jsontext.Value(`{"log_id":"12","room_id":"` + room + `","members":[{"user":{"user_id":"b"},"joined":true}]}`))
	}
	for _, tc := range []struct {
		room, uid string
		log       LogID
		want      bool
	}{
		{"r", "a", 9, false}, {"r", "a", 10, false}, {"r", "a", 11, true},
		{"r", "b", 11, false}, {"r", "b", 12, false}, {"r", "b", 13, true},
		{"r", "c", 10, false}, {"r", "c", 11, true}, // the list lacks c
		{"nopos", "a", 1, true}, {"nopos", "b", 12, false}, {"nopos", "b", 13, true},
		{"nolist", "a", 1, true}, {"nolist", "b", 12, false}, {"nolist", "b", 13, true},
		{"unknown", "a", 1, true},
	} {
		if got := s.MembershipNewer(tc.room, tc.uid, tc.log); got != tc.want {
			t.Errorf("%s in %s at %d: %v, want %v", tc.uid, tc.room, tc.log, got, tc.want)
		}
	}
	if _, ok := s.Room("unknown"); ok {
		t.Error("asking made the room")
	}
}

// N24: a forward page with more: false is not bounds-checked against
// before; coverage comes from the request's bounds, never from the page.
func TestN24_ForwardLastPagePastBeforeAccepted(t *testing.T) {
	res := page("400", "600", false)
	if _, err := ValidatePage(&res, proto.History{After: "101", Before: "500"}); err != nil {
		t.Errorf("rejected: %v", err)
	}
}

func TestBadRequestBound(t *testing.T) {
	res := page("", "", false)
	if _, err := ValidatePage(&res, proto.History{After: "x"}); !errors.Is(err, ErrBadRequest) {
		t.Errorf("err = %v", err)
	}
}

// A page without room_id carries the server log's bound (§4.3.3): it
// raises every room's floor, and rooms learned later start from it.
func TestServerFloorAndFloorsRaised(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"a","log_id":"5","latest_log_id":"50","history_log_id":"10"}`), FromFrame)
	s.ApplyRoom(jsontext.Value(`{"room_id":"b","log_id":"6","latest_log_id":"50","history_log_id":"30"}`), FromFrame)
	if got := s.FloorsRaised(); fmt.Sprint(got) != "[a b]" {
		t.Errorf("raised = %v", got)
	}
	res := page("", "", false)
	res.HistoryLogID = proto.Some("20")
	if _, grew, err := s.ApplyHistory(&res, proto.History{}); err != nil || !grew {
		t.Fatalf("grew %v err %v", grew, err)
	}
	if got := s.FloorsRaised(); fmt.Sprint(got) != "[a]" {
		t.Errorf("raised = %v", got)
	}
	if info, _ := s.Room("b"); info.Floor != 30 {
		t.Errorf("b floor = %d", info.Floor)
	}
	s.ApplyMessage(msg(15, 15, "c"))
	if _, ok := s.Message(15); ok {
		t.Error("record below the server floor applied in a new room")
	}
	if s.RaiseFloor("a", 5) || !s.RaiseFloor("a", 25) {
		t.Error("RaiseFloor")
	}
}
