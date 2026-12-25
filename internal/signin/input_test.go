package signin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// cellOutcome is what a cell of docs/DESIGN.md §7.1's table says happens.
type cellOutcome string

const (
	cellCant    cellOutcome = "can't happen"
	cellNothing cellOutcome = "nothing" // input does nothing: a prompt decides, or it goes on
	cellCancel  cellOutcome = "cancelled"
	// cellKept: cancelled with no answer, a refusal or no identity; signed
	// in: the kept line, and it goes on.
	cellKept cellOutcome = "kept"
	// cellEnd: cancelled; signed in with an only copy (4a, 4b) or in an
	// addition (8): it goes on, with no line.
	cellEnd        cellOutcome = "end"
	cellCancelWait cellOutcome = "cancelled, also if it signed in" // 5, 8b
	cellSaving     cellOutcome = "saving line, goes on"
	cellSavingStop cellOutcome = "saving line, goes on, no question"
	cellSavingThen cellOutcome = "saving line, saved, then cancelled"
)

// The columns of the table. A press is tried both as a cancel key and as a
// SIGINT, with one expected result.
const (
	colPress = iota
	colRepeat
	colEnd
	colKeysEnd
	colOther
	numCols
)

var colNames = [numCols]string{"press", "repeat", "end", "keys end", "other keys"}

// inputColumns maps the events input is told of to their column.
var inputColumns = map[inputEvent]int{inputPress: colPress, inputEnd: colEnd}

var stepTable = map[step][numCols]cellOutcome{
	stepConnect:      {cellCancel, cellCant, cellCancel, cellNothing, cellNothing},
	stepChoose:       {cellCancel, cellCant, cellCancel, cellNothing, cellNothing},
	stepToken:        {cellCancel, cellCant, cellCancel, cellNothing, cellNothing},
	stepDirect:       {cellKept, cellCant, cellEnd, cellNothing, cellNothing},
	stepDirectStored: {cellKept, cellCant, cellEnd, cellNothing, cellNothing},
	stepAddStored:    {cellCancelWait, cellCant, cellCancelWait, cellNothing, cellNothing},
	stepBegin:        {cellCancel, cellCant, cellCancel, cellNothing, cellNothing},
	stepRedirect:     {cellCancel, cellCant, cellCancel, cellNothing, cellNothing},
	stepFinish:       {cellKept, cellCant, cellEnd, cellNothing, cellNothing},
	stepRedialStored: {cellCancelWait, cellCant, cellCancelWait, cellNothing, cellNothing},
	stepAddLock:      {cellCancel, cellCant, cellCancel, cellNothing, cellNothing},
	stepAddLockNew:   {cellSavingThen, cellCant, cellSavingThen, cellNothing, cellNothing},
	stepSave:         {cellCancel, cellNothing, cellCancel, cellNothing, cellNothing},
	stepSaveOnly:     {cellSaving, cellNothing, cellSavingStop, cellNothing, cellNothing},
	stepQuestion:     {cellCancel, cellCancel, cellCancel, cellNothing, cellNothing},
	stepStore:        {cellCancel, cellNothing, cellCancel, cellNothing, cellNothing},
	stepStoreOnly:    {cellSavingStop, cellNothing, cellSavingStop, cellNothing, cellNothing},
	stepAddSave:      {cellSaving, cellCant, cellSaving, cellNothing, cellNothing},
	stepDone:         {cellNothing, cellNothing, cellNothing, cellNothing, cellNothing},
}

const testSaving = "saving: wait"

// Every step and every event of the code is in the table.
func TestStepTableIsComplete(t *testing.T) {
	for st := stepNone + 1; st < numSteps; st++ {
		row, ok := stepTable[st]
		if !ok {
			t.Errorf("step %d has no row", st)
			continue
		}
		for col, c := range row {
			if c == "" {
				t.Errorf("step %d, %s: no cell", st, colNames[col])
			}
		}
	}
	for ev := range numInputEvents {
		if _, ok := inputColumns[ev]; !ok {
			t.Errorf("event %d has no column", ev)
		}
	}
}

