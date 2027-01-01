package client

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// gatedRelay runs Relay with a send that takes one event for each value
// on release, and all of them once it is closed.
type gatedRelay struct {
	in      chan Event
	release chan struct{}
	got     []Event
	done    chan struct{}
}

func startGatedRelay(t *testing.T) *gatedRelay {
	r := &gatedRelay{in: make(chan Event), release: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(r.done)
		Relay(t.Context(), r.in, func(e Event) {
			<-r.release
			r.got = append(r.got, e)
		})
	}()
	return r
}

// offer sends e from its own goroutine and reports, once everything has
// settled, whether the relay took it.
func (r *gatedRelay) offer(e Event) (taken func() bool) {
	ok := make(chan struct{})
	go func() {
		r.in <- e
		close(ok)
	}()
	return func() bool {
		synctest.Wait()
		select {
		case <-ok:
			return true
		default:
			return false
		}
	}
}

// eventName is a short name of an event of the tests below.
func eventName(e Event) string {
	switch e := e.(type) {
	case Unread:
		return e.RoomID
	case MessageApplied:
		return e.Message.MessageID
	}
	return fmt.Sprintf("%T", e)
}

func eventNames(events []Event) []string {
	var s []string
	for _, e := range events {
		s = append(s, eventName(e))
	}
	return s
}

// At the byte bound the relay takes again only once it holds under 64 MiB:
// taking a small event out is not enough, and large and small events arrive
// whole and in order.
func TestRelayByteBoundFrees(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := startGatedRelay(t)
		r.in <- Unread{RoomID: "sending"} // waits in send
		r.in <- Unread{RoomID: "small"}
		for i := range 5 { // 70 MiB
			r.in <- bigApplied(i)
		}
		over := r.offer(Unread{RoomID: "over"})
		if over() {
			t.Fatal("taken with 70 MiB held")
		}
		r.release <- struct{}{} // "small" moves to send: 70 MiB still held
		if over() {
			t.Fatal("taken once a small event left, with 70 MiB held")
		}
		r.release <- struct{}{} // the first large one moves to send: 56 MiB
		if !over() {
			t.Fatal("not taken with 56 MiB held")
		}
		close(r.release)
		close(r.in)
		<-r.done
		want := []string{"sending", "small", "0", "1", "2", "3", "4", "over"}
		if got := eventNames(r.got); !slices.Equal(got, want) {
			t.Errorf("sent %q, want %q", got, want)
		}
		if n := len(r.got[2].(MessageApplied).Raw); n != 7<<20 {
			t.Errorf("the record has %d bytes, want it whole", n)
		}
	})
}

// listApplied is a MessageApplied decoded from a record of about n bytes
// whose embeds are zeros: each takes 2 bytes as JSON, and 25 decoded (a
// slice header and its byte).
func listApplied(t *testing.T, n int) MessageApplied {
	t.Helper()
	raw := jsontext.Value(`{"message_id":"1","body":{"embeds":[0` + strings.Repeat(",0", n/2-1) + `]}}`)
	var m proto.Message
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return MessageApplied{Message: m, Raw: raw, RoomTitle: "General"}
}

// A message counts twice its raw JSON, or its raw JSON and its decoded
// message when that is more, as with a list of many small entries or many
// nested empty replies; plus its room's title.
func TestEventSizeCountsTheDecodedMessage(t *testing.T) {
	const entries = 1000
	list := listApplied(t, 2*entries)
	withText := func(text string) MessageApplied {
		e := MessageApplied{RoomTitle: "General"}
		e.Raw = jsontext.Value(`{"message_id":"1","body":{"text":"` + text + `","mentions":["u1","u2"]}}`)
		if err := json.Unmarshal(e.Raw, &e.Message); err != nil {
			t.Fatal(err)
		}
		return e
	}
	// A line break takes 2 bytes as JSON and 1 decoded, which here is more
	// than the decoded body's own size.
	lines := withText(strings.Repeat(`a line\n`, 200))
	plain := withText(strings.Repeat("x", 1000))
	plainDecoded := int(unsafe.Sizeof(proto.Body{})) + len("1") + 1000 + 2*(int(unsafe.Sizeof(""))+len("u1"))
	const levels = 1000
	nested := MessageApplied{RoomTitle: "General"}
	nested.Raw = jsontext.Value(strings.Repeat(`{"from":{},"body":{},"reply_to":`, levels) + "{}" + strings.Repeat("}", levels))
	if err := json.Unmarshal(nested.Raw, &nested.Message); err != nil {
		t.Fatal(err)
	}
	level := int(unsafe.Sizeof(proto.User{}) + unsafe.Sizeof(proto.Body{}) + unsafe.Sizeof(proto.Message{}))
	for _, tc := range []struct {
		name string
		e    MessageApplied
		want int
	}{
		{"a list of small entries", list, len(list.Raw) + int(unsafe.Sizeof(proto.Body{})) + entries*(int(unsafe.Sizeof(jsontext.Value{}))+1) + len("1") + len("General")},
		{"nested empty replies", nested, len(nested.Raw) + levels*level + len("General")},
		{"an ordinary message of many lines", lines, 2*len(lines.Raw) + len("General")},
		{"an ordinary message of one line", plain, len(plain.Raw) + plainDecoded + len("General")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := eventSize(tc.e); got != tc.want {
				t.Errorf("eventSize = %d, want %d (the raw JSON has %d bytes)", got, tc.want, len(tc.e.Raw))
			}
		})
	}
}

