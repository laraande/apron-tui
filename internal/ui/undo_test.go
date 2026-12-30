package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Slice M4.1d1 (docs/briefs/M4.1d1.md): undo, the keys that delete to an
// end of the line, and Ctrl+Y.

// undoShell is #general with an empty input and a clock in the test's hand.
func undoShell() (*Shell, *time.Time) {
	m, _ := outShell(Options{}, 100, 30)
	return m, manual(m)
}

// at is the input with | at the cursor.
func atCursor(m *Shell) string {
	return string(m.draft[:m.pos()]) + "|" + string(m.draft[m.pos():])
}

// undone presses Ctrl+Z once for each of want, the input after each.
func undone(t *testing.T, m *Shell, want ...string) {
	t.Helper()
	for _, w := range want {
		keys(m, "ctrl+z")
		if got := atCursor(m); got != w {
			t.Errorf("after ctrl+z: %q, want %q", got, w)
		}
	}
}

// nothingToUndo presses Ctrl+Z, which must leave the text and say so.
func nothingToUndo(t *testing.T, m *Shell) {
	t.Helper()
	before := atCursor(m)
	keys(m, "ctrl+z")
	if got := atCursor(m); got != before || noteText(m) != "nothing to undo" {
		t.Errorf("ctrl+z: %q from %q, bar %q", got, before, noteText(m))
	}
}

// C1 (B1, B2): a step of typing is a word with what follows it, however the
// characters arrive.
func TestUndoTyping(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(m *Shell)
		want []string
	}{
		"one at a time": {func(m *Shell) { keys(m, typed("see the log")...) }, []string{"see the |", "see |", "|"}},
		"in events": {func(m *Shell) {
			for _, s := range []string{"see", " the", " log"} {
				feed(m, tea.KeyPressMsg{Text: s})
			}
		}, []string{"see the |", "see |", "|"}},
		"in one event": {func(m *Shell) { feed(m, tea.KeyPressMsg{Text: "see the log"}) }, []string{"see the |", "see |", "|"}},
		"line breaks": {func(m *Shell) {
			keys(m, typed("see")...)
			keys(m, "ctrl+j")
			keys(m, typed("the")...)
			keys(m, "ctrl+j", "ctrl+j")
			keys(m, typed("log")...)
		}, []string{"see\nthe\n\n|", "see\n|", "|"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := undoShell()
			tc.run(m)
			undone(t, m, tc.want...)
			nothingToUndo(t, m)
		})
	}
}

// C2 (B1, B2): a run of Backspace, and one of Delete, is one step.
func TestUndoDeleteRuns(t *testing.T) {
	m, _ := undoShell()
	keys(m, typed("abcdef")...)
	keys(m, "backspace", "backspace", "backspace")
	undone(t, m, "abcdef|", "|")
	// Delete, from the middle.
	keys(m, typed("abcdef")...)
	keys(m, "left", "left", "left", "left", "delete", "delete")
	undone(t, m, "ab|cdef")
	// A move between two runs makes two steps.
	keys(m, "ctrl+e", "backspace", "left", "backspace")
	undone(t, m, "abcd|e", "abcdef|")
	keys(m, "ctrl+a", "delete", "right", "delete")
	undone(t, m, "b|cdef", "|abcdef")
	// A step undone ends the run: the next Backspace is its own.
	keys(m, "ctrl+e", "backspace", "ctrl+z", "backspace", "backspace")
	undone(t, m, "abcdef|")
}

// C3 (B3): each of these is a step of its own, and a key that changes no
// text is none.
func TestUndoSteps(t *testing.T) {
	for name, tc := range map[string]struct {
		set  string // typed first
		run  func(m *Shell)
		want string // after one Ctrl+Z
	}{
		"ctrl+w":        {"ab cd", func(m *Shell) { keys(m, "ctrl+w") }, "ab cd|"},
		"alt+backspace": {"ab cd", func(m *Shell) { feed(m, mod(tea.KeyBackspace, tea.ModAlt)) }, "ab cd|"},
		"ctrl+k":        {"ab cd", func(m *Shell) { keys(m, "left", "left", "ctrl+k") }, "ab |cd"},
		"ctrl+u":        {"ab cd", func(m *Shell) { keys(m, "left", "ctrl+u") }, "ab c|d"},
		"ctrl+y":        {"ab cd", func(m *Shell) { keys(m, "ctrl+w", "ctrl+y") }, "ab |"},
		"paste":         {"ab", func(m *Shell) { feed(m, tea.PasteMsg{Content: " one two"}) }, "ab|"},
		"fenced paste": {"ab", func(m *Shell) {
			feed(m, tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
			step(m, settleTime)
			keys(m, "y")
		}, "ab|"},
		"history": {"draft", func(m *Shell) {
			m.remember("earlier words")
			keys(m, "ctrl+r", "enter")
		}, "draft|"},
		"nothing changed": {"ab cd", func(m *Shell) { keys(m, "right", "delete", "left", "right", "ctrl+y") }, "ab |"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := undoShell()
			keys(m, typed(tc.set)...)
			tc.run(m)
			if name == "history" && string(m.draft) != "earlier words" {
				t.Fatalf("no recall: %q", string(m.draft))
			}
			undone(t, m, tc.want)
		})
	}
}

// C3 (B3): a choice in each kind of list is a step of its own.
func TestUndoListChoice(t *testing.T) {
	for name, word := range map[string]string{"command": "/re", "room": "#ran", "person": "@bo", "emoji": ":smil"} {
		t.Run(name, func(t *testing.T) {
			m, _ := undoShell()
			withMembers(m, "bob")
			keys(m, typed(word)...)
			if !m.compShown() {
				t.Fatalf("no list for %q", word)
			}
			cpress(m, "enter")
			if string(m.draft) == word {
				t.Fatalf("nothing chosen: %q, bar %q", string(m.draft), noteText(m))
			}
			undone(t, m, word+"|")
		})
	}
}