// Each cell of docs/DESIGN.md §7.1's table that is an outcome.
func TestStepTable(t *testing.T) {
	for st := stepNone + 1; st < numSteps; st++ {
		for col, want := range stepTable[st] {
			if want == cellCant {
				continue
			}
			ways := []string{colNames[col]}
			if col == colPress || col == colRepeat {
				ways = []string{"key", "SIGINT"}
			}
			for _, way := range ways {
				// A server step is decided when its wait ends: with no
				// identity, and signed in.
				for _, signedIn := range []bool{false, true} {
					if signedIn && !st.waitsForServer() {
						continue
					}
					runCell(t, st, col, way, signedIn, want)
				}
			}
		}
	}
}

func runCell(t *testing.T, st step, col int, way string, signedIn bool, want cellOutcome) {
	t.Helper()
	name := colNames[col] + " " + way
	if signedIn {
		name += " signed in"
	}
	// 4a and 4b: the token is the only copy, or not.
	onlys := []bool{false}
	if signedIn && (st == stepDirect || st == stepDirectStored) {
		onlys = append(onlys, true)
	}
	for _, only := range onlys {
		addition := st == stepAddStored || st == stepRedialStored || st == stepAddLock || st == stepAddLockNew || st == stepAddSave
		// Step 8 is both: an addition goes on after the end.
		adds := []bool{addition}
		if st == stepFinish {
			adds = []bool{false, true}
		}
		for _, addition := range adds {
			keys := make(chan []byte, 4)
			e := &syncBuf{}
			ctx, cancel := context.WithCancel(t.Context())
			in := startInput(ctx, inputConfig{keys: keys, e: out.New(e), addition: addition})
			if col == colRepeat {
				in.do(func() { in.repeat = true })
			}
			in.newSave(testSaving)
			sctx, err := in.enter(st)
			if err != nil {
				t.Fatalf("step %d: enter: %v", st, err)
			}
			switch {
			case col == colEnd:
				cancel()
			case col == colKeysEnd:
				close(keys)
			case col == colOther:
				keys <- []byte("x")
			case way == "SIGINT":
				in.press()
			case st.prompts():
				in.cancelKey() // the prompt read it
			default:
				keys <- []byte("\x03")
			}
			cancelled, stopped := in.isCancelled(), in.stopped()
			cut := sctx.Err() != nil
			var left error
			if st.waitsForServer() {
				left = in.leave(signedIn, only)
				cancelled = left != nil
			}
			said := e.String()
			in.stop()
			cancel()
			fail := func(what string) {
				t.Helper()
				t.Errorf("step %d, %s, only %v, addition %v: %s; cancelled %v, output %q", st, name, only, addition, what, cancelled, said)
			}
			kept := strings.Contains(said, keptSignIn)
			saving := strings.Count(said, testSaving)
			wantKept, wantSaving, wantCancelled, wantStopped := false, 0, false, false
			switch want {
			case cellNothing:
				if !st.waitsForServer() && cut {
					fail("the wait was cut short")
				}
			case cellCancel:
				wantCancelled, wantStopped = true, true
				if !cut {
					fail("the wait goes on")
				}
			case cellCancelWait:
				wantCancelled = true
			case cellKept:
				wantCancelled, wantKept = !signedIn, signedIn
			case cellEnd:
				goesOn := signedIn && (only || st == stepFinish && addition)
				wantCancelled = !goesOn
			case cellSaving:
				wantSaving = 1
			case cellSavingStop:
				wantSaving, wantStopped = 1, true
			case cellSavingThen:
				wantSaving, wantCancelled, wantStopped = 1, true, true
			}
			if cancelled != wantCancelled {
				fail("cancelled")
			}
			if kept != wantKept {
				fail("kept line")
			}
			if saving != wantSaving {
				fail("saving line")
			}
			if !st.waitsForServer() && stopped != wantStopped {
				fail("replace question")
			}
		}
	}
}