// Records full of small list entries reach the byte bound by what they
// take decoded: one of 1 MiB counts 13.5 MiB, so the fifth held is the
// last taken, where twice the raw JSON would allow 32.
func TestRelayByteBoundCountsDecodedLists(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := startGatedRelay(t)
		r.in <- Unread{} // waits in send
		e := listApplied(t, 1<<20)
		taken := 0
		for taken < 40 && r.offer(e)() {
			taken++
		}
		if taken != 5 {
			t.Errorf("%d records of 1 MiB taken, want 5: none once 64 MiB wait", taken)
		}
		close(r.release)
		synctest.Wait()
		close(r.in)
		<-r.done
	})
}

// Views of many rooms and small events of an ordinary size reach the count
// bound, never the byte bound first.
func TestRelayOrdinaryEventsReachTheCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := startGatedRelay(t)
		r.in <- Unread{} // waits in send
		rows := make([]ViewRow, 200)
		raw := []byte(`"` + strings.Repeat("x", 2000) + `"`)
		for i := range relayCap {
			room := strconv.Itoa(i)
			var e Event
			switch i % 4 {
			case 0:
				e = RoomView{RoomID: room, Rows: rows}
			case 1:
				e = MessageApplied{Message: proto.Message{MessageID: room}, Raw: raw, RoomTitle: "General"}
			case 2:
				e = Unread{RoomID: room}
			case 3:
				e = RoomMarks{Rooms: []RoomMark{{ID: room}}}
			}
			if !r.offer(e)() {
				t.Fatalf("event %d of %d not taken", i, relayCap)
			}
		}
		if r.offer(Unread{RoomID: "over"})() {
			t.Error("taken past relayCap")
		}
		close(r.release)
		synctest.Wait()
		close(r.in)
		<-r.done
	})
}

// An event's size is worked out once, when it is taken, also when views
// replace one another and as events leave.
func TestRelaySizesOnce(t *testing.T) {
	defer func(f func(Event) int) { sizeOf = f }(sizeOf)
	calls := 0
	sizeOf = func(e Event) int { calls++; return eventSize(e) }
	synctest.Test(t, func(t *testing.T) {
		const events = 200
		r := startGatedRelay(t)
		for i := range events {
			if i%2 == 0 {
				r.in <- RoomView{RoomID: "a"}
			} else {
				r.in <- Unread{RoomID: strconv.Itoa(i)}
			}
		}
		synctest.Wait()
		if calls != events {
			t.Errorf("%d sizes worked out for %d events taken", calls, events)
		}
		close(r.release)
		close(r.in)
		<-r.done
		if calls != events {
			t.Errorf("%d sizes worked out once all left, want %d", calls, events)
		}
	})
}

// A session that ended by itself, its last event the one that reached a
// bound: all is delivered.
func TestRelayDeliversAllAfterAnEndAtABound(t *testing.T) {
	for _, tc := range []struct {
		name string
		cap  int
		big  int
	}{
		{"the count", 3, 0},
		{"the bytes", 4096, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func(n int) { relayCap = n }(relayCap)
			relayCap = tc.cap
			synctest.Test(t, func(t *testing.T) {
				r := startGatedRelay(t)
				r.in <- Unread{RoomID: "sending"}
				want := []string{"sending"}
				for i := range tc.big {
					r.in <- bigApplied(i)
					want = append(want, strconv.Itoa(i))
				}
				if tc.big == 0 {
					for i := range tc.cap {
						r.in <- Unread{RoomID: strconv.Itoa(i)}
						want = append(want, strconv.Itoa(i))
					}
				}
				close(r.in) // the session ended
				synctest.Wait()
				close(r.release)
				<-r.done
				if got := eventNames(r.got); !slices.Equal(got, want) {
					t.Errorf("sent %q, want %q", got, want)
				}
			})
		})
	}
}