// C4 (B4): each text has its own steps, which go with it. Text typed with
// no room in view: TestN6_RoomlessDraftUndoSteps.
func TestUndoPerText(t *testing.T) {
	general, ops := roomRef{0, "general"}, roomRef{0, "ops"}
	t.Run("rooms", func(t *testing.T) {
		m, _ := undoShell()
		keys(m, typed("one two")...)
		goRoom(m, ops)
		nothingToUndo(t, m)
		keys(m, typed("ops")...)
		undone(t, m, "|")
		goRoom(m, general)
		undone(t, m, "one |")
		// Emptied by a deletion, then left.
		keys(m, typed("x")...)
		keys(m, "ctrl+u")
		goRoom(m, ops)
		goRoom(m, general)
		undone(t, m, "one x|", "one |", "|")
	})
	t.Run("edit and title", func(t *testing.T) {
		for _, open := range []string{"e", "t"} {
			m, _, _ := editShell(Options{}, 100, 30)
			keys(m, typed("half")...)
			keys(m, "shift+up", "k", open)
			if m.edit == nil {
				t.Fatalf("%s: nothing open, bar %q", open, noteText(m))
			}
			text := string(m.draft)
			nothingToUndo(t, m)
			keys(m, "!")
			undone(t, m, text+"|")
			nothingToUndo(t, m)
			keys(m, "!", "esc")
			undone(t, m, "|")
		}
	})
	t.Run("an edit saved", func(t *testing.T) {
		m, _, l := editShell(Options{}, 100, 30)
		keys(m, typed("half")...)
		keys(m, "shift+up", "k", "e", "!", "enter")
		if len(l.calls) != 1 || m.edit != nil {
			t.Fatalf("calls %+v", l.calls)
		}
		undone(t, m, "|")
	})
	t.Run("command line", func(t *testing.T) {
		m, _ := undoShell()
		keys(m, typed("half")...)
		keys(m, "esc", "/")
		keys(m, typed("nick")...)
		undone(t, m, "/|")
		nothingToUndo(t, m)
		keys(m, "esc", "esc")
		undone(t, m, "|")
	})
	t.Run("sent and run", func(t *testing.T) {
		for _, line := range []string{"hello", "/nick Ada"} {
			m, _ := undoShell()
			keys(m, typed(line)...)
			keys(m, "enter")
			if len(m.draft) != 0 {
				t.Fatalf("%q kept: %q", line, noteText(m))
			}
			nothingToUndo(t, m)
		}
	})
	t.Run("refused", func(t *testing.T) {
		m, _ := undoShell()
		keys(m, typed("/quit now")...)
		keys(m, "enter")
		undone(t, m, "/quit |")
	})
	t.Run("a room open to read", func(t *testing.T) {
		m, _, _, _ := joiningShell(t, Options{}, 100, 30)
		keys(m, "esc", "t")
		if m.edit == nil {
			t.Fatalf("no title: %q in %v", noteText(m), m.cur)
		}
		text := string(m.draft)
		keys(m, "!")
		goRoom(m, general)
		openFirstNotJoined(m)
		if m.cur != labRef || !m.reading() || m.edit == nil {
			t.Fatalf("back in %v, edit %v, bar %q", m.cur, m.edit != nil, noteText(m))
		}
		undone(t, m, text+"|")
	})
	t.Run("a line that ran", func(t *testing.T) {
		// It was typed over the draft, which comes back with its steps.
		m, _ := undoShell()
		keys(m, typed("half done")...)
		keys(m, "esc", "/")
		keys(m, typed("nick Ada")...)
		keys(m, "enter")
		if m.slash != nil || string(m.draft) != "half done" {
			t.Fatalf("line %v, draft %q, bar %q", m.slash != nil, string(m.draft), noteText(m))
		}
		m.toInput()
		undone(t, m, "half |", "|")
		nothingToUndo(t, m)
	})
	t.Run("a thread made", func(t *testing.T) {
		m, _, r := titleShell(Options{}, 100, 30)
		keys(m, typed("half done")...)
		keys(m, "shift+up", "k", "t")
		if !m.titling() {
			t.Fatalf("no title: %q", noteText(m))
		}
		keys(m, "!", "enter")
		if len(r.rooms) != 1 || m.edit != nil || string(m.draft) != "half done" {
			t.Fatalf("calls %+v, title %v, draft %q", r.rooms, m.edit != nil, string(m.draft))
		}
		m.toInput()
		undone(t, m, "half |", "|")
	})
}

// C4 (B4, B5): text typed with no room in view takes its steps along to the
// room that comes into view, but where a draft waits there.
func TestN6_RoomlessDraftUndoSteps(t *testing.T) {
	for _, emptied := range []bool{false, true} {
		for _, waits := range []string{"", "text", "emptied"} {
			m := bareShell(Options{}, 100, 30)
			keys(m, typed("typed words")...)
			if emptied {
				keys(m, "ctrl+u")
			}
			ref := roomRef{0, "general"}
			d := textOf([]rune("held"))
			switch waits {
			case "text":
				d.change(undoOwn, 4, 4, []rune(" on"))
			case "emptied":
				d = textOf([]rune("gone"))
				d.change(undoOwn, 0, 4, nil)
			}
			if waits != "" {
				m.drafts = map[roomRef]draftState{ref: {text: d}}
			}
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}},
				serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms"}}}},
				serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}}}})
			if m.cur != ref {
				t.Fatalf("in %v", m.cur)
			}
			name := "emptied " + map[bool]string{false: "no", true: "yes"}[emptied] + ", waits " + waits
			switch {
			case !emptied && waits == "text":
				if got := atCursor(m); got != "held on\ntyped words|" {
					t.Errorf("%s: %q", name, got)
				}
				nothingToUndo(t, m)
			case !emptied:
				keys(m, "ctrl+z")
				if got := atCursor(m); got != "typed |" {
					t.Errorf("%s: %q", name, got)
				}
			case waits == "text":
				keys(m, "ctrl+z")
				if got := atCursor(m); got != "held|" {
					t.Errorf("%s: %q", name, got)
				}
			case waits == "emptied":
				keys(m, "ctrl+z")
				if got := atCursor(m); got != "gone|" {
					t.Errorf("%s: %q", name, got)
				}
			default:
				keys(m, "ctrl+z")
				if got := atCursor(m); got != "typed words|" {
					t.Errorf("%s: %q", name, got)
				}
			}
			if len(m.drafts) != 0 {
				t.Errorf("%s: drafts left %v", name, m.drafts)
			}
		}
	}
}