// Steps change while keys and signals arrive from other goroutines, and the
// end with them: each press is handled in exactly one step, by input or by
// the prompt that had the keys.
func TestStepsChangeWhilePressesArrive(t *testing.T) {
	for range 100 {
		ctx, cancel := context.WithCancel(t.Context())
		keys := make(chan []byte, 4)
		in := startInput(ctx, inputConfig{keys: keys, e: out.New(&syncBuf{})})
		handled := 0
		in.do(func() { in.seen = func(step) { handled++ } })

		const reads, signals = 40, 40
		sent := 0
		var wg sync.WaitGroup
		var rs []string
		for range reads {
			r := strings.Repeat("\x03", 1+rand.IntN(3))
			sent += len(r)
			rs = append(rs, r)
		}
		sent += signals
		keysDone := make(chan struct{})
		wg.Go(func() {
			defer close(keysDone)
			for _, r := range rs {
				keys <- []byte(r)
			}
		})
		wg.Go(func() {
			for range signals {
				in.press()
			}
		})
		wg.Go(cancel)
		prompted := 0
		for done := false; !done; {
			st := step(1 + rand.IntN(int(numSteps)-1))
			_, _ = in.enter(st) // a cancelled step is not run, and reads as any
			if st.prompts() {
				select {
				case b := <-keys:
					prompted += countPresses(b)
				default:
				}
			}
			_ = in.leave(rand.IntN(2) == 0, rand.IntN(2) == 0) // either way
			select {
			case <-keysDone:
				done = true
			default:
			}
		}
		wg.Wait()
		_, _ = in.enter(stepDone) // reads what is left
		in.do(func() {})
		in.stop()
		if handled+prompted != sent {
			t.Fatalf("handled %d and %d at prompts, sent %d", handled, prompted, sent)
		}
	}
}

// countPresses counts each Ctrl+C and Ctrl+D, and one more for one that
// follows.
func FuzzCountPresses(f *testing.F) {
	for _, s := range []string{"\x03", "\x03\x03", "\x04", "\x1b", "\x1b\x1b", "\x1b\r", "y\x03", "\x1b[A", "\x1bb", "\x1b[200~a\x1b\rb\x1b[201~", "x\x1b", ""} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		n := countPresses(b)
		ctrl := bytes.Count(b, []byte("\x03")) + bytes.Count(b, []byte("\x04"))
		if n < ctrl || n > len(b) {
			t.Errorf("%q: %d presses, %d of them Ctrl+C or Ctrl+D", b, n, ctrl)
		}
		if more := countPresses(append(bytes.Clone(b), 0x03)); more <= n && string(b) != "\x1b" {
			t.Errorf("%q: %d presses, and %d with a Ctrl+C after it", b, n, more)
		}
	})
}

func TestCountPresses(t *testing.T) {
	for in, want := range map[string]int{
		"x": 0, "\x03": 1, "\x03\x03": 2, "\x03\x04": 2, "\x1b": 1, "\x1b\x1b": 2,
		"\x1b\r": 1, "y\x03": 1, "\x1b[A": 0, "x\x1b": 0,
	} {
		if got := countPresses([]byte(in)); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}

// The time-up and a redirect at the same instant, after stdin ended: one
// that ends the sign-in ends it with its reason, and one that does not is
// shown before the time-up's line (docs/DESIGN.md §7.3 step 7).
func TestWaitTimeUpWithBadRedirectReady(t *testing.T) {
	for _, tt := range []struct{ name, query, err, line string }{
		{"declined", "error=access_denied&", "the sign-in was declined", ""},
		{"no code", "", "the time is up, and stdin has ended", "the address holds no code"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Each run is a toss for select.
			for range 40 {
				l, err := auth.Listen(0)
				if err != nil {
					t.Fatal(err)
				}
				keys := make(chan []byte)
				close(keys)
				e := &holdAt{sub: "Paste the address and press Enter:", reached: make(chan struct{}), release: make(chan struct{})}
				s := &pageSignIn{env: Env{Wait: time.Nanosecond}, e: out.New(e), addr: "wss://chat.example/", keys: keys}
				done := make(chan error, 1)
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				go func() {
					_, _, err := s.wait(ctx, auth.External{URL: "https://chat.example/passkey?action=login"}, l)
					done <- err
				}()
				select {
				case <-e.reached:
				case <-ctx.Done():
					t.Fatalf("no prompt:\n%s", e.String())
				}
				m := stateRe.FindStringSubmatch(e.String())
				if m == nil {
					t.Fatalf("no state:\n%s", e.String())
				}
				resp, err := http.Get(l.RedirectURI() + "?" + tt.query + "state=" + url.QueryEscape(m[1]))
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				close(e.release)
				err = <-done
				cancel()
				l.Close()
				if err == nil || err.Error() != tt.err || !strings.Contains(e.String(), tt.line) {
					t.Fatalf("err %v:\n%s", err, e.String())
				}
			}
		})
	}
}

