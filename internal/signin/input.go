package signin

import (
	"bytes"
	"context"
	"errors"
	"sync"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The sign-in's step table (docs/DESIGN.md §7.1). One input owns the keys
// from the start of the sign-in until the terminal is given back, holds the
// step the sign-in is at, and alone decides what a press (a cancel key or a
// SIGINT) and the end (the context) mean at it.

// step is one row of the table; the number in a comment is the row.
type step int

const (
	stepNone         step = iota // between two steps: nothing is read
	stepConnect                  // 1: dial, redial
	stepChoose                   // 2: the scheme question
	stepToken                    // 3: the token prompt
	stepDirect                   // 4a: a token or guest sign-in
	stepDirectStored             // 4b: the same with the stored token
	stepAddStored                // 5: an addition signs in with the stored token
	stepBegin                    // 6: start the page sign-in
	stepRedirect                 // 7: wait for the redirect
	stepFinish                   // 8: finish
	stepRedialStored             // 8b: the stored token signs in on a new connection
	stepAddLock                  // 9a: before the new link, no new token
	stepAddLockNew               // 9b: the same, with a new token
	stepSave                     // 10a: save, a question may follow
	stepSaveOnly                 // 10b: the same, with an only copy
	stepQuestion                 // 11: the replace question
	stepStore                    // 12a: save, no question left
	stepStoreOnly                // 12b: the same, with an only copy
	stepAddSave                  // 13: the passkey was added
	stepDone                     // 14: the last lines
	numSteps
)

// prompts reports a step whose keys its prompt reads.
func (st step) prompts() bool {
	switch st {
	case stepChoose, stepToken, stepRedirect, stepQuestion:
		return true
	}
	return false
}

// keeps reports a step at which the server may sign in, so that a press
// that is handled after it did keeps the sign-in.
func (st step) keeps() bool {
	return st == stepDirect || st == stepDirectStored || st == stepFinish
}

// waitsForServer reports a step whose presses are counted until the wait
// ends (leave): the sign-in may have happened, or a token may have to be
// saved first.
func (st step) waitsForServer() bool {
	return st.keeps() || st == stepAddStored || st == stepRedialStored
}

// mustFinish reports a step whose save a press and the end do not stop, so
// that signals after the first must not kill the process (Options.Hold).
func (st step) mustFinish() bool {
	switch st {
	case stepAddLockNew, stepSaveOnly, stepStoreOnly, stepAddSave:
		return true
	}
	return false
}

// keptSignIn is the line of a press after which the sign-in is kept (N54).
const keptSignIn = "The server had already signed in when the key was pressed: the sign-in is kept."

// inputEvent is what comes from outside the keys.
type inputEvent int

const (
	inputPress inputEvent = iota // a SIGINT
	inputEnd                     // the context ended
	numInputEvents
)

// inputConfig is what an input needs.
type inputConfig struct {
	// keys is the terminal's input when it is in raw mode, else nil:
	// without a terminal stdin is data, and only the redirect prompt reads
	// it.
	keys    <-chan []byte
	e       *out.Printer
	keyRead func() // Env.KeyRead; nil: none
	// divert sends a SIGINT to press until undo is called
	// (Options.Divert); nil: none comes.
	divert func(press func()) (undo func())
	hold   func() (release func()) // Options.Hold; nil: none
	// addition: --register adds a passkey to the stored account. Every
	// press acts, and the sign-in goes on to the new passkey after a
	// passkey sign-in that the end came during.
	addition bool
}

// input is one sign-in's keys and step. The flow tells it the step it is at
// (enter, handOff) and that a wait has ended (leave); everything else is its
// own goroutine's, which run on what arrives: the keys, a SIGINT, the end
// of the context. The flow's calls run there too (do), so a step changes in
// one piece: what was read is handled by the old step's rule, then the new
// step starts.
type input struct {
	cfg      inputConfig
	ctx      context.Context
	reqs     chan func()
	wake     chan struct{}
	quit     chan struct{}
	done     chan struct{}
	stopOnce sync.Once

	mu        sync.Mutex // queue and endQueued
	queue     []inputEvent
	endQueued bool

	// The goroutine's own.
	keys       <-chan []byte // nil without a terminal, once ended, or given back
	step       step
	stepCtx    context.Context
	stepCancel context.CancelFunc
	entering   bool // the new step takes what came before it
	paused     bool // the keys stay in the channel (Env.AfterLockWait)
	presses    int  // counted, not yet handled
	repeat     bool // the next press is the kept one again, and is dropped
	cancelled  bool // the sign-in is cancelled
	ended      bool // the context ended
	stopAsking bool // no replace question is asked any more (12b)
	taken      bool // 12a: the token lock is taken, and the account is stored
	saying     sanitize.Safe
	said       bool
	undivert   func() // nil: not diverted
	release    func() // nil: not held
	// seen is a test hook: called with the step at which a press is
	// handled; nil: none.
	seen func(step)
}

// startInput starts the sign-in's input. ctx is the sign-in's: its end means
// that the program is ending. stop ends it.
func startInput(ctx context.Context, cfg inputConfig) *input {
	in := &input{cfg: cfg, ctx: ctx, keys: cfg.keys,
		reqs: make(chan func()), wake: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{})}
	in.stepCtx, in.stepCancel = context.WithCancel(context.WithoutCancel(ctx))
	if cfg.divert != nil {
		in.undivert = cfg.divert(in.press)
	}
	go in.loop()
	return in
}