// C5 (B5): after a change that is no step, Ctrl+Z stops.
func TestUndoStopsAtOtherChanges(t *testing.T) {
	for _, draft := range []string{"", "half"} {
		t.Run("e on an unsent message "+draft, func(t *testing.T) {
			m, _ := queueShell(post(1, "unsent", client.Failed))
			selectKey(t, m, 1)
			keys(m, "i")
			keys(m, typed(draft)...)
			selectKey(t, m, 1)
			keys(m, "e")
			if !strings.HasPrefix(string(m.draft), "unsent") {
				t.Fatalf("draft %q, bar %q", string(m.draft), noteText(m))
			}
			nothingToUndo(t, m)
		})
	}
	t.Run("e on a failed save", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30, bobRec)
		m.discard = func(int, uint64) (client.OutboxEntry, bool) { return client.OutboxEntry{}, true }
		feed(m, outboxOf(failed(saveOf(1, "new words", client.Failed), client.Unavailable)))
		keys(m, typed("half")...)
		keys(m, "shift+up", "e")
		if m.editing() || string(m.draft) != "new words\nhalf" {
			t.Fatalf("not loaded: %q, bar %q", string(m.draft), noteText(m))
		}
		nothingToUndo(t, m)
	})
	t.Run("a refused command's line", func(t *testing.T) {
		m, _ := undoShell()
		cmd := client.Command{RoomID: "general", Text: "/kick @bob"}
		keys(m, typed("half")...)
		keys(m, "ctrl+u")
		feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: cmd, Err: nope}}}})
		if string(m.draft) != cmd.Text {
			t.Fatalf("not put back: %q, bar %q", string(m.draft), noteText(m))
		}
		nothingToUndo(t, m)
	})
	t.Run("a line taken out by a sign-in", func(t *testing.T) {
		m, _, _ := addShell(t, SignInOutcome{User: ada()})
		finish(t, m, addLineCmd(m, "/add-server chat2.example"))
		if len(m.draft) != 0 {
			t.Fatalf("draft %q, bar %q", string(m.draft), noteText(m))
		}
		nothingToUndo(t, m)
	})
	t.Run("a line taken out by /join", func(t *testing.T) {
		m, _, _ := joinShell(Options{}, 100, 30)
		keys(m, typed("/join Lab")...)
		m.joinAccepted(joinWait{ref: m.cur, text: "/join Lab"})
		if len(m.draft) != 0 {
			t.Fatalf("draft %q", string(m.draft))
		}
		nothingToUndo(t, m)
	})
}

// C6 (B4): Ctrl+Z while /join waits leaves a text the answer does not take;
// one of the four keys while /upload looks ends the look, also when Ctrl+Z
// brings the line back.
func TestUndoWhileWaiting(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	keys(m, typed("/join Den")...)
	keys(m, "enter")
	if len(rec.asks) == 0 || string(m.draft) != "/join Den" {
		t.Fatalf("not waiting: draft %q, bar %q", string(m.draft), noteText(m))
	}
	keys(m, "ctrl+z")
	feed(m, listing(0, client.NotJoinedRoom{ID: "den", Title: "Den", Members: -1}))
	if string(m.draft) != "/join " {
		t.Errorf("draft %q", string(m.draft))
	}
	for name, ks := range map[string][]string{
		"ctrl+k": {"left", "ctrl+k"},
		"ctrl+u": {"ctrl+u"},
		"ctrl+y": {"ctrl+y"},
		"ctrl+z": {"ctrl+z"},
		"back":   {"ctrl+u", "ctrl+z"},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, d := uploadShell(t, Options{}, 100, 30)
			keys(m, "x", "ctrl+w")
			keys(m, typed("/upload a.png")...)
			m.comp.closed = true
			cmd := keys(m, "enter")
			if m.look == nil {
				t.Fatalf("no look: %q", noteText(m))
			}
			keys(m, ks...)
			lookDone(t, m, cmd)
			if m.confirm != nil || len(s.posts) != 0 || m.look != nil {
				t.Errorf("asked %q, look %v", askedText(m), m.look != nil)
			}
			d.closed(t, 0)
		})
	}
}

// FuzzUndo (C7; B1, B2, B3, B6): each Ctrl+Z gives the text and cursor from
// before the last step not yet taken back, by a model of B2 and B3, and no
// earlier draft's array changes.
func FuzzUndo(f *testing.F) {
	f.Add([]byte("aa bb\x00\x00\x07\x07"))
	f.Add([]byte("ab cd\x01\x01\x04\x02\x02\x05\x06\x07\x07\x07\x07\x07\x07"))
	f.Add([]byte("x y\x03z\x08\x09\x0a\x07\x07\x07\x07"))
	f.Fuzz(func(t *testing.T, ops []byte) {
		ops = ops[:min(len(ops), 100)]
		m, now := undoShell()
		type state struct {
			text string
			pos  int
		}
		var model []state
		var kept, copies [][]rune
		run, runAt := undoOwn, 0 // the open run and where it left the cursor
		for _, op := range ops {
			*now = now.Add(2 * killHold) // no Ctrl+K is held
			before := state{string(m.draft), m.pos()}
			kept, copies = append(kept, m.draft), append(copies, slices.Clone(m.draft))
			kind := undoOwn
			switch op {
			case 1:
				kind = undoBack
				keys(m, "backspace")
			case 2:
				kind = undoDel
				keys(m, "delete")
			case 3:
				keys(m, "left")
				continue
			case 4:
				keys(m, "right")
				continue
			case 5:
				keys(m, "ctrl+w")
			case 6:
				keys(m, "ctrl+u")
			case 7:
				keys(m, "ctrl+z")
				want := before
				if n := len(model); n > 0 {
					want, model = model[n-1], model[:n-1]
					run = undoOwn
				}
				if string(m.draft) != want.text || m.pos() != want.pos {
					t.Fatalf("ctrl+z: %q at %d, want %q at %d (ops %q)", string(m.draft), m.pos(), want.text, want.pos, ops)
				}
				continue
			case 8:
				if m.pos() == len(m.draft) {
					continue // the switcher
				}
				keys(m, "ctrl+k")
			case 9:
				keys(m, "ctrl+y")
			case 10:
				feed(m, tea.PasteMsg{Content: "p q"})
			case 11:
				kind = undoWord
				keys(m, "ctrl+j")
			default:
				kind = undoWord
				keys(m, string([]rune{[]rune("ab é")[int(op)%4]}))
			}
			if string(m.draft) == before.text {
				continue // no step
			}
			joins := false
			switch {
			case kind != run:
			case kind == undoWord:
				d := []rune(before.text)
				c := m.draft[m.pos()-1]
				space := func(r rune) bool { return r == ' ' || r == '\n' }
				joins = before.pos == runAt && !(before.pos > 0 && space(d[before.pos-1]) && !space(c))
			case kind == undoBack || kind == undoDel:
				joins = before.pos == runAt
			}
			if !joins {
				model = append(model, before)
			}
			run, runAt = kind, m.pos()
		}
		for i := range kept {
			if !slices.Equal(kept[i], copies[i]) {
				t.Fatalf("draft %d changed in place: %q, was %q", i, string(kept[i]), string(copies[i]))
			}
		}
	})
}

