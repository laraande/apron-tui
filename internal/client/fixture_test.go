package client

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The session fixtures of protocol/tests/fixtures/wire/session, run
// against the real session over fakeserver (docs/DESIGN.md §6.8, §11, §12
// M2; P-m1). Our frame order differs from the profile's (docs/DESIGN.md
// §6.8 row 1): we wait for the auth result before listing and for the listing
// before recovering. The runner bridges it, and nothing else:
//
//   - A request step that the client has not sent yet runs the later reply
//     steps for requests already captured first, as our client waits for
//     them. Only request steps and finished replies may lie between: a
//     receive, expect, or disconnect stops the run, since moving a reply
//     past it would change what the step tests.
//   - A resume sent behind auth (history with after and no before) is
//     optional: our client asks only when the listing shows a head above C
//     ("a room kept from a lost connection whose head has not moved past C
//     needs no request"). When none comes, the step and its reply are
//     skipped, and the client must send no history request for that room
//     on that connection (a resume from another C would be a bug).
//
// The runner loads a thread as the interactive client does (slice M3.7a1):
// loadRoom watches it with StartNewest and is fulfilled at the room's
// RoomRecovered; loadOlder is LoadOlder, fulfilled once the page is applied.
// The start mode is the whole session's and stays StartNewest from the first
// loadRoom on: only the top-level rooms started before it have the profile's
// StartFromFloor.
//
// Every client request must be taken by a step: one left at a disconnect
// or at the end fails the variant (a later request step may take one sent
// before an expect). The state is the client's: you
// from SignedIn, the capabilities from ServerChanged, and the rooms from the
// store's joined set once the connection listed them.
//
// A variant that needs an operation or a part of the session state that
// arrives in a later increment is skipped with the reason, and so is each
// fixture that depends on a named deviation.

// fixtureSkips are the fixtures (or file/variant) that do not run, and why.
// A fixture that is skipped without being listed fails the test, so that
// coverage cannot drop silently; one that is listed but runs fails too.
var fixtureSkips = map[string]string{
	"auth-barrier.json":             "docs/DESIGN.md §6.8 row 1: auth, the listing, and the resumes are not sent back to back",
	"room-list-delta.json":          "docs/DESIGN.md §6.8 rows 1 and 2: always a full listing, after the auth result",
	"reconnect-history.json":        "docs/DESIGN.md §6.8 row 1; its identity, listing, and checkpoint assertions are TestReconnectHistoryOurOrder",
	"history-boundaries.json":       "docs/DESIGN.md §6.8 row 3: overtaken and floor past C load the newest page",
	"history-recovery-failure.json": "docs/DESIGN.md §6.8 row 4: after a failure, resume from the unchanged C",
	"core-session.json":             "notices state; without rooms, the visible set from messages; TestCoreSessionTyping runs its typing steps",
	"request-errors.json":           "docs/DESIGN.md §6.8 row 6: a failed entry holds its queue, and its command goes to a server without command (N146); TestRequestErrorsSends runs the rest, the edit included",
	"sign-in.json":                  "docs/DESIGN.md §6.8 row 1: the listing goes after the auth result, and the fixture expects it behind auth; TestSignInOurOrder runs the rest, but for a user's avatar",
}

// fixtureIgnored are the state keys a fixture's expectations leave out here,
// and why. Each is a part of the runner that is left undone, not a
// supported state: the rest of the fixture runs (slice M3.1d1, B6).
var fixtureIgnored = map[string]map[string]string{
	"membership.json": {"users": "its step 27 expects no user for carol, who joined by a live membership; the session keeps a joining member's name from one (N85, M2.4f1 B4), where the wire README says a recorded object never merges (N150, TestN150_JoinerNameKept; the user kept N85's behavior, 2026-12-17)"},
}

// fixtureDeviations are the entries of a fixture's `users` and `senders`
// state that are left out of the comparison, by path (`users.dana`), each with the interim answer it comes from: the
// kept users keep what the user decided, where the wire README's state
// differs (slice M3.3a3, B10, Stop and ask: the cause is a decision, not
// a bug of the merge).
var fixtureDeviations = map[string]map[string]string{
	"users.json": {
		"users.dana": "N150: a live joiner's name is kept (the fixture keeps none until a complete object comes), and N87: an old user_id takes the new one's later names (the fixture's old object stays unchanged)",
	},
}

// withoutIgnored drops the ignored keys of file from the expectations of
// fx, its steps' included.
func withoutIgnored(t *testing.T, file string, fx *fixture) {
	ign := fixtureIgnored[file]
	if len(ign) == 0 {
		return
	}
	for k := range ign {
		delete(fx.Expected, k)
	}
	for _, v := range fx.Variants {
		for _, st := range v.Steps {
			arg, ok := st["expect"]
			if !ok {
				continue
			}
			var m map[string]jsontext.Value
			unmarshalT(t, arg, &m)
			for k := range ign {
				delete(m, k)
			}
			b, _ := json.Marshal(m)
			st["expect"] = b
		}
	}
}

type fixture struct {
	Name     string                    `json:"name"`
	Variants []fixtureVariant          `json:"variants"`
	Expected map[string]jsontext.Value `json:"expected"`
}

type fixtureVariant struct {
	Name  string                      `json:"name"`
	Steps []map[string]jsontext.Value `json:"steps"`
	file  string                      // the fixture file, set by TestSessionFixtures
}

// supportedSteps and supportedState are what the runner can drive and
// check in this increment.
var (
	supportedSteps = map[string]bool{"receive": true, "request": true, "reply": true, "disconnect": true, "expect": true, "send": true, "command": true, "joinRoom": true, "leaveRoom": true, "listRooms": true, "createRoom": true, "updateRoom": true, "editMessage": true, "moveMessage": true, "deleteMessage": true, "react": true, "mute": true, "loadRoom": true, "loadOlder": true, "idle": true}
	supportedState = map[string]bool{"mutes": true, "you": true, "capabilities": true, "rooms": true, "operations": true, "notices": true, "members": true, "directory": true, "users": true, "senders": true, "seen": true}
)