// press is a SIGINT. It does not wait: the signal router calls it.
func (in *input) press() {
	in.mu.Lock()
	in.queueEndLocked() // an end that came first is handled first
	in.queue = append(in.queue, inputPress)
	in.mu.Unlock()
	select {
	case in.wake <- struct{}{}:
	default:
	}
}

func (in *input) queueEndLocked() {
	if !in.endQueued && in.ctx.Err() != nil {
		in.endQueued = true
		in.queue = append(in.queue, inputEnd)
	}
}

func (in *input) loop() {
	defer close(in.done)
	end := in.ctx.Done()
	for {
		var keys <-chan []byte
		if in.reading() {
			keys = in.keys
		}
		select {
		case <-in.quit:
			return
		case f := <-in.reqs:
			f()
		case b, ok := <-keys:
			in.read(b, ok)
		case <-in.wake:
			in.sync()
		case <-end:
			end = nil
			in.sync()
		}
	}
}

// reading reports that the keys are input's to take now: the step is a wait,
// not a prompt.
func (in *input) reading() bool {
	return in.keys != nil && !in.paused && in.step != stepNone && !in.step.prompts()
}

// read handles one read of the keys. Keys that are no press are dropped, as
// typed ahead of any question. Once they end, nothing more is read.
func (in *input) read(b []byte, ok bool) {
	if !ok {
		in.keys = nil
		return
	}
	if in.cfg.keyRead != nil {
		in.cfg.keyRead()
	}
	for range countPresses(b) {
		in.handlePress()
	}
}

// sync handles what has arrived: the keys that wait, under the step's rule,
// then the signals and the end, in the order they came.
func (in *input) sync() {
	for in.reading() {
		select {
		case b, ok := <-in.keys:
			in.read(b, ok)
			continue
		default:
		}
		break
	}
	in.mu.Lock()
	in.queueEndLocked()
	q := in.queue
	in.queue = nil
	in.mu.Unlock()
	for _, ev := range q {
		if ev == inputEnd {
			in.handleEnd()
		} else {
			in.handlePress()
		}
	}
}

// handlePress applies one press that has just arrived.
func (in *input) handlePress() {
	if in.seen != nil {
		in.seen(in.step)
	}
	in.applyPress()
}

// applyPress is the table's "Press" and "Repeat" columns.
func (in *input) applyPress() {
	if in.cancelled || in.ended {
		return // one outcome: a press changes nothing more
	}
	if in.step == stepNone {
		in.presses++ // the next step takes it
		return
	}
	if in.repeat {
		in.repeat = false
		return
	}
	switch in.step {
	case stepDirect, stepDirectStored, stepAddStored, stepFinish, stepRedialStored:
		if in.entering {
			in.cancel() // nothing was sent yet
			return
		}
		in.presses++
		in.stepCancel()
	case stepConnect, stepChoose, stepToken, stepBegin, stepRedirect, stepAddLock, stepSave, stepQuestion:
		in.cancel()
	case stepStore:
		if !in.taken {
			in.cancel()
		}
	case stepAddLockNew:
		in.say()
		in.cancelled = true // once it is saved
	case stepSaveOnly, stepAddSave:
		in.say()
	case stepStoreOnly:
		in.say()
		in.stopAsking = true
	}
}

// handleEnd applies the end of the context.
func (in *input) handleEnd() {
	if in.ended {
		return
	}
	in.ended = true
	in.applyEnd()
}