// y at the replace question and Ctrl+C in the next read: the Ctrl+C is the
// next step's. With nothing to lose it cancels; an only copy is stored, with
// the saving line.
func TestPressAfterYes(t *testing.T) {
	const addr = "wss://chat.example/"
	for _, only := range []bool{false, true} {
		t.Run(map[bool]string{false: "nothing to lose", true: "only copy"}[only], func(t *testing.T) {
			sd, _ := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
			keys := make(chan []byte, 2)
			e := &holdAt{sub: "Replace it with", reached: make(chan struct{}), release: make(chan struct{})}
			s := &pageSignIn{raw: true, keys: keys, e: out.New(e), o: out.New(e), addr: addr,
				store: auth.NewStore(sd), stopKeys: func() {}, addServer: func(string) error { return nil }}
			s.in = startInput(t.Context(), inputConfig{keys: keys, e: s.e})
			defer s.in.stop()
			res := signInResult{you: proto.User{UserID: "ada"}, token: "A", server: passkeyServerFrame(), m: methodPage, pg: page{"webauthn", "login"}}
			if only {
				res.m, res.pg = methodToken, page{}
			}
			got := make(chan Outcome, 1)
			go func() { got <- finishLogin(t.Context(), s, res) }()
			<-e.reached
			keys <- []byte("y")
			keys <- []byte("\x03")
			close(e.release)
			o := <-got
			a, _ := storedAccount(t, sd, addr)
			saving := strings.Contains(e.String(), "The new token is being saved")
			if only && (o.Code != 0 || a.UserID != "ada" || !saving) || !only && (!o.Cancelled || a.UserID != "bob") {
				t.Errorf("outcome %+v, stored %+v:\n%s", o, a, e.String())
			}
		})
	}
}

// The hold of a save that must finish ends with that save; one with a
// question in it, with the question's no or its save.
func TestHoldEndsWithItsSave(t *testing.T) {
	held := 0
	start := func(addition bool) *input {
		in := startInput(t.Context(), inputConfig{e: out.New(&syncBuf{}), addition: addition,
			hold: func() func() { held++; return func() { held-- } }})
		t.Cleanup(in.stop)
		return in
	}
	enter := func(in *input, st step, want int) {
		t.Helper()
		_, _ = in.enter(st)
		in.do(func() {
			if held != want {
				t.Errorf("step %d: %d holds, want %d", st, held, want)
			}
		})
	}
	leave := func(in *input, want int) {
		t.Helper()
		_ = in.leave(false, false)
		in.do(func() {
			if held != want {
				t.Errorf("after the step: %d holds, want %d", held, want)
			}
		})
	}
	in := start(true)
	enter(in, stepAddLockNew, 1)
	leave(in, 0)
	enter(in, stepBegin, 0)
	leave(in, 0)
	enter(in, stepAddSave, 1)
	leave(in, 0)
	in.stop()

	in = start(false)
	enter(in, stepSaveOnly, 1)
	enter(in, stepQuestion, 1)
	leave(in, 1)
	enter(in, stepStoreOnly, 1)
	enter(in, stepDone, 0)
	in.stop()

	in = start(false)
	enter(in, stepSaveOnly, 1)
	enter(in, stepQuestion, 1)
	in.cancelKey()
	leave(in, 0) // nothing is saved any more
}

// Once the save of an only copy has ended, a press or the end no longer says
// that it is being saved: here as the line that it failed is printed.
func TestNoSavingLineAfterSave(t *testing.T) {
	const addr = "wss://chat.example/"
	for _, raw := range []bool{false, true} { // 12b, 10b
		for _, way := range []string{"SIGINT", "end"} {
			t.Run(map[bool]string{false: "no question, ", true: "a question may follow, "}[raw]+way, func(t *testing.T) {
				sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
				if err := persist.WritePrivate(path, []byte(`{"version": 2}`)); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var s *pageSignIn
				e := &onWrite{sub: "the account could not be stored", f: func() {
					if way == "end" {
						cancel()
						return
					}
					s.in.press()
				}}
				s = &pageSignIn{raw: raw, e: out.New(e), o: out.New(e), addr: addr,
					store: auth.NewStore(sd), stopKeys: func() {}, addServer: func(string) error { return nil }}
				s.in = startInput(ctx, inputConfig{e: s.e})
				defer s.in.stop()
				o := finishLogin(ctx, s, signInResult{you: proto.User{UserID: "ada"}, token: "A", server: passkeyServerFrame(), m: methodGuest})
				s.in.do(func() {}) // what came is handled
				if got := e.String(); o.Code != 1 || o.Cancelled || strings.Contains(got, "is being saved") || !strings.Contains(got, "the token of @ada was not stored") {
					t.Errorf("outcome %+v:\n%s", o, got)
				}
			})
		}
	}
}