// C8 (B6): at most 200 steps and maxDraft deleted runes are kept, the last
// step always, and a letter keeps no copy of a long draft.
func TestUndoBounds(t *testing.T) {
	m, _ := undoShell()
	for range 1000 {
		feed(m, tea.KeyPressMsg{Text: "a "})
	}
	if len(m.past.steps) != undoSteps {
		t.Errorf("%d steps", len(m.past.steps))
	}
	held := func() int {
		n := 0
		for _, s := range m.past.steps {
			n += len(s.del)
		}
		if n != m.past.held {
			t.Errorf("held %d, counted %d", n, m.past.held)
		}
		return n
	}
	m, _ = undoShell()
	full := strings.Repeat("x", maxDraft-2000)
	for range 3 {
		feed(m, tea.PasteMsg{Content: full})
		keys(m, "ctrl+u")
		if got := held(); got > maxDraft {
			t.Errorf("held %d", got)
		}
	}
	keys(m, "ctrl+z")
	if string(m.draft) != full {
		t.Errorf("the last deletion: %d runes", len(m.draft))
	}
	m, _ = undoShell()
	feed(m, tea.PasteMsg{Content: strings.Repeat("x", maxDraft)})
	keys(m, "ctrl+u", "ctrl+z")
	if len(m.draft) != maxDraft {
		t.Errorf("a full draft: %d runes", len(m.draft))
	}
	m, _ = undoShell()
	m.replaceText([]rune(strings.Repeat("x", maxDraft-10)))
	keys(m, "a")
	if len(m.past.steps) != 1 || len(m.past.steps[0].del) != 0 || held() != 0 {
		t.Errorf("%d steps, held %d", len(m.past.steps), held())
	}
}

// C9 (B7): Ctrl+K deletes to the end of the line typed, does nothing at the
// end of a line with more under it, and else opens the switcher.
func TestDeleteToLineEnd(t *testing.T) {
	long := strings.Repeat("word ", 20)
	for _, tc := range []struct{ name, draft, want, mode string }{
		{"middle", "ab|cd", "ab|", "WRITE"},
		{"start", "|abcd", "|", "WRITE"},
		{"first of several", "a|b\ncd\nef", "a|\ncd\nef", "WRITE"},
		{"middle of several", "ab\n|cd\nef", "ab\n|\nef", "WRITE"},
		{"a wrapped line", "aa |" + long + "\nz", "aa |\nz", "WRITE"},
		{"spaces only", "ab|   ", "ab|", "WRITE"},
		{"a line's end", "ab|\ncd", "ab|\ncd", "WRITE"},
		{"an empty line", "ab\n|\ncd", "ab\n|\ncd", "WRITE"},
		{"the text's end", "ab|", "ab|", "WRITE>SWITCH"},
		{"an empty input", "|", "|", "WRITE>SWITCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := moveShell(tc.draft)
			keys(m, "ctrl+k")
			if got := atCursor(m); got != tc.want || badges(m) != tc.mode {
				t.Errorf("%q %s, want %q %s", got, badges(m), tc.want, tc.mode)
			}
		})
	}
	m := moveShell("ab|cd")
	keys(m, "esc", "ctrl+k")
	if badges(m) != "WRITE>MESSAGES>SWITCH" || string(m.draft) != "abcd" {
		t.Errorf("from MESSAGES: %s, %q", badges(m), string(m.draft))
	}
}

// C10 (B8): the words, the short ones where the long do not fit, and none
// where the command line ended.
func TestDeleteToLineEndWords(t *testing.T) {
	for w, want := range map[int]string{100: "deleted to the end · Ctrl+Y puts it back", 44: "Ctrl+Y puts it back"} {
		m, _ := outShell(Options{}, w, 30)
		keys(m, typed("hello")...)
		keys(m, "ctrl+a", "ctrl+k")
		bar := statusBar(m)
		if !strings.Contains(bar, want) || w == 44 && strings.Contains(bar, "deleted") {
			t.Errorf("%d columns: %q", w, bar)
		}
	}
	m, _ := undoShell()
	keys(m, "esc", "/")
	keys(m, typed("nick")...)
	keys(m, "ctrl+a", "ctrl+k")
	if m.slash != nil || noteText(m) != "" {
		t.Errorf("command line %v, bar %q", m.slash != nil, noteText(m))
	}
}