// applyEnd is the table's "End" column, at the step the end came and at each
// one entered after it. A step at which the server may sign in is decided
// when its wait ends (leave).
func (in *input) applyEnd() {
	switch in.step {
	case stepNone, stepDone:
	case stepDirect, stepDirectStored, stepFinish, stepAddStored, stepRedialStored:
		if in.entering {
			in.cancel()
			return
		}
		in.stepCancel()
	case stepAddLockNew:
		in.say()
		in.cancelled = true
	case stepSaveOnly, stepStoreOnly:
		in.say()
		in.stopAsking = true
	case stepAddSave:
		in.say()
	case stepStore:
		if !in.taken {
			in.cancel()
		}
	default:
		in.cancel()
	}
}

// cancel cancels the sign-in: the step's wait ends, and a SIGINT goes where
// it went before the sign-in, so that more signals can still end a process
// that is stuck.
func (in *input) cancel() {
	in.cancelled = true
	in.stepCancel()
	in.undo()
}

// unhold ends the hold of a save that must finish.
func (in *input) unhold() {
	if in.release != nil {
		in.release()
		in.release = nil
	}
}

func (in *input) undo() {
	if in.undivert != nil {
		in.undivert()
		in.undivert = nil
	}
}

// say prints that the save goes on, once for each save.
func (in *input) say() {
	if in.said || in.saying.String() == "" {
		return
	}
	in.said = true
	in.cfg.e.Printf("%s", in.saying)
}

// do runs f on the goroutine, after what has arrived.
func (in *input) do(f func()) {
	ran := make(chan struct{})
	select {
	case in.reqs <- func() {
		defer close(ran)
		in.sync()
		f()
	}:
		<-ran
	case <-in.done:
	}
}

// begin starts step st; call it on the goroutine.
func (in *input) begin(st step) {
	in.stepCancel()
	in.step, in.taken = st, false
	in.stepCtx, in.stepCancel = context.WithCancel(context.WithoutCancel(in.ctx))
	if st == stepDone {
		in.unhold()
		in.undo()
	}
	if st.mustFinish() && in.release == nil && in.cfg.hold != nil {
		in.release = in.cfg.hold()
	}
	in.entering = true
	n := in.presses
	in.presses = 0
	for range n {
		in.applyPress()
	}
	if in.ended {
		in.applyEnd()
	}
	if st == stepQuestion {
		in.repeat = false // a press seen with the question open is one
	}
	if !st.prompts() {
		in.sync() // what waits is the new step's, before anything is sent
	}
	in.entering = false
}

// entered is what a step that was just begun returns: its context, and
// ErrCancelled when it is not to be run.
func (in *input) entered() (context.Context, error) {
	if in.cancelled && !in.step.mustFinish() && in.step != stepDone {
		return in.stepCtx, ErrCancelled
	}
	return in.stepCtx, nil
}

// enter starts step st, and returns the context its wait runs under, which
// only input cancels. ErrCancelled: the sign-in is cancelled, and the step
// is not run.
func (in *input) enter(st step) (ctx context.Context, err error) {
	ctx = context.Background()
	err = ErrCancelled // input has stopped
	in.do(func() {
		in.begin(st)
		ctx, err = in.entered()
	})
	return ctx, err
}

// handOff is enter for a step the terminal is given back at: the keys
// already read are handled by its rule, then giveBack stops their reader.
func (in *input) handOff(st step, giveBack func()) (ctx context.Context, err error) {
	ctx = context.Background()
	err = ErrCancelled
	in.do(func() {
		in.begin(st)
		in.dropKeys(giveBack)
		ctx, err = in.entered()
	})
	return ctx, err
}

// giveBack stops reading the keys for good, and runs stop, which ends their
// reader and restores the terminal.
func (in *input) giveBack(stop func()) {
	in.do(func() { in.dropKeys(stop) })
}

func (in *input) dropKeys(stop func()) {
	in.keys = nil
	stop()
}