func TestSessionFixtures(t *testing.T) {
	dir := filepath.Join("..", "..", "protocol", "tests", "fixtures", "wire", "session")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no session fixtures in %s (git submodule update --init)", dir)
	}
	ran := 0
	for _, path := range files {
		file := filepath.Base(path)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var fx fixture
		if err := json.Unmarshal(b, &fx); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		withoutIgnored(t, file, &fx)
		for _, v := range fx.Variants {
			v.file = file
			key := file + "/" + v.Name
			reason, listed := fixtureSkips[key]
			if !listed {
				reason, listed = fixtureSkips[file]
			}
			need := v.unsupported(t, fx.Expected)
			switch {
			case need != "" && !listed:
				t.Errorf("%s: needs %s and is not listed in fixtureSkips", key, need)
				continue
			case listed && need == "" && !strings.Contains(reason, "§6.8"):
				t.Errorf("%s: listed as skipped (%s), but the runner can drive it", key, reason)
				continue
			case listed:
				t.Logf("skip %s: %s", key, reason)
				continue
			}
			for _, rpc := range []bool{false, true} {
				name := strings.TrimSuffix(file, ".json") + "/" + v.Name
				if rpc {
					name += "/jsonrpc"
				}
				t.Run(name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) { runVariant(t, v, fx.Expected, rpc) })
				})
				ran++
			}
		}
	}
	if ran < 8 {
		t.Errorf("ran %d variants, want at least 8 (history-live-boundary and live-checkpoint, twice each)", ran)
	}
}

// unsupported names an operation step or state key the runner cannot
// handle yet, or "".
func (v fixtureVariant) unsupported(t *testing.T, expected map[string]jsontext.Value) string {
	for _, st := range v.Steps {
		for op, arg := range st {
			if !supportedSteps[op] {
				return "operation " + op
			}
			if op == "expect" {
				if k := unsupportedKey(t, arg); k != "" {
					return "state " + k
				}
			}
		}
	}
	for k := range expected {
		if !supportedState[k] {
			return "state " + k
		}
	}
	return ""
}

func unsupportedKey(t *testing.T, raw jsontext.Value) string {
	var m map[string]jsontext.Value
	unmarshalT(t, raw, &m)
	for k := range m {
		if !supportedState[k] {
			return k
		}
	}
	return ""
}

// fxRun is the state of one variant run.
type fxRun struct {
	file    string // the fixture file (fixtureDeviations)
	t       *testing.T
	h       *harness
	c       *fakeserver.Conn
	rpc     bool
	steps   []map[string]jsontext.Value
	done    []bool
	ids     map[string]string // capture label -> request id
	skipped map[string]bool   // capture labels of optional resumes not sent
	// skipRooms are the rooms of the optional resumes skipped on this
	// connection: the client must not ask for their history.
	skipRooms []string
	// The connection's session state, from the client's events (wire
	// README, "Session state").
	you    any // SignedIn.You
	caps   []string
	listed bool // RoomsListed on this connection
	signIn *SignedIn
	// ops are the operations' outcomes by label (wire README), and
	// opKeys the labels of the posts in the outbox; seen holds the
	// posts an OutboxChanged showed.
	ops    map[string]string
	opKeys map[uint64]string
	seen   map[uint64]bool
	// notices are the transient notices received, in arrival order
	// (wire README, `notices`).
	notices []any
	// browse is the label of the listRooms operation that waits, and
	// directory the room_ids of the latest one's answer, in order
	// (wire README, `directory`).
	browse    string
	directory []string
	// indexChecks counts the checks of the people index against the
	// expected members (checkIndex).
	indexChecks int
	// muting is the label of the mute operation that waits.
	muting string
	// idleAt is when the latest idle step ran, and idleSecs its seconds.
	idleAt   time.Time
	idleSecs int
	// loading is the label of each room's loadRoom that waits, older the
	// label and the coverage before it of each loadOlder that waits.
	loading map[string]string
	older   map[string]olderLoad
}

// olderLoad is a loadOlder that waits: lo is where the room's oldest
// segment started when it was asked.
type olderLoad struct {
	as string
	lo proto.LogID
}

func runVariant(t *testing.T, v fixtureVariant, expected map[string]jsontext.Value, rpc bool) *fxRun {
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(c *Config) { c.Start, c.Rebuild = StartFromFloor, StartFromFloor })
	r := &fxRun{t: t, h: h, file: v.file, rpc: rpc, steps: v.Steps, done: make([]bool, len(v.Steps)), ids: map[string]string{}, skipped: map[string]bool{}, caps: []string{}, ops: map[string]string{}, opKeys: map[uint64]string{}, seen: map[uint64]bool{}, loading: map[string]string{}, older: map[string]olderLoad{}}
	for i := range v.Steps {
		if r.done[i] {
			continue
		}
		r.step(i)
	}
	synctest.Wait()
	r.drain()
	r.untaken("the end")
	r.check(expected, "expected")
	h.cancel()
	h.runEnded()
	return r
}

// withoutDeviations removes each path of the fixture's fixtureDeviations
// from state m (`users.dana`: m["users"]["dana"]; `senders.12.name`).
func withoutDeviations(file string, m map[string]any) {
	for path := range fixtureDeviations[file] {
		parts := strings.Split(path, ".")
		var cur any = m
		for i, p := range parts {
			obj, ok := cur.(map[string]any)
			if !ok {
				break
			}
			if i == len(parts)-1 {
				delete(obj, p)
				break
			}
			cur = obj[p]
		}
	}
}

// untaken fails on a client request that no step took (wire README: the
// steps hold every frame), and on a resume for a room whose optional
// resume was skipped.
func (r *fxRun) untaken(where string) {
	r.t.Helper()
	if r.c == nil {
		return
	}
	synctest.Wait()
	for _, room := range r.skipRooms {
		if f, ok := r.c.TryTake("history", `{"room_id":"`+room+`"}`); ok {
			r.t.Fatalf("%s: the resume of %s was skipped, but the client sent %s", where, room, f.Raw)
		}
	}
	for _, method := range []string{"auth", "room_list", "history", "message", "command", "status"} {
		if f, ok := r.c.TryTake(method, ""); ok {
			r.t.Fatalf("%s: no step took %s", where, f.Raw)
		}
	}
}