// C11 (B9): held down, Ctrl+K deletes once and then does nothing.
func TestDeleteToLineEndHeld(t *testing.T) {
	const words = "deleted to the end · Ctrl+Y puts it back"
	held := func(t *testing.T, m *Shell, now *time.Time, mode string) {
		t.Helper()
		before := atCursor(m)
		for range 5 {
			*now = now.Add(900 * time.Millisecond)
			keys(m, "ctrl+k")
		}
		if got := atCursor(m); got != before || badges(m) != mode {
			t.Errorf("held: %q %s, want %q %s", got, badges(m), before, mode)
		}
	}
	m, now := undoShell()
	keys(m, typed("hello")...)
	keys(m, "ctrl+a", "ctrl+k")
	held(t, m, now, "WRITE")
	if noteText(m) != words {
		t.Errorf("bar %q", noteText(m))
	}
	*now = now.Add(time.Second)
	keys(m, "ctrl+k")
	if badges(m) != "WRITE>SWITCH" {
		t.Errorf("after a second: %s", badges(m))
	}
	// The words stay while the key is held, past the time a notice has.
	m, now = undoShell()
	keys(m, typed("hello")...)
	keys(m, "ctrl+a", "ctrl+k")
	first := noticeTick{m.notice.at}
	held(t, m, now, "WRITE")
	*now = now.Add(900 * time.Millisecond)
	if keys(m, "ctrl+k") == nil {
		t.Error("held: the words have no end")
	}
	feed(m, first)
	if noteText(m) != words {
		t.Fatalf("held past the first notice's end: bar %q", noteText(m))
	}
	feed(m, noticeTick{m.notice.at})
	if m.notice != nil {
		t.Errorf("the words stay: %q", noteText(m))
	}
	// Another notice that took their place stays.
	m, now = undoShell()
	keys(m, typed("hello")...)
	keys(m, "ctrl+a", "ctrl+k")
	*now = now.Add(50 * time.Millisecond)
	m.say("something else", stPlain)
	held(t, m, now, "WRITE")
	if noteText(m) != "something else" {
		t.Errorf("over another notice: bar %q", noteText(m))
	}
	// At a line's end.
	m, now = undoShell()
	keys(m, typed("ab")...)
	keys(m, "ctrl+j", "c", "up", "ctrl+a", "ctrl+k")
	held(t, m, now, "WRITE")
	// Where the command line ended.
	m, now = undoShell()
	keys(m, "esc", "/")
	keys(m, typed("nick")...)
	keys(m, "ctrl+a", "ctrl+k")
	held(t, m, now, "WRITE>MESSAGES")
	if noteText(m) != "" {
		t.Errorf("the command line ended: bar %q", noteText(m))
	}
	// With a list open, which stays.
	m, now = undoShell()
	keys(m, typed("/re x")...)
	keys(m, "left", "left")
	m.comp.closed = false
	keys(m, "ctrl+k")
	if !m.compShown() {
		t.Fatalf("no list: %q", atCursor(m))
	}
	held(t, m, now, "WRITE")
	if !m.compShown() {
		t.Error("the list closed")
	}
	// The room goes: the next draft is untouched.
	m, now = undoShell()
	m.drafts = map[roomRef]draftState{{0, "ops"}: {text: textOf([]rune("ops words"))}}
	m.drafts[roomRef{0, "ops"}] = draftState{text: draftText{draft: []rune("ops words"), back: 5}}
	keys(m, typed("hello")...)
	keys(m, "ctrl+a", "ctrl+k")
	goRoom(m, roomRef{0, "ops"})
	held(t, m, now, "WRITE")
	// Another key, a paste, a click or the wheel ends it.
	for name, end := range map[string]func(m *Shell){
		"a key":   func(m *Shell) { keys(m, "right") },
		"a paste": func(m *Shell) { feed(m, tea.PasteMsg{Content: ""}) },
		"a click": func(m *Shell) { feed(m, tea.MouseClickMsg{X: 90, Y: 1, Button: tea.MouseRight}) },
		"a wheel": func(m *Shell) { feed(m, wheelAt(tea.MouseWheelDown, 1, 29)) },
	} {
		m, _ := undoShell()
		keys(m, typed("hello")...)
		keys(m, "ctrl+a", "ctrl+k")
		end(m)
		m.toInput()
		keys(m, "ctrl+k")
		if badges(m) != "WRITE>SWITCH" {
			t.Errorf("%s: %s", name, badges(m))
		}
	}
}

// C12 (B10): Ctrl+U deletes from the line's start to the cursor.
func TestDeleteToLineStart(t *testing.T) {
	long := strings.Repeat("word ", 20)
	for _, tc := range []struct{ name, draft, want string }{
		{"middle", "ab|cd", "|cd"},
		{"end", "abcd|", "|"},
		{"start", "|abcd", "|abcd"},
		{"first line", "ab|\ncd\nef", "|\ncd\nef"},
		{"a middle line's end", "ab\ncd|\nef", "ab\n|\nef"},
		{"a middle line's start", "ab\n|cd\nef", "ab\n|cd\nef"},
		{"last line", "ab\ncd\ne|f", "ab\ncd\n|f"},
		{"last line's start", "ab\n|cd", "ab\n|cd"},
		{"a wrapped line", "z\n" + long + "|tail", "z\n|tail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := moveShell(tc.draft)
			keys(m, "ctrl+u")
			if got := atCursor(m); got != tc.want || badges(m) != "WRITE" {
				t.Errorf("%q %s, want %q", got, badges(m), tc.want)
			}
		})
	}
}