// The program ends with the relay at its byte bound: it returns, what it
// delivered is a prefix of what came, and the session's Run returns too.
func TestRelayAtByteBoundEndsWithContext(t *testing.T) {
	defer func(f func(Event) int) { sizeOf = f }(sizeOf)
	taken := 0
	sizeOf = func(e Event) int {
		if _, ok := e.(MessageApplied); ok {
			taken++
		}
		return eventSize(e)
	}
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		s, err := New(Config{Address: srv.URL, DialContext: srv.Dial})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ran, relayed := make(chan error, 1), make(chan struct{})
		var got []string
		go func() { ran <- s.Run(ctx) }()
		go func() {
			defer close(relayed)
			Relay(ctx, s.Events(), func(e Event) {
				if m, ok := e.(MessageApplied); ok {
					got = append(got, m.Message.MessageID)
					<-ctx.Done()
				}
			})
		}()
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"]}`, "")
		pad := strings.Repeat("x", 7<<20)
		for i := range 9 {
			id := strconv.Itoa(100 + i)
			c.Notify("message", `{"message_id":"`+id+`","log_id":"`+id+`","from":{"user_id":"b"},"body":{"text":"m"},"ext":{"p":"`+pad+`"}}`)
		}
		synctest.Wait()
		// One in send, and five held: 70 MiB.
		if taken != 6 {
			t.Errorf("%d messages taken, want 6", taken)
		}
		cancel()
		<-relayed
		select {
		case err := <-ran:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run = %v", err)
			}
		case <-time.After(time.Minute):
			t.Fatal("Run did not return")
		}
		for i, id := range got {
			if id != strconv.Itoa(100+i) {
				t.Errorf("delivered %q: not a prefix of what came", got)
			}
		}
	})
}

// filler builds a value with every field filled: the string or raw value
// numbered grow is 1000 bytes longer, and each list and map has entries.
type filler struct {
	t             *testing.T
	grow, entries int
	n             int    // the strings and raw values filled so far
	grown         string // the path of the one grown
	// pointed are the types a pointer above leads to: a type that holds
	// itself, such as a reply's target, is filled once.
	pointed map[reflect.Type]bool
}

func (f *filler) fill(v reflect.Value, path string, depth int) {
	f.t.Helper()
	if depth > 20 {
		f.t.Fatalf("%s: too deep", path)
	}
	extra := func() string {
		defer func() { f.n++ }()
		if f.n != f.grow {
			return ""
		}
		f.grown = path
		return strings.Repeat("g", 1000)
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(fmt.Sprintf("%04d", f.n) + extra())
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		f.n++ // distinct keys of a map
		v.SetUint(uint64(f.n % 250))
		f.n--
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1)
	case reflect.Pointer:
		elem := v.Type().Elem()
		if f.pointed[elem] {
			return
		}
		f.pointed[elem] = true
		defer delete(f.pointed, elem)
		v.Set(reflect.New(elem))
		f.fill(v.Elem(), path, depth+1)
	case reflect.Interface:
		if v.Type() == reflect.TypeFor[File]() {
			return // nil in every event: the session keeps the file
		}
		if v.Type() != reflect.TypeFor[error]() {
			f.t.Fatalf("%s: an interface the test cannot fill: %s", path, v.Type())
		}
		e := &proto.Error{}
		f.fill(reflect.ValueOf(e).Elem(), path, depth+1)
		v.Set(reflect.ValueOf(e))
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			return
		}
		for i := range v.NumField() {
			fv := v.Field(i)
			fv = reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem() // unexported too
			name := v.Type().Field(i).Name
			if path != "" {
				name = path + "." + name
			}
			f.fill(fv, name, depth+1)
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			v.SetBytes([]byte("raw" + extra()))
			return
		}
		v.Set(reflect.MakeSlice(v.Type(), f.entries, f.entries))
		for i := range v.Len() {
			f.fill(v.Index(i), path, depth+1)
		}
	case reflect.Array:
		for i := range v.Len() {
			f.fill(v.Index(i), path, depth+1)
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		for range f.entries {
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			f.fill(k, path, depth+1)
			f.fill(e, path, depth+1)
			v.SetMapIndex(k, e)
		}
	default:
		f.t.Fatalf("%s: a kind the test cannot fill: %s", path, v.Kind())
	}
}