func (r *fxRun) step(i int) {
	r.t.Helper()
	r.done[i] = true
	for op, arg := range r.steps[i] {
		switch op {
		case "receive":
			r.receive(arg)
		case "request":
			r.request(i, arg)
		case "idle":
			r.idle(arg)
		case "reply":
			r.reply(arg)
		case "disconnect":
			r.untaken("step " + fmt.Sprint(i))
			r.c.Close()
			r.c = nil
			synctest.Wait()
			r.drain()
			// A new connection's state starts empty (wire README).
			r.you, r.caps, r.listed, r.skipRooms = nil, []string{}, false, nil
		case "send":
			r.post(arg)
		case "command":
			r.command(arg)
		case "joinRoom", "leaveRoom":
			r.membership(op == "joinRoom", arg)
		case "listRooms":
			r.listRooms(arg)
		case "createRoom":
			r.createRoom(arg)
		case "updateRoom":
			r.updateRoom(arg)
		case "editMessage", "moveMessage", "deleteMessage":
			r.save(op, arg)
		case "react":
			r.react(arg)
		case "mute":
			r.mute(arg)
		case "loadRoom":
			r.loadRoom(arg)
		case "loadOlder":
			r.loadOlder(arg)
		case "expect":
			synctest.Wait()
			r.drain()
			var m map[string]jsontext.Value
			unmarshalT(r.t, arg, &m)
			r.check(m, "step "+string(rune('0'+i/10))+string(rune('0'+i%10)))
		}
	}
}

// idle runs an idle step: attention stopped that many seconds ago, or with
// false somebody attends again (wire README, `idle`).
func (r *fxRun) idle(arg jsontext.Value) {
	r.t.Helper()
	r.idleAt = time.Now()
	if string(arg) == "false" {
		r.h.s.SetIdle(r.idleAt, false, false)
		return
	}
	unmarshalT(r.t, arg, &r.idleSecs)
	r.h.s.SetIdle(r.idleAt.Add(-time.Duration(r.idleSecs)*time.Second), true, false)
}

// idleRequest takes an idle report whose number is that of the match, up to
// the whole seconds since the idle step more (wire README, `match.params`).
func (r *fxRun) idleRequest(c *fakeserver.Conn, as string, want jsontext.Value) {
	r.t.Helper()
	var n int
	unmarshalT(r.t, want, &n)
	synctest.Wait()
	f, ok := c.TryTake("status", "")
	if !ok {
		r.t.Fatalf("%s: no status request", as)
	}
	var got map[string]int
	unmarshalT(r.t, f.Params, &got)
	since := int(time.Since(r.idleAt) / time.Second)
	if len(got) != 1 || got["idle"] < n || got["idle"] > n+since {
		r.t.Fatalf("%s: %s, want idle %d to %d", as, f.Params, n, n+since)
	}
	r.ids[as] = f.ID
}