// A cancel key at the token prompt ends the prompt's line itself. A SIGINT
// that comes as it does adds no empty line before "sign-in cancelled".
func TestTokenPromptLineEndsOnce(t *testing.T) {
	keys := make(chan []byte, 1)
	var s *pageSignIn
	var once sync.Once
	e := &onWrite{sub: "\n", f: func() {
		once.Do(func() {
			s.in.press()
			s.in.do(func() {}) // it is handled: the step's context has ended
		})
	}}
	s = &pageSignIn{raw: true, keys: keys, e: out.New(e)}
	s.in = startInput(t.Context(), inputConfig{keys: keys, e: s.e})
	defer s.in.stop()
	keys <- []byte("\x03")
	if _, err := s.readToken(); !errors.Is(err, ErrCancelled) {
		t.Errorf("err %v", err)
	}
	if got := e.String(); strings.Count(got, "\n") != 1 {
		t.Errorf("want one line end:\n%q", got)
	}
}

// typedTerm is a terminal whose keys a test writes.
type typedTerm struct{ io.Reader }

func (typedTerm) IsTerminal() bool         { return true }
func (typedTerm) MakeRaw() (func(), error) { return func() {}, nil }

// onWrite runs f when sub is written.
type onWrite struct {
	syncBuf
	sub string
	f   func()
}

func (w *onWrite) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.sub) {
		w.f()
	}
	return w.syncBuf.Write(p)
}

// A cancel key that a prompt itself reads ends the diversion of SIGINT
// before the sign-in unwinds, as a SIGINT there does: more signals can end a
// process that is stuck.
func TestCancelKeyAtPromptEndsDiversion(t *testing.T) {
	for _, at := range []string{"scheme", "token", "redirect"} {
		t.Run(at, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r, w := io.Pipe()
			defer w.Close()
			var diverted, still atomic.Bool
			e := &onWrite{sub: "sign-in cancelled", f: func() { still.Store(diverted.Load()) }}
			env := Env{Getenv: func(string) string { return "" }, Term: typedTerm{r}, DialBare: client.DialBare, Listen: auth.Listen, Wait: Wait}
			opts := Options{Out: out.New(e), Err: out.New(e), Addr: srv.URL, Config: client.Config{Address: srv.URL},
				Store: auth.NewStore(t.TempDir()), PromptToken: at == "token",
				AddServer: func(string) error { return nil },
				Divert: func(func()) func() {
					diverted.Store(true)
					return func() { diverted.Store(false) }
				}}
			got := make(chan Outcome, 1)
			go func() { got <- Run(t.Context(), env, opts) }()
			c := srv.Accept()
			switch at {
			case "scheme":
				c.SendServer(`{"apron":10,"auth":["webauthn","token"]}`)
				waitFor(t, &e.syncBuf, "Enter = passkey > ")
			case "token":
				c.SendServer(`{"apron":10,"auth":["token"]}`)
				waitFor(t, &e.syncBuf, "Token (not shown) > ")
			case "redirect":
				c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
				c.Reply(c.Expect("auth").ID, `{"external":{"url":"http://`+hostPort(t, srv.URL)+`/passkey"}}`)
				waitFor(t, &e.syncBuf, "Ctrl+C cancels > ")
			}
			if !diverted.Load() {
				t.Error("a SIGINT is not diverted at the prompt")
			}
			if _, err := w.Write([]byte("\x03")); err != nil {
				t.Fatal(err)
			}
			if o := <-got; !o.Cancelled || still.Load() {
				t.Errorf("outcome %+v, still diverted after the cancel %v:\n%s", o, still.Load(), e.String())
			}
		})
	}
}

func hostPort(t *testing.T, addr string) string {
	t.Helper()
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}
