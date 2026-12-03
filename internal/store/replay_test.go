package store

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

const fixtures = "../../protocol/tests/fixtures"

type replayFixture struct {
	Kind     string `json:"kind"`
	Variants []struct {
		Name  string                      `json:"name"`
		Steps []map[string]jsontext.Value `json:"steps"`
	} `json:"variants"`
	Expected jsontext.Value `json:"expected"`
}

// TestReplayFixtures runs the 19 shared replay fixtures (wire README,
// "Replay scenarios"), each variant once with the literal frames and once
// with "jsonrpc": "2.0" added, and compares the store's projection with
// every expect step and the expected state.
func TestReplayFixtures(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(fixtures, "wire", "replay", "*.json"))
	if len(files) != 19 {
		t.Fatalf("found %d replay fixtures, want 19; run `git submodule update --init`", len(files))
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var fx replayFixture
		if err := json.Unmarshal(raw, &fx); err != nil {
			t.Fatal(err)
		}
		for _, v := range fx.Variants {
			for _, rpc := range []bool{false, true} {
				name := filepath.Base(file) + "/" + v.Name
				if rpc {
					name += "/jsonrpc"
				}
				t.Run(name, func(t *testing.T) {
					s := New(Config{History: true})
					for i, step := range v.Steps {
						switch {
						case step["receive"] != nil:
							frame := step["receive"]
							if rpc {
								frame = addJSONRPC(t, frame)
							}
							receive(t, s, frame)
						case step["expect"] != nil:
							assertProjection(t, s, step["expect"], i)
						default:
							t.Fatalf("step %d: unknown operation %v", i, step)
						}
					}
					assertProjection(t, s, fx.Expected, -1)
				})
			}
		}
	}
}

func addJSONRPC(t *testing.T, frame jsontext.Value) jsontext.Value {
	t.Helper()
	var m map[string]jsontext.Value
	if err := json.Unmarshal(frame, &m); err != nil {
		t.Fatal(err)
	}
	m["jsonrpc"] = jsontext.Value(`"2.0"`)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// receive is the frame-to-store adapter that a client session will be.
func receive(t *testing.T, s *Store, raw jsontext.Value) {
	t.Helper()
	f, err := proto.DecodeFrame(raw)
	if err != nil {
		t.Fatal(err)
	}
	switch f.Kind {
	case proto.KindNotification:
		switch f.Method {
		case proto.MethodMessage:
			s.ApplyMessage(f.Params)
		case proto.MethodReactions:
			s.ApplyReactions(f.Params)
		case proto.MethodRoomUpdate:
			u, err := proto.DecodeParams[proto.RoomUpdate](f)
			if err != nil {
				t.Fatal(err)
			}
			s.ApplyRoomUpdate(u)
		default:
			t.Fatalf("unexpected method %q", f.Method)
		}
	case proto.KindResponse:
		// Fixed response ids label already-issued requests; the result's
		// shape says which (wire README, "Replay scenarios").
		var probe map[string]jsontext.Value
		if err := json.Unmarshal(f.Result, &probe); err != nil {
			t.Fatal(err)
		}
		if _, ok := probe["more"]; ok {
			res, err := proto.DecodeResult[proto.HistoryResult](f.Result)
			if err != nil {
				t.Fatal(err)
			}
			// Replay does not interpret history metadata (wire README,
			// "Replay scenarios"): validate the page, apply its records.
			if _, err := ValidatePage(&res, proto.History{}); err != nil {
				t.Fatal(err)
			}
			s.applyRecords(&res, nil)
			return
		}
		res, err := proto.DecodeResult[proto.RoomListResult](f.Result)
		if err != nil {
			t.Fatal(err)
		}
		s.ApplyRoomList(res)
	default:
		t.Fatalf("unexpected frame kind %v", f.Kind)
	}
}

func assertProjection(t *testing.T, s *Store, want jsontext.Value, step int) {
	t.Helper()
	got := project(t, s)
	var w, g any
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(w, g) {
		where := "expected"
		if step >= 0 {
			where = "expect at step " + strconv.Itoa(step+1)
		}
		t.Errorf("%s:\n got %s\nwant %s", where, got, want)
	}
}

// project is the logical projection of the wire README ("Records, replay,
// and the logical projection").
func project(t *testing.T, s *Store) jsontext.Value {
	t.Helper()
	ids := map[string]bool{}
	for id, r := range s.rooms {
		if r.rec != nil || r.listSet || len(r.mships) > 0 {
			ids[id] = true
		}
	}
	for id, hm := range s.homed {
		if len(hm) > 0 {
			ids[id] = true
		}
	}
	var rooms []map[string]any
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		pr := map[string]any{"room_id": id}
		if r := s.rooms[id]; r != nil && r.rec != nil {
			pick(t, r.rec, pr, "room_id", "log_id", "parent_room_id", "title", "description", "ext")
		}
		if ms, ok := s.Members(id); ok {
			users := []jsontext.Value{}
			for _, m := range ms {
				users = append(users, m.User)
			}
			pr["members"] = users
		}
		msgs := []map[string]any{}
		for _, mid := range slices.Sorted(maps.Keys(s.homed[id])) {
			m := s.msgs[mid]
			pm := map[string]any{}
			pick(t, m.Raw, pm, "message_id", "log_id", "room_id", "from", "body", "deleted", "ext")
			var h msgHead
			if err := proto.Unmarshal(m.Raw, &h); err != nil {
				t.Fatal(err)
			}
			if len(h.ReplyTo) > 0 {
				var bare struct {
					MessageID string `json:"message_id"`
				}
				if err := proto.Unmarshal(h.ReplyTo, &bare); err != nil {
					t.Fatal(err)
				}
				pm["reply_to"] = map[string]string{"message_id": bare.MessageID}
			}
			if rs := s.Reactions(mid); len(rs) > 0 {
				slices.SortFunc(rs, func(a, b Reaction) int { return strings.Compare(a.Emoji, b.Emoji) })
				var out []map[string]any
				for _, r := range rs {
					out = append(out, map[string]any{"emoji": r.Emoji, "user_ids": r.UserIDs})
				}
				pm["reactions"] = out
			}
			msgs = append(msgs, pm)
		}
		pr["messages"] = msgs
		rooms = append(rooms, pr)
	}
	if rooms == nil {
		rooms = []map[string]any{}
	}
	b, err := json.Marshal(map[string]any{"rooms": rooms}, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func pick(t *testing.T, raw jsontext.Value, into map[string]any, keys ...string) {
	t.Helper()
	var m map[string]jsontext.Value
	if err := proto.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			into[k] = v
		}
	}
}