// leave ends the step's wait. signedIn says that the server signed in, and
// only that the token it returned is the only way back into the account
// (N55). ErrCancelled: the sign-in is cancelled. A press counted in the
// wait, when the server signed in, keeps the sign-in (N54): it uses up one,
// and the rest pass to the next step. A save that must finish has ended, and
// its hold with it; after the replace question the hold goes on to the save
// (12b), unless the sign-in is cancelled.
func (in *input) leave(signedIn, only bool) (err error) {
	err = ErrCancelled
	in.do(func() {
		st := in.step
		if st.waitsForServer() {
			if in.presses > 0 {
				if signedIn && st.keeps() {
					in.presses--
					in.cfg.e.Printf("%s", sanitize.Line(keptSignIn))
					in.repeat = !in.cfg.addition
				} else {
					in.cancelled = true
				}
			}
			goesOn := signedIn && (only && (st == stepDirect || st == stepDirectStored) ||
				in.cfg.addition && st == stepFinish)
			if in.ended && !goesOn {
				in.cancelled = true
			}
		}
		in.step = stepNone
		in.stepCancel()
		if st.mustFinish() || in.cancelled {
			in.unhold()
		}
		if in.cancelled {
			in.undo()
			return
		}
		err = nil
	})
	return err
}

// leavePrompt is leave for a prompt that returned err: a cancel key that the
// prompt read (ErrCancelled) cancels the sign-in here, as a SIGINT there
// does. It returns why the sign-in does not go on: a cancel, else err.
func (in *input) leavePrompt(err error) error {
	if errors.Is(err, ErrCancelled) {
		in.cancelKey()
	}
	if lerr := in.leave(false, false); lerr != nil {
		return lerr
	}
	return err
}

// lockTaken says that the wait for the token lock of a save has ended: it is
// taken (held), or could not be. ErrCancelled: the sign-in was cancelled
// first, and nothing is to be saved. At step 12a, once the lock is taken, a
// press no longer cancels, and SIGINT stays diverted until the save has
// ended, so that two do not kill the process in the middle of it.
func (in *input) lockTaken(held bool) (err error) {
	in.do(func() {
		switch in.step {
		case stepAddLock, stepSave, stepStore:
			if in.cancelled {
				err = ErrCancelled
			} else if held && in.step == stepStore {
				in.taken = true // it is stored from here on, whatever comes
			}
		}
	})
	return err
}

// newSave sets the line a save that must finish says, once.
func (in *input) newSave(saying string) {
	in.do(func() { in.saying, in.said = sanitize.Line(saying), false })
}

// cancelKey is a cancel key that a prompt read.
func (in *input) cancelKey() {
	in.do(in.cancel)
}

// stepContext is the context of the step the sign-in is at.
func (in *input) stepContext() (ctx context.Context) {
	ctx = context.Background()
	in.do(func() { ctx = in.stepCtx })
	return ctx
}

// terminal reports that the keys are read and not given back.
func (in *input) terminal() (ok bool) {
	in.do(func() { ok = in.keys != nil })
	return ok
}

// pause keeps the keys in their channel until resume.
func (in *input) pause()  { in.do(func() { in.paused = true }) }
func (in *input) resume() { in.do(func() { in.paused = false }) }

// isCancelled reports a sign-in that is cancelled.
func (in *input) isCancelled() (yes bool) {
	in.do(func() { yes = in.cancelled })
	return yes
}

// stopped reports that no replace question is asked any more: cancelled, or
// a press or the end came while an only copy was stored with none left.
func (in *input) stopped() (yes bool) {
	in.do(func() { yes = in.cancelled || in.stopAsking })
	return yes
}

// stop ends the goroutine, and undoes the diversion and the hold. It may be
// called more than once.
func (in *input) stop() {
	in.stopOnce.Do(func() {
		close(in.quit)
		<-in.done
		in.stepCancel()
		in.undo()
		in.unhold()
	})
}

// countPresses is how many cancel keys one read holds: each Ctrl+C and
// Ctrl+D, and each lone Esc: an Esc alone in its read, or one followed by a
// control byte in the same read (a phone's Esc, then Enter), as
// auth.PasteReader.Feed reads it, but not inside a bracketed paste, which
// Feed does not read it in.
func countPresses(b []byte) int {
	if string(b) == "\x1b" {
		return 1
	}
	const pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"
	n := 0
	inPaste := false
	for i := 0; i < len(b); i++ {
		switch {
		case bytes.HasPrefix(b[i:], []byte(pasteStart)):
			inPaste = true
			i += len(pasteStart) - 1
		case bytes.HasPrefix(b[i:], []byte(pasteEnd)):
			inPaste = false
			i += len(pasteEnd) - 1
		case b[i] == 0x03 || b[i] == 0x04:
			n++
		case !inPaste && b[i] == 0x1b:
			switch {
			case i+1 < len(b) && auth.EscEndsLone(b[i+1]):
				n++
			case i+1 == len(b) && n > 0:
				n++ // the last of several presses in one read
			}
		}
	}
	return n
}