// eventKinds is one of each Event, which TestEventSizeCountsEveryString
// checks against the source.
var eventKinds = []Event{
	CheckpointMoved{}, CommandList{}, IdentityChanged{}, Marked{}, MessageApplied{},
	MemberList{}, MuteResult{}, NotJoined{}, Notice{}, Notify{}, OutboxChanged{}, PeopleIndexed{},
	Quiet{}, Quotes{}, RoomAsked{}, RoomList{}, RoomMarks{}, RoomReading{}, RoomRecovered{},
	RoomRecovery{}, RoomRestarted{}, RoomScope{}, RoomThreads{}, RoomView{},
	RoomsListed{}, RoomsNamed{}, ServerChanged{}, SignedIn{}, StateChanged{},
	StatusResult{}, Typing{}, Unread{}, UserRemoved{}, Warning{}, YouUpdated{},
	YourStatus{},
}

// sourceEventKinds names the types with an event method in this package.
func sourceEventKinds(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range tree.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "event" || fn.Type.Params.NumFields() != 0 {
				continue
			}
			recv := fn.Recv.List[0].Type
			if p, ok := recv.(*ast.StarExpr); ok {
				recv = p.X
			}
			names = append(names, recv.(*ast.Ident).Name)
		}
	}
	slices.Sort(names)
	return names
}

// Every kind of Event counts each of its strings and raw values, at any
// depth: each, made 1000 bytes longer, adds 1000. A RoomView counts nothing.
// A MessageApplied is checked twice: with its decoded message the larger
// side, where each string counts, and with its raw record the larger, which
// counts twice, its room's title beside it and the decoded message not.
func TestEventSizeCountsEveryString(t *testing.T) {
	var names []string
	for _, e := range eventKinds {
		names = append(names, reflect.TypeOf(e).Name())
	}
	slices.Sort(names)
	if want := sourceEventKinds(t); !slices.Equal(names, want) {
		t.Fatalf("eventKinds holds %q, the source has %q", names, want)
	}
	type sizeCase struct {
		name string
		kind Event
		pad  func(Event) Event // makes one side of a MessageApplied the larger
	}
	var cases []sizeCase
	const rawLarger = "MessageApplied, raw larger"
	for _, kind := range eventKinds {
		c := sizeCase{reflect.TypeOf(kind).Name(), kind, func(e Event) Event { return e }}
		if _, ok := kind.(MessageApplied); ok {
			c.pad = func(e Event) Event {
				m := e.(MessageApplied)
				m.Message.ReplyTo.ReplyTo = &proto.Message{MessageID: strings.Repeat("p", 5000)}
				return m
			}
			cases = append(cases, sizeCase{rawLarger, kind, func(e Event) Event {
				m := e.(MessageApplied)
				m.Raw = append(m.Raw, strings.Repeat("p", 5000)...)
				return m
			}})
		}
		cases = append(cases, c)
	}
	for _, tc := range cases {
		kind, typ := tc.kind, reflect.TypeOf(tc.kind)
		t.Run(tc.name, func(t *testing.T) {
			build := func(grow, entries int) (Event, *filler) {
				f := &filler{t: t, grow: grow, entries: entries, pointed: map[reflect.Type]bool{}}
				v := reflect.New(typ).Elem()
				f.fill(v, "", 0)
				return tc.pad(v.Interface().(Event)), f
			}
			base, all := build(-1, 1)
			for i := range all.n {
				e, f := build(i, 1)
				want := 1000
				if _, ok := kind.(RoomView); ok {
					want = 0
				}
				if tc.name == rawLarger {
					switch f.grown {
					case "Raw":
						want = 2000
					case "RoomTitle":
					default:
						want = 0
					}
				}
				if got := eventSize(e) - eventSize(base); got != want {
					t.Errorf("%s 1000 bytes longer counts %d more, want %d", f.grown, got, want)
				}
			}
		})
	}
}

// The entries of lists and maps count beside their strings.
func TestEventSizeCountsEntries(t *testing.T) {
	str := int(unsafe.Sizeof(""))
	for _, tc := range []struct {
		name string
		e    Event
		want int
	}{
		{"a list", RoomMarks{Rooms: []RoomMark{{ID: "ab"}, {ID: "c"}}}, 3 + 2*int(unsafe.Sizeof(RoomMark{}))},
		{"a map", Marked{Rooms: map[string]store.LogID{"abc": 1}}, 3 + str + int(unsafe.Sizeof(store.LogID(0)))},
		{"nothing", PeopleIndexed{}, 0},
		{"a time", Quiet{Until: time.Now()}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := eventSize(tc.e); got != tc.want {
				t.Errorf("eventSize = %d, want %d", got, tc.want)
			}
		})
	}
}