// C13 (B11): Ctrl+Y puts back what was deleted last.
func TestPutBack(t *testing.T) {
	for name, tc := range map[string]struct {
		keys []string
		want string
	}{
		"nothing":            {nil, "one two|"},
		"ctrl+w":             {[]string{"ctrl+w", "ctrl+y"}, "one two|"},
		"ctrl+u":             {[]string{"ctrl+u", "ctrl+y"}, "one two|"},
		"ctrl+k":             {[]string{"ctrl+a", "ctrl+k", "ctrl+y"}, "one two|"},
		"after backspace":    {[]string{"ctrl+w", "backspace", "ctrl+y"}, "onetwo|"},
		"after delete":       {[]string{"ctrl+w", "ctrl+a", "delete", "ctrl+y"}, "two|ne "},
		"ctrl+w twice":       {[]string{"ctrl+w", "ctrl+w", "ctrl+y"}, "one two|"},
		"u then k":           {[]string{"left", "left", "ctrl+u", "ctrl+k", "ctrl+y"}, "one two|"},
		"k then u":           {[]string{"left", "left", "ctrl+k", "ctrl+u", "ctrl+y"}, "one two|"},
		"a move between":     {[]string{"ctrl+w", "left", "ctrl+w", "ctrl+y"}, "one| "},
		"a letter between":   {[]string{"ctrl+w", "x", "ctrl+w", "ctrl+y"}, "one x|"},
		"twice":              {[]string{"ctrl+w", "ctrl+y", "ctrl+y"}, "one twotwo|"},
		"ctrl+h then ctrl+w": {[]string{"ctrl+h", "ctrl+w", "ctrl+y"}, "one tw|"},
	} {
		t.Run(name, func(t *testing.T) {
			m, now := undoShell()
			keys(m, typed("one two")...)
			for _, k := range tc.keys {
				*now = now.Add(2 * killHold)
				keys(m, k)
			}
			if name == "nothing" {
				keys(m, "ctrl+y")
				if noteText(m) != "nothing to put back" {
					t.Errorf("bar %q", noteText(m))
				}
			}
			if got := atCursor(m); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
	m, _ := undoShell()
	keys(m, typed("one two")...)
	feed(m, mod(tea.KeyBackspace, tea.ModAlt))
	keys(m, "ctrl+y")
	if got := atCursor(m); got != "one two|" {
		t.Errorf("alt+backspace: %q", got)
	}
	m, _ = undoShell()
	keys(m, typed("carry")...)
	keys(m, "ctrl+w")
	goRoom(m, roomRef{0, "ops"})
	keys(m, "ctrl+y")
	if string(m.draft) != "carry" {
		t.Errorf("in another room: %q", string(m.draft))
	}
	m, _, _ = editShell(Options{}, 100, 30)
	keys(m, typed("carry")...)
	keys(m, "ctrl+w")
	keys(m, "up", "k", "e")
	text := string(m.draft)
	keys(m, "ctrl+y")
	if m.edit == nil || string(m.draft) != text+"carry" {
		t.Errorf("in an edit: %q", string(m.draft))
	}
}

// C14 (B12): what Ctrl+Y inserts is treated as a paste is.
func TestPutBackAsPaste(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	m.yank = []rune("two\nlines")
	keys(m, "up", "k", "t")
	if !m.titling() {
		t.Fatalf("no title: %q", noteText(m))
	}
	m.clearText()
	keys(m, "ctrl+y")
	if string(m.draft) != "two lines" {
		t.Errorf("title %q", string(m.draft))
	}
	m, _ = undoShell()
	m.yank = []rune("12345")
	m.replaceText([]rune(strings.Repeat("x", maxDraft-2)))
	keys(m, "ctrl+y")
	if len(m.draft) != maxDraft || !strings.Contains(noteText(m), "the rest was left out") {
		t.Errorf("%d runes, bar %q", len(m.draft), noteText(m))
	}
	m, _ = undoShell()
	m.yank = []rune(strings.Repeat("x\n", 30))
	keys(m, "ctrl+y")
	if m.confirm != nil || len(m.draft) != 60 {
		t.Errorf("asked %v, %d runes", m.confirm != nil, len(m.draft))
	}
	// A tab that an edit loaded.
	m, _, _ = editShell(Options{UpEditsLast: true}, 100, 30,
		rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "a\tb"})
	keys(m, "up")
	if !m.editing() || string(m.draft) != "a\tb" {
		t.Fatalf("edit %v: %q, bar %q", m.editing(), string(m.draft), noteText(m))
	}
	keys(m, "ctrl+u", "ctrl+y")
	if string(m.draft) != "a\tb" {
		t.Errorf("in the edit: %q", string(m.draft))
	}
	keys(m, "esc", "ctrl+y")
	if m.editing() || string(m.draft) != "a b" {
		t.Errorf("in the draft: %q", string(m.draft))
	}
}

// C14 (B12): in an edit too, what was pasted comes back as it was, the
// characters that loading a message would remove included.
func TestPutBackInEditExact(t *testing.T) {
	word := string([]rune{0x5E9, 0x5B8, 0x5BC, 0x5C1, 0x591, 0x594}) // five marks on a letter
	for name, text := range map[string]string{
		"five marks":     word,
		"U+FEFF":         "a" + string(rune(0xFEFF)) + "b",
		"U+0600":         "a" + string(rune(0x600)) + "1",
		"line separator": "a" + string(rune(0x2028)) + "b",
	} {
		for _, k := range []string{"ctrl+w", "ctrl+u"} {
			t.Run(name+" "+k, func(t *testing.T) {
				m, _, _ := editShell(Options{UpEditsLast: true}, 100, 30,
					rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "x\ty "})
				keys(m, "up")
				if !m.editing() {
					t.Fatalf("no edit: %q", noteText(m))
				}
				feed(m, tea.PasteMsg{Content: text})
				before := string(m.draft)
				if before != "x\ty "+text {
					t.Fatalf("pasted: %+q", before)
				}
				keys(m, k, "ctrl+y")
				if got := string(m.draft); got != before {
					t.Errorf("%+q, want %+q", got, before)
				}
			})
		}
	}
}

// C15 (B13): a key that changes the text counts as typing and ends the wait
// for a new room; one that changes nothing does neither.
func TestUndoKeysCountAsTyping(t *testing.T) {
	for name, tc := range map[string]struct {
		set, keys []string
		changes   bool
	}{
		"ctrl+k":       {typed("ab"), []string{"left", "ctrl+k"}, true},
		"ctrl+u":       {typed("ab"), []string{"ctrl+u"}, true},
		"ctrl+y":       {append(typed("ab cd"), "ctrl+w"), []string{"ctrl+y"}, true},
		"ctrl+z":       {typed("ab cd"), []string{"ctrl+z"}, true},
		"ctrl+u none":  {typed("ab"), []string{"ctrl+a", "ctrl+u"}, false},
		"ctrl+y none":  {typed("ab"), []string{"ctrl+y"}, false},
		"ctrl+z none":  {nil, []string{"ctrl+z"}, false},
		"ctrl+k alone": {append(typed("ab"), "ctrl+j", "c", "up", "ctrl+e"), []string{"ctrl+k"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := undoShell()
			keys(m, tc.set...)
			handed := hookTyping(m)
			m.following = true
			keys(m, tc.keys...)
			if got := len(handed()) > 0; got != tc.changes {
				t.Errorf("handed %v", got)
			}
			if m.following == tc.changes {
				t.Errorf("following %v", m.following)
			}
		})
	}
}

// C16 (B14): the keys with a list open.
func TestDeleteKeysOverList(t *testing.T) {
	for name, word := range map[string]string{"command": "/re", "room": "#ran", "person": "@bo", "emoji": ":smil"} {
		open := func(t *testing.T) *Shell {
			t.Helper()
			m, _ := undoShell()
			withMembers(m, "bob")
			keys(m, typed(word)...)
			if !m.compShown() {
				t.Fatalf("no list for %q", word)
			}
			return m
		}
		t.Run(name, func(t *testing.T) {
			// Text after the cursor, typed past the word: the list stays.
			m := open(t)
			keys(m, "space", "x", "left", "left")
			keys(m, "backspace", word[len(word)-1:]) // the list opens again
			if !m.compShown() {
				t.Fatalf("no list at %q, bar %q", atCursor(m), noteText(m))
			}
			keys(m, "ctrl+k")
			if string(m.draft) != word || !m.compShown() || badges(m) != "WRITE" {
				t.Errorf("ctrl+k: %q, shown %v, %s", string(m.draft), m.compShown(), badges(m))
			}
			m = open(t)
			keys(m, "ctrl+k")
			if string(m.draft) != word || m.compShown() || badges(m) != "WRITE>SWITCH" {
				t.Errorf("ctrl+k at the end: %q, %s", string(m.draft), badges(m))
			}
			m = open(t)
			keys(m, "ctrl+u")
			if len(m.draft) != 0 || m.compShown() {
				t.Errorf("ctrl+u: %q", string(m.draft))
			}
			m = open(t)
			keys(m, "ctrl+y") // nothing to put back
			if !m.compShown() {
				t.Error("ctrl+y with nothing closed it")
			}
			m.yank = []rune("s")
			keys(m, "ctrl+y")
			if string(m.draft) != word+"s" || m.compShown() {
				t.Errorf("ctrl+y: %q, shown %v", string(m.draft), m.compShown())
			}
			keys(m, "ctrl+z")
			if string(m.draft) != word || m.compShown() {
				t.Errorf("ctrl+z opened one: %q, %v", string(m.draft), m.compShown())
			}
			m = open(t)
			keys(m, "ctrl+z")
			if m.compShown() {
				t.Errorf("ctrl+z: shown at %q", string(m.draft))
			}
			m = open(t)
			m.startAnew()
			keys(m, "ctrl+z")
			if !m.compShown() {
				t.Error("ctrl+z with nothing closed it")
			}
		})
	}
}

// C17 (B15): on the command line.
func TestUndoOnCommandLine(t *testing.T) {
	for _, ks := range [][]string{{"ctrl+a", "ctrl+k"}, {"ctrl+u"}} {
		m, _ := undoShell()
		keys(m, typed("half")...)
		keys(m, "esc", "/")
		keys(m, typed("nick")...)
		keys(m, ks...)
		if m.slash != nil || string(m.draft) != "half" {
			t.Errorf("%v: line %v, draft %q", ks, m.slash != nil, string(m.draft))
		}
	}
	m, _ := undoShell()
	keys(m, "esc", "/")
	keys(m, typed("nick Ada")...)
	undone(t, m, "/nick |", "/|")
	nothingToUndo(t, m)
	if m.slash == nil {
		t.Error("the line ended")
	}
}

// C18 (B16): where the Esc of an Alt key stays in the input, the key alone
// does nothing.
func TestUndoKeysAfterEsc(t *testing.T) {
	for name, set := range map[string]func() *Shell{
		"reply": func() *Shell {
			m, _ := undoShell()
			keys(m, "esc", "r")
			keys(m, typed("ab cd")...)
			return m
		},
		"edit": func() *Shell {
			m, _, _ := editShell(Options{}, 100, 30)
			keys(m, typed("ab cd")...)
			keys(m, "shift+up", "k", "e")
			return m
		},
		"title": func() *Shell {
			m, _, _ := editShell(Options{}, 100, 30)
			keys(m, typed("ab cd")...)
			keys(m, "shift+up", "k", "t")
			return m
		},
		"list": func() *Shell {
			m, _ := undoShell()
			keys(m, typed("ab :smil")...)
			return m
		},
	} {
		for _, k := range []rune{'k', 'u', 'y', 'z'} {
			t.Run(name+" "+string(k), func(t *testing.T) {
				want := set()
				want.yank = []rune("yanked")
				var move []string
				if name != "list" { // a move would close the list
					move = []string{"left"}
				}
				keys(want, move...)
				keys(want, "esc")
				m := set()
				m.yank = []rune("yanked")
				keys(m, move...)
				feed(m, mod(k, tea.ModCtrl|tea.ModAlt))
				if atCursor(m) != atCursor(want) || badges(m) != badges(want) {
					t.Errorf("%q %s, want %q %s", atCursor(m), badges(m), atCursor(want), badges(want))
				}
			})
		}
	}
}

// C19 (B17): elsewhere Ctrl+Y and Ctrl+Z change nothing.
func TestUndoKeysElsewhere(t *testing.T) {
	for name, open := range map[string][]string{
		"menu":     {"esc", "h", "m"},
		"message":  {"esc", "enter"},
		"switcher": {"ctrl+o"},
		"history":  {"ctrl+r"},
		"help":     {"esc", "?"},
		"prefs":    {"esc", ","},
		"panel":    {"f3"},
		"view":     {"esc", "v"},
		"react":    {"esc", "+"},
		"paste":    nil,
		"messages": {"esc"},
		"rooms":    {"esc", "h"},
	} {
		t.Run(name, func(t *testing.T) {
			m := mouseShell(Options{}, 100, 24)
			srvFrame(m, 0, "Example Chat", "rooms", "history", "status", "reactions")
			keys(m, typed("ab cd")...)
			m.yank = []rune("yanked")
			keys(m, open...)
			if name == "paste" {
				feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
			}
			if name != "messages" && name != "rooms" && badges(m) == "WRITE" && m.menu == nil && m.msgMenu == nil {
				t.Fatalf("nothing opened")
			}
			draft, mode, off := atCursor(m), badges(m), m.mouseOff
			for _, k := range []string{"ctrl+y", "ctrl+z"} {
				keys(m, k)
				if atCursor(m) != draft || badges(m) != mode || m.mouseOff != off {
					t.Errorf("%s: %q %s, mouse off %v", k, atCursor(m), badges(m), m.mouseOff)
				}
			}
		})
	}
	// The questions: the large paste's is above.
	for _, k := range []string{"ctrl+y", "ctrl+z"} {
		// Any key but y answers no, but not while it settles.
		for _, settle := range []bool{false, true} {
			m, _ := undoShell()
			keys(m, typed("ab cd")...)
			m.yank = []rune("yanked")
			said := ""
			m.ask(&confirmState{question: "really? y/N", anyNo: true, settle: settle, opened: m.clock(),
				yes: func() tea.Cmd { said = "yes"; return nil }, no: func() tea.Cmd { said = "no"; return nil }})
			keys(m, k)
			if settle && (said != "" || !m.asking()) || !settle && said != "no" || atCursor(m) != "ab cd|" || m.mouseOff {
				t.Errorf("%s, settling %v: %q, asking %v, %q", k, settle, said, m.asking(), atCursor(m))
			}
		}
		// Ctrl+C's, with a message unsent.
		m, _ := queueShell(post(1, "unsent", client.Queued))
		keys(m, typed("ab cd")...)
		m.yank = []rune("yanked")
		keys(m, "ctrl+c")
		if !m.asking() || !m.confirm.quit {
			t.Fatalf("no quit question: %q", noteText(m))
		}
		keys(m, k)
		if !m.asking() || atCursor(m) != "ab cd|" || m.mouseOff {
			t.Errorf("%s on the quit question: asking %v, %q", k, m.asking(), atCursor(m))
		}
	}
}

// C21 (B18, B20): the hint names /mouse only where `/` opens a command
// line.
func TestMouseHintWhereNoLine(t *testing.T) {
	for _, off := range []bool{false, true} {
		on := "/mouse select text"
		if off {
			on = "mouse off · /mouse"
		}
		for name, tc := range map[string]struct {
			set  func() *Shell
			line bool
		}{
			"write, empty": {func() *Shell { m, _ := undoShell(); return m }, true},
			"write, draft": {func() *Shell { m, _ := undoShell(); keys(m, "a"); return m }, false},
			"messages":     {func() *Shell { m, _ := undoShell(); keys(m, "a", "esc"); return m }, true},
			"rooms":        {func() *Shell { m, _ := undoShell(); keys(m, "esc", "h"); return m }, true},
			"messages, edit": {func() *Shell {
				m, _, _ := editShell(Options{}, 100, 30)
				keys(m, "up", "k", "e", "shift+up")
				return m
			}, false},
			"rooms, title": {func() *Shell {
				m, _, _ := editShell(Options{}, 100, 30)
				keys(m, "up", "k", "t", "shift+up", "h")
				return m
			}, false},
			"messages, command line": {func() *Shell {
				m, _ := undoShell()
				keys(m, "esc", "/")
				keys(m, "shift+up")
				return m
			}, false},
		} {
			m := tc.set()
			m.mouseOff = off
			feed(m, tea.WindowSizeMsg{Width: 200, Height: 30})
			m.notice = nil
			bar := strings.TrimRight(ansi.Strip(statusBar(m)), " ")
			switch {
			case tc.line:
				if !strings.HasSuffix(bar, on) {
					t.Errorf("%s (off %v): %q", name, off, bar)
				}
			case off:
				if !strings.HasSuffix(bar, "mouse off") {
					t.Errorf("%s (off %v): %q %s", name, off, bar, badges(m))
				}
			case strings.Contains(bar, "mouse"):
				t.Errorf("%s (off %v): %q", name, off, bar)
			}
		}
	}
}

// C22 (B19): the welcome screen asks for no mouse; once signed in, `mouse`
// holds.
func TestWelcomeLeavesMouse(t *testing.T) {
	for _, off := range []bool{false, true} {
		m := shellWith(Options{MouseOff: off}, 72, 24, nil)
		if m.View().MouseMode != tea.MouseModeNone {
			t.Errorf("off %v: welcome asks for the mouse", off)
		}
		m.ask(&confirmState{question: "really? y/N", short: "really? y/N", no: func() tea.Cmd { return nil }})
		if m.View().MouseMode != tea.MouseModeNone {
			t.Errorf("off %v: a question over it asks for the mouse", off)
		}
		keys(m, "n")
		fa := withAccounts(m, SignInOutcome{User: ada()})
		keys(m, typed("chat.example")...)
		finish(t, m, keys(m, "enter"))
		want := tea.MouseModeCellMotion
		if off {
			want = tea.MouseModeNone
		}
		if m.welcome || len(fa.runs) != 1 || m.View().MouseMode != want {
			t.Errorf("off %v: welcome %v, MouseMode %v", off, m.welcome, m.View().MouseMode)
		}
	}
}

// C24 (S-M11, B12): a hostile message loaded with e, deleted, put back and
// undone, in the edit and in a draft, draws nothing hostile.
func TestUndoHostile(t *testing.T) {
	m, _, _ := editShell(Options{UpEditsLast: true}, 100, 30,
		rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "a" + hostile.All + "END"})
	keys(m, "up")
	if !m.editing() {
		t.Fatalf("no edit: %q", noteText(m))
	}
	plain := screen(mouseShell(Options{}, 100, 30))
	check := func(step string) {
		t.Helper()
		m.notice = nil
		hostile.Check(t, step, screen(m), hostile.Styles(plain))
	}
	now := manual(m)
	for range 20 {
		keys(m, "ctrl+a")
		*now = now.Add(2 * killHold)
		if m.pos() < len(m.draft) {
			keys(m, "ctrl+k")
		}
		check("deleted")
		keys(m, "ctrl+y")
		check("put back")
		keys(m, "ctrl+z")
		check("undone")
		keys(m, "up")
	}
	keys(m, "ctrl+e", "ctrl+u", "esc")
	check("the draft")
	keys(m, "ctrl+y")
	check("put back in the draft")
	keys(m, "ctrl+z")
	check("undone in the draft")
}

// C23 (B20): help names the four keys, their words whole on a phone, and
// Ctrl+U on no other row.
func TestHelpDeleteKeys(t *testing.T) {
	m, _ := outShell(Options{}, 44, 200)
	keys(m, "esc", "?")
	var words []string
	for _, r := range strings.Split(plainScreen(m), "\n") {
		words = append(words, strings.Fields(r)...)
	}
	all := strings.Join(words, " ")
	for _, want := range []string{
		"Ctrl+K Delete to the end of the line, if text follows",
		"Ctrl+U Delete to the start of the line",
		"Ctrl+Y Put back what was deleted",
		"Ctrl+Z Undo",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in %q", want, all)
		}
	}
	if n := strings.Count(all, "Ctrl+U"); n != 1 {
		t.Errorf("Ctrl+U %d times", n)
	}
}
