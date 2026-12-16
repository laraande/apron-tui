package store

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

// N29: one odd string must not lose a record. A room record with a lone
// surrogate escape or an invalid UTF-8 byte in its title, or a repeated
// member name inside ext, is stored (new room and rename of a stored
// one), its log_id advances the record and the head (the frame's
// latest_log_id is below it, so only the record's log_id can), the title
// reads with U+FFFD in place of the odd part, as every server value
// decodes, and a repeated name in ext reads as its last value.
func TestN29_RoomRecordWithOddStringIsKept(t *testing.T) {
	cases := []struct {
		name, title, ext, want string
		k                      int
	}{
		{"lone surrogate", `"a\ud800b"`, `{"k":1}`, "a�b", 1},
		{"invalid utf-8", "\"a\xffb\"", `{"k":1}`, "a�b", 1},
		{"repeated name in ext", `"ok"`, `{"k":1,"k":2}`, "ok", 2},
	}
	for _, c := range cases {
		for _, rename := range []bool{false, true} {
			name := c.name + "/new"
			if rename {
				name = c.name + "/rename"
			}
			t.Run(name, func(t *testing.T) {
				var buf bytes.Buffer
				s := New(Config{History: true, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
				if rename {
					s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"100","title":"old"}`), FromFrame)
				}
				raw := `{"room_id":"r","log_id":"200","title":` + c.title + `,"ext":` + c.ext + `,"latest_log_id":"120","member_count":3}`
				if !s.ApplyRoom(jsontext.Value(raw), FromFrame) {
					t.Fatalf("ApplyRoom = false; log: %s", buf.String())
				}
				info, ok := s.Room("r")
				if !ok || info.Record == nil {
					t.Fatalf("no record stored; log: %s", buf.String())
				}
				if info.Log != 200 || info.Head != 200 {
					t.Errorf("record log %d, head %d: want 200, 200", info.Log, info.Head)
				}
				var rec struct {
					Title string         `json:"title"`
					Ext   jsontext.Value `json:"ext"`
				}
				if err := proto.Unmarshal(info.Record, &rec); err != nil {
					t.Fatalf("stored record does not decode: %v (%q)", err, info.Record)
				}
				if rec.Title != c.want {
					t.Errorf("title = %q, want %q", rec.Title, c.want)
				}
				var ext struct {
					K int `json:"k"`
				}
				if err := proto.Unmarshal(rec.Ext, &ext); err != nil || ext.K != c.k {
					t.Errorf("ext k = %d (%v), want %d: %q", ext.K, err, c.k, info.Record)
				}
				for _, k := range []string{"latest_log_id", "member_count"} {
					if strings.Contains(string(info.Record), k) {
						t.Errorf("delivery member %s kept: %q", k, info.Record)
					}
				}
				// The same record again is no change (N2's equality still holds).
				if s.ApplyRoom(jsontext.Value(raw), FromHistory) {
					t.Error("the same record again reported a change")
				}
				// An older record stays out.
				if s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"150","title":"older"}`), FromHistory) {
					t.Error("an older record replaced it")
				}
			})
		}
	}
}

// N29, N2: an odd room record without log_id replaces the stored one, and
// the same record again is no change. Odd strings are stored as U+FFFD, so
// a lone surrogate, an invalid byte and U+FFFD itself spell the same record;
// a different title replaces it.
func TestN29_OddRoomRecordWithoutLogID(t *testing.T) {
	s := New(Config{})
	rec := func(title string) jsontext.Value {
		return jsontext.Value(`{"room_id":"r","title":` + title + `,"ext":{"k":1,"k":2}}`)
	}
	steps := []struct {
		title string
		want  bool
	}{
		{`"a\ud800b"`, true},
		{`"a\ud800b"`, false},
		{"\"a\xffb\"", false},
		{`"a\ufffdb"`, false},
		{`"c\ud800"`, true},
	}
	for _, st := range steps {
		if got := s.ApplyRoom(rec(st.title), FromHistory); got != st.want {
			t.Errorf("ApplyRoom(%s) = %v, want %v", st.title, got, st.want)
		}
	}
	info, _ := s.Room("r")
	var r struct {
		Title string `json:"title"`
	}
	if err := proto.Unmarshal(info.Record, &r); err != nil || r.Title != "c\uFFFD" {
		t.Errorf("title %q (%v), want c U+FFFD", r.Title, err)
	}
}

// F4: if the record cannot be written out again (no input proto.Unmarshal
// accepts is known to reach this), it is dropped with the store's warning,
// the stored record is kept, and the frame's delivery fields still apply.
func TestApplyRoomMarshalFailureLogged(t *testing.T) {
	var buf bytes.Buffer
	s := New(Config{History: true, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"100","title":"old"}`), FromFrame)
	orig := marshalRecord
	marshalRecord = func(any, ...json.Options) ([]byte, error) { return nil, errors.New("boom") }
	t.Cleanup(func() { marshalRecord = orig })
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"200","title":"new","latest_log_id":"300"}`), FromFrame)
	if !strings.Contains(buf.String(), "record dropped") || !strings.Contains(buf.String(), "record cannot be stored") {
		t.Errorf("no drop logged: %s", buf.String())
	}
	info, _ := s.Room("r")
	if info.Log != 100 || !strings.Contains(string(info.Record), `"old"`) {
		t.Errorf("record log %d %q, want the old one at 100", info.Log, info.Record)
	}
	if info.Head != 300 {
		t.Errorf("head %d, want 300 from latest_log_id", info.Head)
	}
}