// post runs a send operation: the post goes to the outbox, pending until
// its result (wire README, operations).
func (r *fxRun) post(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As       string   `json:"as"`
		Room     string   `json:"room"`
		Text     string   `json:"text"`
		Format   string   `json:"format"`
		ReplyTo  string   `json:"reply_to"`
		Mentions []string `json:"mentions"`
	}
	unmarshalT(r.t, arg, &p)
	// A failed entry of an earlier operation, which the user would discard
	// (d), holds the queue: the runner does it before the next post.
	synctest.Wait()
	r.drain()
	k, err := r.h.s.Send(Post{RoomID: p.Room, Text: p.Text, Format: p.Format, ReplyTo: p.ReplyTo, Mentions: p.Mentions})
	if err != nil {
		r.t.Fatalf("send %s: %v", p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// command runs a command operation: it goes to the outbox like a post,
// pending until its result or error (wire README, operations).
func (r *fxRun) command(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As       string   `json:"as"`
		Room     string   `json:"room"`
		Text     string   `json:"text"`
		Mentions []string `json:"mentions"`
	}
	unmarshalT(r.t, arg, &p)
	k, err := r.h.s.SendCommand(Command{RoomID: p.Room, Text: p.Text, Mentions: p.Mentions})
	if err != nil {
		r.t.Fatalf("command %s: %v", p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// mute runs a mute operation: a pause of everything, or its end, pending
// until its MuteResult (wire README, operations).
func (r *fxRun) mute(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As   string         `json:"as"`
		Mute jsontext.Value `json:"mute"`
	}
	// A field this doesn't drive, as a room's, would run another operation.
	if err := json.Unmarshal(arg, &p, json.RejectUnknownMembers(true)); err != nil {
		r.t.Fatalf("mute %s: %v", arg, err)
	}
	m := Mute{On: string(p.Mute) != "false"}
	if p.Mute.Kind() == '0' {
		var secs int
		unmarshalT(r.t, p.Mute, &secs)
		m.For = time.Duration(secs) * time.Second
	}
	synctest.Wait() // the frames received so far are applied
	r.drain()
	if !r.h.s.SetMute("", m) {
		r.t.Fatalf("mute %s: not queued", p.As)
	}
	r.ops[p.As], r.muting = "pending", p.As
}

// membership runs a joinRoom or leaveRoom operation: it goes to the outbox
// like a post, pending until its result or error (wire README, operations).
func (r *fxRun) membership(join bool, arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As   string `json:"as"`
		Room string `json:"room"`
	}
	unmarshalT(r.t, arg, &p)
	do := r.h.s.LeaveRoom
	if join {
		do = r.h.s.JoinRoom
	}
	k, err := do(p.Room)
	if err != nil {
		r.t.Fatalf("membership %s: %v", p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// createRoom runs a createRoom operation: room_set with only the keys
// given, pending until its result or error (wire README, operations).
func (r *fxRun) createRoom(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As          string  `json:"as"`
		Parent      string  `json:"parent_room_id"`
		Title       *string `json:"title"`
		Description *string `json:"description"`
	}
	unmarshalT(r.t, arg, &p)
	k, err := r.h.s.CreateRoom(NewRoom{Parent: p.Parent, RoomFields: RoomFields{Title: p.Title, Description: p.Description}})
	if err != nil {
		r.t.Fatalf("createRoom %s: %v", p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// updateRoom runs an updateRoom operation: only the keys of the patch, a
// null one sent as "" (wire README, operations).
func (r *fxRun) updateRoom(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As   string `json:"as"`
		Room string `json:"room"`
	}
	unmarshalT(r.t, arg, &p)
	var patch map[string]jsontext.Value
	unmarshalT(r.t, arg, &patch)
	var f RoomFields
	for k, dst := range map[string]**string{"title": &f.Title, "description": &f.Description} {
		v, ok := patch[k]
		if !ok {
			continue
		}
		s := ""
		if string(v) != "null" {
			unmarshalT(r.t, v, &s)
		}
		*dst = &s
	}
	k, err := r.h.s.UpdateRoom(p.Room, f)
	if err != nil {
		r.t.Fatalf("updateRoom %s: %v", p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// save runs an editMessage, moveMessage or deleteMessage operation: a save
// based on the message's latest snapshot, pending until its result or error
// (wire README, operations).
func (r *fxRun) save(op string, arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As      string `json:"as"`
		Message string `json:"message_id"`
		Text    string `json:"text"`
		Room    string `json:"room"`
	}
	unmarshalT(r.t, arg, &p)
	id, err := proto.ParseLogID(p.Message)
	if err != nil {
		r.t.Fatalf("%s %s: %v", op, p.As, err)
	}
	var base store.Message
	var held bool
	synctest.Wait() // the frames received so far are applied
	inspect(r.h, func(st *store.Store) { base, held = st.Message(id) })
	if !held {
		r.t.Fatalf("%s %s: message %s not held", op, p.As, p.Message)
	}
	var k uint64
	switch op {
	case "editMessage":
		k, err = r.h.s.EditMessage(base, p.Text, nil)
	case "moveMessage":
		k, err = r.h.s.MoveMessage(base, p.Room)
	default:
		k, err = r.h.s.DeleteMessage(base)
	}
	if err != nil {
		r.t.Fatalf("%s %s: %v", op, p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// react runs a react operation: the user's complete emoji set, which the
// runner turns into adds and removes against the set the session holds
// (slice M3.6a1, B1), pending until its result or error (wire README,
// operations).
func (r *fxRun) react(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As      string   `json:"as"`
		Message string   `json:"message_id"`
		Emojis  []string `json:"emojis"`
	}
	unmarshalT(r.t, arg, &p)
	id, err := proto.ParseLogID(p.Message)
	if err != nil {
		r.t.Fatalf("react %s: %v", p.As, err)
	}
	synctest.Wait() // the frames received so far are applied
	var cur setView
	var room string
	done := make(chan struct{})
	r.h.s.cmds <- func(l *loop) {
		defer close(done)
		cur = l.st.mySet(id)
		room = cur.room
		if m, ok := l.st.store.Message(id); ok {
			room = m.RoomID
		}
	}
	<-done
	var adds, removes []string
	want, have := emojiKeys(p.Emojis), emojiKeys(cur.emojis)
	for _, e := range p.Emojis {
		if !have[emojiKey(e)] {
			adds = append(adds, e)
		}
	}
	for _, e := range cur.emojis {
		if !want[emojiKey(e)] {
			removes = append(removes, e)
		}
	}
	k, err := r.h.s.React(id, room, adds, removes)
	if err != nil {
		r.t.Fatalf("react %s: %v", p.As, err)
	}
	r.ops[p.As], r.opKeys[k] = "pending", p.As
}

// loadTarget is the label and room of a loadRoom or loadOlder, after the
// events so far are read: an earlier RoomRecovered ends no new load.
func (r *fxRun) loadTarget(arg jsontext.Value) (as, room string) {
	r.t.Helper()
	var p struct {
		As   string `json:"as"`
		Room string `json:"room"`
	}
	unmarshalT(r.t, arg, &p)
	synctest.Wait()
	r.drain()
	return p.As, p.Room
}

// loadRoom runs a loadRoom operation: the thread is watched, as the pane
// does, and loads its newest page first. The start mode is set on the
// loop, the only reader of it, before the watch.
func (r *fxRun) loadRoom(arg jsontext.Value) {
	r.t.Helper()
	as, room := r.loadTarget(arg)
	done := make(chan struct{})
	r.h.s.cmds <- func(*loop) {
		defer close(done)
		r.h.s.cfg.Start = StartNewest
	}
	<-done
	r.ops[as], r.loading[room] = "pending", as
	r.h.s.Watch(room)
}

// loadOlder runs a loadOlder operation: one page older than the room's
// oldest segment.
func (r *fxRun) loadOlder(arg jsontext.Value) {
	r.t.Helper()
	as, room := r.loadTarget(arg)
	lo := r.oldest(room)
	if lo == 0 {
		r.t.Fatalf("loadOlder %s: %s has no segment", as, room)
	}
	r.ops[as], r.older[room] = "pending", olderLoad{as, lo}
	r.h.s.LoadOlder(room, 0)
}

// oldest is where room's oldest segment starts; 0 with none.
func (r *fxRun) oldest(room string) (lo proto.LogID) {
	inspect(r.h, func(st *store.Store) {
		if segs := st.Segments(room); len(segs) > 0 {
			lo = proto.LogID(segs[0].Lo)
		}
	})
	return lo
}

// listRooms runs a listRooms operation without parent_room_id: the ask for
// the rooms not joined, pending until the snapshot (wire README).
func (r *fxRun) listRooms(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		As string `json:"as"`
	}
	unmarshalT(r.t, arg, &p)
	if !r.h.s.AskNotJoined() {
		r.t.Fatalf("listRooms %s: the command queue is full", p.As)
	}
	r.ops[p.As], r.browse = "pending", p.As
}

// notJoined takes the end of a listRooms operation from the snapshot.
func (r *fxRun) notJoined(e NotJoined) {
	if e.Waiting || r.browse == "" {
		return
	}
	switch {
	case e.NotSent != Sent || e.Err != nil || e.NoAnswer || e.Bad:
		r.ops[r.browse] = "rejected"
	default:
		r.ops[r.browse] = "fulfilled"
		r.directory = []string{}
		for _, nr := range e.Rooms {
			r.directory = append(r.directory, nr.ID)
		}
	}
	r.browse = ""
}

// outbox takes the outcomes of the posts from the outbox: a post that
// left it was fulfilled; a failed one was rejected, and is discarded, as
// the user would (d): a failed post holds its room's queue
// (docs/DESIGN.md §6.8).
func (r *fxRun) outbox(oc OutboxChanged) {
	for _, d := range oc.Commands {
		// A command ends with its result or an error, never failed.
		if as, ok := r.opKeys[d.Key]; ok {
			r.ops[as] = "fulfilled"
			if d.Err != nil {
				r.ops[as] = "rejected"
			}
			delete(r.opKeys, d.Key)
		}
	}
	for _, d := range oc.Memberships {
		// A join or leave ends with its result or an error, never failed.
		if as, ok := r.opKeys[d.Key]; ok {
			r.ops[as] = "fulfilled"
			if d.Err != nil {
				r.ops[as] = "rejected"
			}
			delete(r.opKeys, d.Key)
		}
	}
	for _, d := range oc.RoomSets {
		// A create or change ends with its result or an error, never failed.
		if as, ok := r.opKeys[d.Key]; ok {
			r.ops[as] = "fulfilled"
			if d.Err != nil {
				r.ops[as] = "rejected"
			}
			delete(r.opKeys, d.Key)
		}
	}
	for _, e := range oc.Ended {
		// An action that failed left the outbox (F1).
		if as, ok := r.opKeys[e.Key]; ok {
			r.ops[as] = "rejected"
			delete(r.opKeys, e.Key)
		}
	}
	in := map[uint64]bool{}
	for _, e := range oc.Entries {
		in[e.Key] = true
		r.seen[e.Key] = true
		if as, ok := r.opKeys[e.Key]; ok && e.State == Failed {
			r.ops[as] = "rejected"
			delete(r.opKeys, e.Key)
			r.h.s.DiscardSend(e.Key)
		}
	}
	for k, as := range r.opKeys {
		if r.seen[k] && !in[k] {
			r.ops[as] = "fulfilled"
			delete(r.opKeys, k)
		}
	}
}

// conn returns the current connection, accepting the next one after a
// disconnect.
func (r *fxRun) conn() *fakeserver.Conn {
	if r.c == nil {
		r.c = r.h.srv.Accept()
	}
	return r.c
}

func (r *fxRun) send(frame jsontext.Value) {
	if r.rpc {
		var m map[string]jsontext.Value
		unmarshalT(r.t, frame, &m)
		m["jsonrpc"] = jsontext.Value(`"2.0"`)
		frame, _ = json.Marshal(m)
	}
	r.conn().Send(string(frame))
}

func (r *fxRun) receive(frame jsontext.Value) {
	r.send(frame)
}

func (r *fxRun) request(i int, arg jsontext.Value) {
	r.t.Helper()
	var q struct {
		As    string `json:"as"`
		Match struct {
			Method string                    `json:"method"`
			Params map[string]jsontext.Value `json:"params"`
		} `json:"match"`
	}
	unmarshalT(r.t, arg, &q)
	params, _ := json.Marshal(q.Match.Params)
	c := r.conn()
	if q.Match.Method == "status" && len(q.Match.Params["idle"]) > 0 && q.Match.Params["idle"].Kind() == '0' {
		r.idleRequest(c, q.As, q.Match.Params["idle"])
		return
	}
	for {
		synctest.Wait()
		if f, ok := c.TryTake(q.Match.Method, string(params)); ok {
			r.ids[q.As] = f.ID
			return
		}
		// Our order: the client waits for a reply before it sends this.
		if j := r.pendingReply(i); j >= 0 {
			for k := i + 1; k < j; k++ {
				if _, ok := r.steps[k]["request"]; !ok && !r.done[k] {
					r.t.Fatalf("step %d: its reply (step %d) would move past step %d", i, j, k)
				}
			}
			r.step(j)
			continue
		}
		_, hasBefore := q.Match.Params["before"]
		if q.Match.Method == "history" && !hasBefore {
			// A resume behind auth that we need not send; then none at all.
			r.skipped[q.As] = true
			var room string
			_ = proto.Unmarshal(q.Match.Params["room_id"], &room) // none when the match names no room
			r.skipRooms = append(r.skipRooms, room)
			return
		}
		r.t.Fatalf("step %d: no %s request matching %s", i, q.Match.Method, params)
	}
}

// pendingReply returns the first later reply step to a captured request
// that has not run, or -1.
func (r *fxRun) pendingReply(i int) int {
	for j := i + 1; j < len(r.steps); j++ {
		arg, ok := r.steps[j]["reply"]
		if !ok || r.done[j] {
			continue
		}
		var p struct {
			To string `json:"to"`
		}
		unmarshalT(r.t, arg, &p)
		if _, ok := r.ids[p.To]; ok {
			return j
		}
	}
	return -1
}

func (r *fxRun) reply(arg jsontext.Value) {
	r.t.Helper()
	var p struct {
		To     string         `json:"to"`
		Result jsontext.Value `json:"result"`
		Error  jsontext.Value `json:"error"`
	}
	unmarshalT(r.t, arg, &p)
	if r.skipped[p.To] {
		return
	}
	id, ok := r.ids[p.To]
	if !ok {
		r.t.Fatalf("reply to %s, which was not captured", p.To)
	}
	m := map[string]jsontext.Value{"id": jsontext.Value(`"` + id + `"`)}
	if p.Error != nil {
		m["error"] = p.Error
	} else {
		m["result"] = p.Result
	}
	frame, _ := json.Marshal(m)
	r.send(frame)
}

// drain reads the events so far: the sign-in and the listing.
func (r *fxRun) drain() {
	for {
		select {
		case e := <-r.h.events:
			switch e := e.(type) {
			case ServerChanged:
				r.caps = slices.Sorted(slices.Values(append([]string{}, e.Server.Capabilities...)))
			case SignedIn:
				var you any
				b, _ := json.Marshal(e.You)
				unmarshalT(r.t, b, &you)
				r.you, r.signIn = you, &e
			case RoomsListed:
				r.listed = true
			case MuteResult:
				r.ops[r.muting] = "fulfilled"
				if e.NotSent != Sent || e.Lost || e.NoAnswer || e.Err != nil {
					r.ops[r.muting] = "rejected"
				}
			case OutboxChanged:
				r.outbox(e)
			case NotJoined:
				r.notJoined(e)
			case MessageApplied:
				if e.Change == ChangeNotice {
					r.notice(e.Raw)
				}
			case RoomRecovered:
				if as, ok := r.loading[e.RoomID]; ok {
					r.ops[as] = "fulfilled"
					delete(r.loading, e.RoomID)
				}
			}
		default:
			for room, o := range r.older {
				if lo := r.oldest(room); lo != 0 && lo < o.lo {
					r.ops[o.as] = "fulfilled"
					delete(r.older, room)
				}
			}
			return
		}
	}
}

// notice keeps a transient notice as the wire README projects it:
// {room_id, from, body?}.
func (r *fxRun) notice(raw jsontext.Value) {
	var all map[string]jsontext.Value
	unmarshalT(r.t, raw, &all)
	n := map[string]any{}
	for _, k := range []string{"room_id", "from", "body"} {
		if v, ok := all[k]; ok {
			var x any
			unmarshalT(r.t, v, &x)
			n[k] = x
		}
	}
	r.notices = append(r.notices, n)
}

// check compares the given keys of the session state.
func (r *fxRun) check(want map[string]jsontext.Value, where string) {
	r.t.Helper()
	got := r.state()
	for k, w := range want {
		if k == "users" || k == "senders" {
			w = projectUsers(r.t, w)
		}
		var wv, gv any
		unmarshalT(r.t, w, &wv)
		gb, _ := json.Marshal(got[k])
		unmarshalT(r.t, gb, &gv)
		if k == "users" || k == "senders" {
			withoutDeviations(r.file, map[string]any{k: wv})
			withoutDeviations(r.file, map[string]any{k: gv})
		}
		if k == "you" {
			// The you object is compared on the user fields too: the
			// client keeps no user's ext, so ext-merge.json's merged ext
			// is left out on both sides, and its user_id and name are
			// compared.
			if obj, ok := wv.(map[string]any); ok {
				projectUser(r.t, obj)
			}
			if obj, ok := gv.(map[string]any); ok {
				for f := range fixtureIgnoredFields {
					delete(obj, f)
				}
			}
			gb, _ = json.Marshal(gv)
		}
		if !fakeserver.Subset(wv, gv) || !fakeserver.Subset(gv, wv) {
			r.t.Errorf("%s: %s:\n got %s\nwant %s", where, k, gb, w)
		}
	}
	if w, ok := want["members"]; ok {
		r.checkIndex(w, where)
	}
}

// checkIndex compares the people index (slice M3.3a1, C20) with the
// expected members: each room's own set is the room's members, as
// IsMember counts them, once the index has had its second.
func (r *fxRun) checkIndex(w jsontext.Value, where string) {
	r.t.Helper()
	var want map[string][]string
	unmarshalT(r.t, w, &want)
	synctest.Wait()
	time.Sleep(PeopleEvery + time.Millisecond)
	synctest.Wait()
	x := r.h.s.People()
	for room, ids := range want {
		var got []string
		if rs := x.rooms[room]; rs != nil {
			got = rs.ids
		}
		if !slices.Equal(got, ids) && (len(got) != 0 || len(ids) != 0) {
			r.t.Errorf("%s: the index counts %v in %s, the fixture expects %v", where, got, room, ids)
		}
	}
	r.indexChecks++
}

// inspect runs fn on the session loop, or between connections on Run's
// goroutine, so that it reads the store without a race.
func inspect(h *harness, fn func(*store.Store)) {
	done := make(chan struct{})
	h.s.cmds <- func(*loop) {
		fn(h.s.st.store)
		close(done)
	}
	<-done
}

// inspectUsers is inspect for the kept users beside the store.
func inspectUsers(h *harness, fn func(*store.Store, *keptUsers)) {
	done := make(chan struct{})
	h.s.cmds <- func(*loop) {
		fn(h.s.st.store, &h.s.st.users)
		close(done)
	}
	<-done
}

// fixtureUserFields are the fields of a user object that the `users` and
// `senders` state is compared on (slice M3.3a3, B10): the client keeps the
// user_id, the name, the status and the roles (docs/DESIGN.md §4.3,
// users.go, userstate.go); seen is compared as a state of its own. Any other
// field a fixture's expectation holds must be listed in fixtureIgnoredFields
// with its reason, or the test fails, so that a field the client starts to
// keep is not dropped from the comparison unseen.
var fixtureUserFields = map[string]bool{"user_id": true, "name": true, "status": true, "roles": true}

// fixtureIgnoredFields are the user fields the comparison leaves out, and
// why. Each is a part of the runner that is left undone, not a supported
// state.
var fixtureIgnoredFields = map[string]string{
	"avatar": "not kept: kept with the screen that shows it (M4; docs/DESIGN.md §4.3)",
	"ext":    "not kept: the client keeps no user's ext (spec 4.13: clients do not have to parse ext)",
}

// projectUsers keeps only the compared fields of each object of a `users` or
// `senders` expectation; a field neither compared nor listed in
// fixtureIgnoredFields is an error.
func projectUsers(t *testing.T, w jsontext.Value) jsontext.Value {
	t.Helper()
	var m map[string]map[string]any
	unmarshalT(t, w, &m)
	for _, obj := range m {
		projectUser(t, obj)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// projectUser keeps only the compared fields of one user object, the
// `you` expectation's included; a field neither compared nor listed in
// fixtureIgnoredFields is an error.
func projectUser(t *testing.T, obj map[string]any) {
	t.Helper()
	for f := range obj {
		if fixtureUserFields[f] {
			continue
		}
		if _, ok := fixtureIgnoredFields[f]; !ok {
			t.Errorf("a user object holds field %q, neither compared nor listed in fixtureIgnoredFields", f)
		}
		delete(obj, f)
	}
}

// userObject is a kept or sent user as compared: its user_id, and its name
// unless it is empty (cleared, or none).
func userObject(uid, name string) map[string]any {
	o := map[string]any{"user_id": uid}
	if name != "" {
		o["name"] = name
	}
	return o
}

// state is the normalized session state (wire README, "Session state").
func (r *fxRun) state() map[string]any {
	st := map[string]any{"you": r.you, "capabilities": r.caps, "operations": r.ops, "notices": append([]any{}, r.notices...)}
	rooms, members := []any{}, map[string][]string{}
	inspect(r.h, func(s *store.Store) {
		if !r.listed {
			return
		}
		for _, id := range s.RoomIDs(true) {
			rooms = append(rooms, projectRoom(r.t, s, id))
			if ms, ok := s.Members(id); ok {
				ids := []string{}
				for _, m := range ms {
					ids = append(ids, m.UserID)
				}
				members[id] = ids // Members sorts by user_id
			}
		}
	})
	st["rooms"], st["members"] = rooms, members
	users, senders, seen := map[string]any{}, map[string]any{}, map[string]any{}
	inspectUsers(r.h, func(s *store.Store, k *keptUsers) {
		for uid, u := range k.m {
			users[uid] = userObject(uid, u.name)
		}
		for uid, m := range k.more {
			o, ok := users[uid].(map[string]any)
			if !ok {
				o = userObject(uid, "")
				users[uid] = o
			}
			if m.hasStatus {
				o["status"] = m.status
			}
			if len(m.roles) > 0 {
				o["roles"] = m.roles
			}
			if m.seen != 0 && uid != r.h.s.st.userID {
				seen[uid] = strconv.FormatInt(int64(m.seen), 10)
			}
		}
		// §4.5.2: your own status is the chosen one, from you alone.
		if o, ok := users[r.h.s.st.userID].(map[string]any); ok && r.h.s.st.statusKnown {
			o["status"] = r.h.s.st.status
		}
		// SignedIn.You is as of the sign-in: its status and roles are the
		// ones kept since.
		if you, ok := r.you.(map[string]any); ok {
			if r.h.s.st.statusKnown {
				you["status"] = r.h.s.st.status
			}
			if m := k.more[r.h.s.st.userID]; len(m.roles) > 0 {
				you["roles"] = m.roles
			} else if m.hasRoles {
				delete(you, "roles")
			}
		}
		if !r.listed {
			return
		}
		for _, id := range s.RoomIDs(true) {
			for _, m := range s.Homed(id) {
				var from struct {
					From *proto.User `json:"from"`
				}
				if proto.Unmarshal(m.Raw, &from) != nil || from.From == nil {
					continue
				}
				// The kept object of the identity that stands for the
				// from's user_id, else the from itself (wire README).
				uid := k.newest(from.From.UserID)
				var o map[string]any
				if name, ok := k.name(uid); ok && !k.absent(uid) {
					o = userObject(uid, name)
				} else {
					uid = from.From.UserID
					o = userObject(uid, from.From.Name.V)
				}
				if kept, ok := users[uid].(map[string]any); ok {
					for _, f := range []string{"status", "roles"} {
						if v, has := kept[f]; has {
							o[f] = v
						}
					}
				}
				senders[strconv.FormatUint(uint64(m.ID), 10)] = o
			}
		}
	})
	st["users"], st["senders"], st["seen"] = users, senders, seen
	muted := map[string]any{}
	done := make(chan struct{})
	r.h.s.cmds <- func(l *loop) {
		defer close(done)
		set := func(key string, until time.Time) {
			muted[key] = any(true)
			if !until.IsZero() {
				muted[key] = "timed"
			}
		}
		m := r.h.s.st.mutes
		if m.everything != nil {
			set("", *m.everything)
		}
		for room, until := range m.rooms {
			set(room, until)
		}
	}
	<-done
	st["mutes"] = muted
	// A `user` notification's `you` changes your kept name; the sign-in's
	// object is the state until then (wire README, `you`).
	if you, ok := r.you.(map[string]any); ok {
		if u, ok := users[fmt.Sprint(you["user_id"])].(map[string]any); ok {
			if name, ok := u["name"]; ok {
				you = maps.Clone(you)
				you["name"] = name
				st["you"] = you
			}
		}
	}
	dir := r.directory
	if dir == nil {
		dir = []string{}
	}
	st["directory"] = dir
	return st
}

// projectRoom is the room projection, without members (wire README, "Room
// projection").
func projectRoom(t *testing.T, s *store.Store, id string) map[string]any {
	p := map[string]any{}
	if ri, ok := s.Room(id); ok && ri.Record != nil {
		var rec map[string]any
		unmarshalT(t, ri.Record, &rec)
		for _, k := range []string{"log_id", "parent_room_id", "title", "description", "ext"} {
			if v, ok := rec[k]; ok {
				p[k] = v
			}
		}
	}
	p["room_id"] = id
	msgs := []any{}
	for _, m := range s.Homed(id) {
		msgs = append(msgs, projectMessage(t, s, m))
	}
	p["messages"] = msgs
	return p
}

// projectMessage is the message projection (wire README).
func projectMessage(t *testing.T, s *store.Store, m store.Message) map[string]any {
	var all map[string]jsontext.Value
	unmarshalT(t, m.Raw, &all)
	p := map[string]any{}
	for _, k := range []string{"message_id", "log_id", "room_id", "from", "body", "deleted", "ext"} {
		if v, ok := all[k]; ok {
			p[k] = v
		}
	}
	if v, ok := all["reply_to"]; ok {
		var rt proto.Message
		unmarshalT(t, v, &rt)
		p["reply_to"] = map[string]string{"message_id": rt.MessageID}
	}
	if rs := s.Reactions(m.ID); len(rs) > 0 {
		slices.SortFunc(rs, func(a, b store.Reaction) int { return cmp.Compare(a.Emoji, b.Emoji) })
		var out []any
		for _, x := range rs {
			out = append(out, map[string]any{"emoji": x.Emoji, "user_ids": x.UserIDs})
		}
		p["reactions"] = out
	}
	return p
}

// V-P-10: reconnect-history is skipped for docs/DESIGN.md §6.8 row 1. Its
// identity, listing, and checkpoint assertions run here in our frame order:
// the fixture's steps, without the one expect that sits between the auth
// result and the listing result ("rooms are empty until listed": we list
// before we take more steps, so that state is never at rest). The new
// guest identity keeps the room's records and its checkpoint: the resume
// asks from 103, after the live 102; then its post goes through the
// outbox (M2.3b1).
func TestReconnectHistoryOurOrder(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "protocol", "tests", "fixtures", "wire", "session", "reconnect-history.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	v := fx.Variants[0]
	var steps []map[string]jsontext.Value
	dropped := 0
	for _, st := range v.Steps {
		if e, ok := st["expect"]; ok && strings.Contains(string(e), `"rooms":[]`) && strings.Contains(string(e), "guest_2") {
			dropped++
			continue
		}
		steps = append(steps, st)
	}
	if dropped != 1 {
		t.Fatalf("dropped %d expect steps, want 1: the fixture changed", dropped)
	}
	v.Steps = steps
	want := map[string]jsontext.Value{
		"you":          jsontext.Value(`{"user_id":"guest_2"}`),
		"capabilities": jsontext.Value(`["history","rooms"]`),
		"operations":   fx.Expected["operations"],
	}
	for _, rpc := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := runVariant(t, v, want, rpc)
			// P-M4, P-M5: the client saw the identity change.
			if si := r.signIn; si == nil || si.You.UserID != "guest_2" || si.Previous != "guest_1" || !si.NewIdentity {
				t.Errorf("sign-in %+v", si)
			}
		})
	}
}

// V-P-10: sign-in is skipped for docs/DESIGN.md §6.8 row 1. The rest of it
// runs here in our frame order: what a sign-in causes comes after the auth
// result (§3.2.2) and is taken, and the mutes kept are dropped at the next
// sign-in (§4.5.4). Left out are the expect before the auth result, and the
// rooms and members before the listing result (we list only after each), and
// the fields of fixtureIgnoredFields: a user's avatar comes with the screen
// that shows it.
func TestSignInOurOrder(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "protocol", "tests", "fixtures", "wire", "session", "sign-in.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	v := fx.Variants[0]
	var steps []map[string]jsontext.Value
	before, unlisted, listed := 0, 0, false
	for _, st := range v.Steps {
		if rep, ok := st["reply"]; ok && strings.Contains(string(rep), `"to":"rooms"`) {
			listed = true
		}
		if e, ok := st["expect"]; ok {
			var m map[string]jsontext.Value
			unmarshalT(t, e, &m)
			if string(m["you"]) == "null" {
				before++
				continue
			}
			if !listed {
				unlisted++
				delete(m, "rooms")
				delete(m, "members")
			}
			e, _ = json.Marshal(m)
			st = map[string]jsontext.Value{"expect": e}
		}
		steps = append(steps, st)
	}
	if before != 1 || unlisted != 1 {
		t.Fatalf("%d expects before the auth result and %d before the listing, want 1 and 1: the fixture changed", before, unlisted)
	}
	v.Steps = steps
	for _, rpc := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) { runVariant(t, v, fx.Expected, rpc) })
	}
}

// request-errors is skipped for its command. Its sends, its edit, its
// createRoom and its command run here: the fixture without the steps that
// answer the command. A rejected post or edit fails and is
// discarded (the runner's d); the next post in the room goes on (wire
// README, operations).
//
// Its command goes to a server without the command capability, and the
// fixture has the server answer unsupported. N146: ours is never written
// there (slice M3.1b2 B8): it ends at once as an error
// result, which the runner reads as rejected, and nothing is sent. So the
// command's request and its reply are dropped, and the test checks that no
// command was written.
func TestRequestErrorsSends(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "protocol", "tests", "fixtures", "wire", "session", "request-errors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	v := fx.Variants[0]
	drop := map[string]bool{} // its label, and its request's label
	var steps []map[string]jsontext.Value
	for _, st := range v.Steps {
		var lbl struct {
			As string `json:"as"`
			To string `json:"to"`
		}
		keep := true
		for op, arg := range st {
			_ = proto.Unmarshal(arg, &lbl) // labels only: a step whose argument is not an object has none
			switch {
			case op == "command":
				drop[lbl.As+"-request"] = true // the command stays; its request and reply go
			case op == "request" && drop[strings.TrimSuffix(lbl.As, "-request")]:
				drop[lbl.As], keep = true, false
			case op == "request" && drop[lbl.As]:
				keep = false
			case op == "reply" && drop[lbl.To]:
				keep = false
			}
		}
		if keep {
			steps = append(steps, st)
		}
	}
	if len(drop) != 1 {
		t.Fatalf("dropped %v, want the command's request: the fixture changed", drop)
	}
	v.Steps = steps
	var ops map[string]string
	unmarshalT(t, fx.Expected["operations"], &ops)
	want := map[string]jsontext.Value{}
	for k, val := range fx.Expected {
		want[k] = val
	}
	want["operations"], _ = json.Marshal(ops)
	if len(ops) != 7 || ops["edit-denied"] != "rejected" || ops["unsupported"] != "rejected" || ops["room-denied"] != "rejected" {
		t.Fatalf("operations %v, want the 4 sends, the edit, the createRoom and the command", ops)
	}
	for _, rpc := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) { runVariant(t, v, want, rpc) })
	}
}

// runFixtureFile runs every variant of a session fixture file, in both
// framings, and returns how many index checks they made.
func runFixtureFile(t *testing.T, file string) (checks int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "protocol", "tests", "fixtures", "wire", "session", file))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	withoutIgnored(t, file, &fx)
	for _, v := range fx.Variants {
		for _, rpc := range []bool{false, true} {
			synctest.Test(t, func(t *testing.T) {
				checks += runVariant(t, v, fx.Expected, rpc).indexChecks
			})
		}
	}
	return checks
}

// unmarshalT decodes JSON the test built or was given, and fails the test
// (without stopping it, so it is safe in any goroutine) if it is invalid.
func unmarshalT(t testing.TB, data []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Errorf("unmarshal %s: %v", data, err)
	}
}
