package ui

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Copy the selected row's text with `y` (slice M3.10a1,
// docs/briefs/M3.10a1.md).

const (
	copiedHint = "copied — if nothing was copied, press v"
	osc52Start = "\x1b]52;c;"
)

// rawsOf is every tea.Raw output of cmd. A tea.Tick, such as the notice's,
// is not run: it writes nothing and would sleep.
func rawsOf(cmd tea.Cmd) []string {
	// A tick and the watch of a run of $BROWSER write nothing, and wait.
	if cmd == nil || strings.Contains(runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name(), "bubbletea/v2.Tick") ||
		strings.Contains(runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name(), "ui.watchRun.") {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.RawMsg:
		s, _ := msg.Msg.(string)
		return []string{s}
	case tea.BatchMsg:
		var out []string
		for _, c := range msg {
			out = append(out, rawsOf(c)...)
		}
		return out
	}
	return nil
}

// payloadOf is the text of cmd's one OSC 52 sequence; ok is false when
// cmd writes nothing. It fails on anything else written.
func payloadOf(t *testing.T, cmd tea.Cmd) (string, bool) {
	t.Helper()
	raws := rawsOf(cmd)
	if len(raws) == 0 {
		return "", false
	}
	if len(raws) != 1 || !strings.HasPrefix(raws[0], osc52Start) || !strings.HasSuffix(raws[0], "\x07") {
		t.Fatalf("written %q", raws)
	}
	// S-M11: only base64 between the ends.
	b, err := base64.StdEncoding.Strict().DecodeString(raws[0][len(osc52Start) : len(raws[0])-1])
	if err != nil {
		t.Fatalf("payload of %q: %v", raws[0], err)
	}
	return string(b), true
}

// copies fails unless cmd writes want.
func copies(t *testing.T, cmd tea.Cmd, want string) {
	t.Helper()
	got, ok := payloadOf(t, cmd)
	if !ok || got != want {
		t.Errorf("copied %q (%v), want %q", got, ok, want)
	}
}

// silent fails when cmd writes anything.
func silent(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if got := rawsOf(cmd); len(got) != 0 {
		t.Errorf("written %q", got)
	}
}

// copyShell is outShell with recs in place of its messages.
func copyShell(o Options, w, h int, recs ...rec) (*Shell, *outbox) {
	m, s := outShell(o, w, h)
	feed(m, replyView(m, recs...))
	return m, s
}

func mdRec(text string) rec {
	return rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text, markdown: true}
}

// C1 (B1, B9): one line is written at once, one sequence, and said.
func TestCopyOneLine(t *testing.T) {
	m, _ := copyShell(Options{}, 100, 30, adaRec)
	keys(m, "up")
	cmd := keys(m, "y")
	copies(t, cmd, adaRec.text)
	if m.confirm != nil || m.top() != modeSelection || noteText(m) != copiedHint {
		t.Errorf("confirm %v, mode %v, note %q", m.confirm != nil, m.top(), noteText(m))
	}
}

// C2 (B1): only the message's text; the client's own notice and a server's
// notice are copied too.
func TestCopyOnlyText(t *testing.T) {
	r := rec{id: at(4, 14, 30), log: at(4, 14, 31), from: "bob", name: "Bob", text: "new words",
		extra: map[string]any{
			"reply_to": map[string]any{"message_id": fmt.Sprint(adaRec.id)},
			"body":     map[string]any{"text": "new words", "embeds": []any{map[string]any{"embed_id": "e1", "kind": "image", "title": "cat"}}},
		},
		reactions: map[string][]string{"ada": {"🎉"}}}
	m, _ := copyShell(Options{}, 100, 30, adaRec, r)
	keys(m, "up")
	screen := plainScreen(m)
	for _, w := range []string{"↪", "▤ cat  image", "(edited)", "🎉"} {
		if !strings.Contains(screen, w) {
			t.Fatalf("the pane lacks %q:\n%s", w, screen)
		}
	}
	copies(t, keys(m, "y"), "new words")

	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a server notice")}}}})
	keys(m, "esc", "up")
	copies(t, keys(m, "y"), "a server notice")

	m.addOwn(m.cur, "history unavailable: gone — R retry", true, true)
	keys(m, "esc", "up")
	copies(t, keys(m, "y"), "history unavailable: gone — R retry")
}

// C3 (B1): a folded message is copied whole.
func TestCopyFolded(t *testing.T) {
	text := strings.TrimSuffix(strings.Repeat("line\n", 40), "\n")
	m, _ := copyShell(Options{}, 100, 30, mdRec(text))
	keys(m, "up")
	if !strings.Contains(plainScreen(m), "more line") {
		t.Fatalf("not folded:\n%s", plainScreen(m))
	}
	keys(m, "y")
	if m.confirm == nil || m.confirm.question != "copy 40 lines? y/N" {
		t.Fatalf("question %+v", m.confirm)
	}
	step(m, settleTime)
	copies(t, keys(m, "y"), text)
}

// C4 (B2): a wrapped paragraph is one line at any width.
func TestCopyWrapped(t *testing.T) {
	text := strings.TrimSpace(strings.Repeat("wrapped words ", 30))
	for _, w := range []int{30, 200} {
		m, _ := copyShell(Options{}, w, 30, mdRec(text))
		keys(m, "up")
		copies(t, keys(m, "y"), text)
		if m.confirm != nil {
			t.Errorf("width %d: asked %q", w, m.confirm.question)
		}
	}
}

// C6 (B3): a one-line fenced block asks nothing; a mention is the ID alone
// (B5).
func TestCopyCodeAndMention(t *testing.T) {
	m, _ := copyShell(Options{}, 100, 30, mdRec("```sh\nmake check\n```"))
	keys(m, "up")
	copies(t, keys(m, "y"), "make check")
	r := mdRec("ping @bob")
	r.mentions = []string{"bob"}
	m, _ = copyShell(Options{}, 100, 30, adaRec, r)
	keys(m, "up")
	copies(t, keys(m, "y"), "ping @bob")
}

// C12 (S-M11): a hostile message leaves nothing unsafe in the payload.
func TestCopyHostile(t *testing.T) {
	var f struct {
		Text string `json:"text"`
	}
	if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(hostile.All)+`MARK"}`), &f); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"raw": hostile.All + "MARK", "frame": f.Text} {
		for _, md := range []bool{false, true} {
			r := rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text, markdown: md}
			m, _ := copyShell(Options{}, 100, 30, r)
			keys(m, "up")
			cmd := keys(m, "y")
			if m.confirm != nil {
				step(m, settleTime)
				cmd = keys(m, "y")
			}
			got, ok := payloadOf(t, cmd)
			if !ok || !strings.Contains(got, "MARK") {
				t.Fatalf("%s markdown %v: copied %q (%v), note %q", name, md, got, ok, noteText(m))
			}
			hostile.Check(t, name, got, nil)
		}
	}
}

// copyOwnRows are the rows that hold text of yours, each with a way to select
// it from a fresh shell.
func copyOwnRows(typed string) map[string]func(m *Shell) {
	state := func(st client.EntryState, prep func(e *client.OutboxEntry)) func(m *Shell) {
		return func(m *Shell) {
			e := post(1, typed, st)
			if prep != nil {
				prep(&e)
			}
			feed(m, outboxOf(e))
			keys(m, "up")
		}
	}
	return map[string]func(m *Shell){
		"queued":  state(client.Queued, nil),
		"sending": state(client.Sending, nil),
		"no reply": state(client.Sending, func(e *client.OutboxEntry) {
			e.Written, e.NoReply, e.Stalled = time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC), true, true
		}),
		"rate limited": state(client.Queued, func(e *client.OutboxEntry) { e.RetryAt = time.Date(2026, 12, 8, 14, 31, 0, 0, time.UTC) }),
		"held":         state(client.Queued, func(e *client.OutboxEntry) { e.Held = true }),
		"failed":       state(client.Failed, func(e *client.OutboxEntry) { *e = denied(*e) }),
		"sent": func(m *Shell) {
			feed(m, outboxOf())
			feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1,
				Post: client.Post{RoomID: "general", Text: typed, Format: "markdown"}, User: "lars", MessageID: "9999999999999"}}}})
			keys(m, "up")
		},
	}
}

// C13 (B6, B9): your own rows copy what you typed, marks and all, and say
// `copied` alone.
func TestCopyYourRows(t *testing.T) {
	const typed = "**bold** `code` # x"
	for name, sel := range copyOwnRows(typed) {
		t.Run(name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 30)
			sel(m)
			copies(t, keys(m, "y"), typed)
			if noteText(m) != "copied" {
				t.Errorf("note %q", noteText(m))
			}
		})
	}
	// A post typed as //x is kept as /x.
	for name, sel := range copyOwnRows("/x") {
		t.Run("slash "+name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 30)
			sel(m)
			copies(t, keys(m, "y"), "//x")
		})
	}
}

// C13 (B6): a waiting command, an ended command's echo and an edit's save
// row.
func TestCopyCommandAndSaveRows(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, typed("/kick @bob **now**")...)
	keys(m, "enter")
	e := client.OutboxEntry{Key: 101, Method: proto.MethodCommand, State: client.Queued,
		Command: client.Command{RoomID: "general", Text: "/kick @bob **now**"}}
	feed(m, outboxOf(e))
	keys(m, "up")
	copies(t, keys(m, "y"), "/kick @bob **now**")
	if noteText(m) != "copied" {
		t.Errorf("waiting command: %q", noteText(m))
	}
	keys(m, "esc")
	feed(m, outboxOf(), doneMsg(done(e, nil)))
	keys(m, "up")
	if it := m.selItem(); it == nil || it.echo == nil {
		t.Fatalf("no echo selected:\n%s", plainScreen(m))
	}
	copies(t, keys(m, "y"), "/kick @bob **now**")
	if noteText(m) != "copied" {
		t.Errorf("echo: %q", noteText(m))
	}

	m, _, _ = editShell(Options{}, 100, 30)
	feed(m, outboxOf(saveOf(1, "/new **words**", client.Queued)))
	keys(m, "up", "k")
	if o := m.selOut(); o == nil || !o.under {
		t.Fatalf("no save row under the message selected:\n%s", plainScreen(m))
	}
	copies(t, keys(m, "y"), "/new **words**")
	if noteText(m) != "copied" {
		t.Errorf("save row: %q", noteText(m))
	}
}

// C14 (B7): two or more lines ask, at 100 and 44 columns, on a message and
// on an unsent row, and nothing is written before y.
func TestCopyAsks(t *testing.T) {
	for _, w := range []int{100, 44} {
		for name, prep := range map[string]func(m *Shell){
			"message": func(m *Shell) { feed(m, replyView(m, mdRec("one\ntwo\nthree"))) },
			"unsent":  func(m *Shell) { feed(m, outboxOf(post(1, "one\ntwo\nthree", client.Queued))) },
			// Kept as typed, and drawn as a line break each.
			"separators": func(m *Shell) { feed(m, outboxOf(post(1, "one\u2028two\u2029three", client.Queued))) },
		} {
			m, _ := copyShell(Options{}, w, 24, adaRec)
			prep(m)
			keys(m, "up")
			silent(t, keys(m, "y"))
			if m.confirm == nil || m.confirm.question != "copy 3 lines? y/N" || !m.confirm.anyNo || m.top() != modeConfirm {
				t.Fatalf("%s at %d: %+v", name, w, m.confirm)
			}
			if !strings.Contains(lastRow(m), "copy 3 lines?") {
				t.Errorf("%s at %d: status %q", name, w, lastRow(m))
			}
			checkGrid(t, m, w, 24)
		}
	}
}

// C14: the screen while it asks.
func TestCopyAskGolden(t *testing.T) {
	for _, w := range []int{100, 44} {
		t.Run(map[int]string{100: "wide", 44: "narrow"}[w], func(t *testing.T) {
			m, _ := copyShell(Options{}, w, 16, mdRec("one\ntwo"))
			keys(m, "up", "y")
			golden.RequireEqual(t, []byte(plainScreen(m)))
		})
	}
}

// C15 (B7): any key but y or Y says `not copied`; Y copies; a paste is
// left out.
func TestCopyAnswers(t *testing.T) {
	ask := func() *Shell {
		m, _ := copyShell(Options{}, 100, 30, mdRec("one\ntwo"))
		keys(m, "up", "y")
		step(m, settleTime)
		return m
	}
	for _, k := range []string{"n", "N", "esc", "enter", "ctrl+c", "x", "j"} {
		m := ask()
		silent(t, keys(m, k))
		if m.confirm != nil || m.top() != modeSelection || noteText(m) != "not copied" {
			t.Errorf("%q: confirm %v, mode %v, note %q", k, m.confirm != nil, m.top(), noteText(m))
		}
	}
	copies(t, keys(ask(), "Y"), "one\ntwo")
	m := ask()
	silent(t, feed(m, tea.PasteMsg{Content: "y"}))
	if m.confirm == nil || m.confirm.question != "copy 2 lines? y/N" {
		t.Errorf("after a paste: %+v", m.confirm)
	}
}

// C27 (B7): in its first half second the question takes no key, so a quick
// yy or a held y copies nothing.
func TestCopyQuestionSettles(t *testing.T) {
	m, _ := copyShell(Options{}, 100, 30, mdRec("one\ntwo"))
	keys(m, "up", "y")
	for _, k := range []string{"y", "Y", "n", "esc"} {
		silent(t, keys(m, k))
		if m.confirm == nil || m.top() != modeConfirm || noteText(m) != "" {
			t.Fatalf("%q answered at once: note %q", k, noteText(m))
		}
	}
	step(m, settleTime-time.Millisecond)
	silent(t, keys(m, "y"))
	step(m, time.Millisecond)
	copies(t, keys(m, "y"), "one\ntwo")
	if m.confirm != nil || noteText(m) != copiedHint {
		t.Errorf("confirm %v, note %q", m.confirm != nil, noteText(m))
	}
}

// C28 (B9): where the status bar has no room for the whole note it says the
// short one, whole.
func TestCopyNoteFits(t *testing.T) {
	for _, tc := range []struct {
		w     int
		ascii bool
		want  string
	}{
		{100, false, copiedHint},
		{44, false, "copied — no paste? press v"},
		{100, true, "copied - if nothing was copied, press v"},
		{44, true, "copied - no paste? press v"},
		// MESSAGES's badge and a space take 11 cells, the whole note 39.
		{50, false, copiedHint},
		{49, false, "copied — no paste? press v"},
	} {
		m, _ := copyShell(Options{ASCII: tc.ascii}, tc.w, 30, adaRec)
		keys(m, "up")
		copies(t, keys(m, "y"), adaRec.text)
		if got := strings.TrimSpace(strings.TrimPrefix(barText(m, tc.w), " MESSAGES ")); got != tc.want && !strings.HasPrefix(got, tc.want+"  ") {
			t.Errorf("%d columns, ascii %v: %q, want %q", tc.w, tc.ascii, got, tc.want)
		}
	}
}

// C16 (B7, B10): y copies the text first asked about, whatever became of
// the row, the room or the connection; the note names v only while v still
// opens on the message (B9).
func TestCopyKeepsText(t *testing.T) {
	note := map[string]string{"edited": copiedHint, "deleted": "copied", "dropped": "copied", "room changed": "copied", "signed out": "copied"}
	for name, change := range map[string]func(m *Shell, r rec){
		"edited": func(m *Shell, r rec) {
			r.log, r.text = at(4, 14, 40), "other\nwords\nnow"
			feed(m, replyView(m, adaRec, r))
		},
		"deleted": func(m *Shell, r rec) {
			r.log, r.extra = at(4, 14, 40), map[string]any{"deleted": true}
			feed(m, replyView(m, adaRec, r))
		},
		// Its neighbor takes the selection, and v would open on that.
		"dropped":      func(m *Shell, r rec) { feed(m, replyView(m, adaRec)) },
		"room changed": func(m *Shell, r rec) { m.goTo(roomRef{0, "random"}) },
		"signed out": func(m *Shell, r rec) {
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}, serverMsg{0, client.RoomList{Listed: true}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := mdRec("one\ntwo")
			m, _ := copyShell(Options{}, 100, 30, adaRec, r)
			keys(m, "up", "y")
			change(m, r)
			plainScreen(m)
			if m.confirm == nil {
				t.Fatal("the question closed")
			}
			if it := m.selItem(); name == "dropped" && (it == nil || !it.message()) {
				t.Fatal("no neighbor selected")
			}
			step(m, settleTime)
			copies(t, keys(m, "y"), "one\ntwo")
			if noteText(m) != note[name] {
				t.Errorf("note %q, want %q", noteText(m), note[name])
			}
		})
	}
}

// C17 (B8): rows with nothing to copy.
func TestCopyNothing(t *testing.T) {
	tombstone := bobRec
	tombstone.log, tombstone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	embedOnly := mdRec("")
	embedOnly.extra = map[string]any{"body": map[string]any{"text": "", "embeds": []any{map[string]any{"embed_id": "e1", "kind": "image"}}}}
	move := func(st client.EntryState) client.OutboxEntry {
		return client.OutboxEntry{Key: 1, Method: proto.MethodMessage, State: st,
			Save: &client.SaveInfo{Kind: client.SaveMove, Message: proto.LogID(adaRec.id), From: "general"}}
	}
	react := client.OutboxEntry{Key: 1, Method: proto.MethodReactions, State: client.Queued,
		React: &client.ReactInfo{Message: proto.LogID(adaRec.id), Adds: []string{"👍"}, Room: "general"}}
	for _, tc := range []struct {
		name string
		recs []rec
		prep func(m *Shell)
		sel  []string
		want string
	}{
		{"deleted", []rec{adaRec, tombstone}, nil, []string{"up"}, "can't copy a deleted message"},
		{"embed only", []rec{embedOnly}, nil, []string{"up"}, "no text to copy"},
		{"only a definition", []rec{mdRec("[r]: https://e.example/")}, nil, []string{"up"}, "no text to copy"},
		{"delete row", nil, func(m *Shell) { feed(m, outboxOf(delOf(1, client.Queued))) }, []string{"up", "k"}, "no text to copy"},
		{"move row", nil, func(m *Shell) { feed(m, outboxOf(move(client.Queued))) }, []string{"up", "k"}, "no text to copy"},
		{"reaction row", nil, func(m *Shell) { feed(m, outboxOf(react)) }, []string{"up", "k"}, "no text to copy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recs := tc.recs
			if recs == nil {
				recs = []rec{adaRec, bobRec}
			}
			m, _, _ := editShell(Options{}, 100, 30, recs...)
			if tc.prep != nil {
				tc.prep(m)
			}
			keys(m, tc.sel...)
			if tc.name == "delete row" || tc.name == "move row" || tc.name == "reaction row" {
				if o := m.selOut(); o == nil || !o.under {
					t.Fatalf("no row under the message selected:\n%s", plainScreen(m))
				}
			}
			silent(t, keys(m, "y"))
			if m.confirm != nil || noteText(m) != tc.want {
				t.Errorf("confirm %v, note %q, want %q", m.confirm != nil, noteText(m), tc.want)
			}
		})
	}
}

// C17 (B8): a delete's and a move's row at the room's bottom copy the text
// drawn there.
func TestCopyBottomSaveRows(t *testing.T) {
	gone := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "**old** words", markdown: true}
	for name, kind := range map[string]client.SaveKind{"delete": client.SaveDelete, "move": client.SaveMove} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := delShell(Options{}, 100, 30, bobRec)
			m.servers[0].saveBases = map[uint64]store.Message{1: {ID: proto.LogID(gone.id), Raw: []byte(gone.json())}}
			feed(m, outboxOf(client.OutboxEntry{Key: 1, Method: proto.MethodMessage, State: client.Queued,
				Save: &client.SaveInfo{Kind: kind, Message: proto.LogID(gone.id), From: "general"}}))
			keys(m, "up")
			copies(t, keys(m, "y"), "old words")
			if noteText(m) != "copied" {
				t.Errorf("note %q", noteText(m))
			}
		})
	}
}

// C17 (B8): gap, older and failure rows, and no row, do nothing.
func TestCopyNothingOnStateRows(t *testing.T) {
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _ := copyShell(Options{}, 100, 30, adaRec)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k")
		if it := m.selItem(); it == nil || it.local == nil {
			t.Fatalf("row %v not selected", k)
		}
		silent(t, keys(m, "y"))
		if m.confirm != nil || noteText(m) != "" {
			t.Errorf("row %v: confirm %v, note %q", k, m.confirm != nil, noteText(m))
		}
	}
	m, _ := outShell(Options{}, 100, 30)
	feed(m, replyView(m))
	keys(m, "esc")
	silent(t, keys(m, "y"))
	if noteText(m) != "" || m.confirm != nil {
		t.Errorf("empty room: %q", noteText(m))
	}
}

// C18 (B9; V-S-7): 100 KiB is copied; one byte more is refused before any
// question.
func TestCopyLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		n    int
		want string // "" for a copy
	}{
		{"at the limit", 100 << 10, ""},
		{"one more", 100<<10 + 1, "too large to copy; press v"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := strings.Repeat("a", tc.n)
			m, _ := copyShell(Options{}, 100, 30, rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text})
			keys(m, "up")
			cmd := keys(m, "y")
			if tc.want == "" {
				copies(t, cmd, text)
				return
			}
			silent(t, cmd)
			if m.confirm != nil || noteText(m) != tc.want {
				t.Errorf("confirm %v, note %q", m.confirm != nil, noteText(m))
			}
		})
	}
	// Many lines over the limit ask nothing, and an unsent row has no v.
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, strings.Repeat("a\n", 100<<10), client.Queued)))
	keys(m, "up")
	silent(t, keys(m, "y"))
	if m.confirm != nil || noteText(m) != "too large to copy" {
		t.Errorf("unsent: confirm %v, note %q", m.confirm != nil, noteText(m))
	}
}

// C19 (B10): disconnected, and after a sign-out; nothing is sent, and the
// selection and MESSAGES stay.
func TestCopyOffline(t *testing.T) {
	m, s := copyShell(Options{}, 100, 30, adaRec, bobRec)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, "up", "k")
	sel := m.pv.sel
	copies(t, keys(m, "y"), adaRec.text)
	if m.pv.sel != sel || m.top() != modeSelection || len(s.posts) != 0 || len(s.cmds) != 0 {
		t.Errorf("sel %v, mode %v, posts %d", m.pv.sel, m.top(), len(s.posts))
	}

	m, s = outShell(Options{}, 100, 30)
	m.servers = m.servers[:1]
	feed(m, outboxOf(post(1, "not sent yet", client.Queued)))
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}, serverMsg{0, client.RoomList{Listed: true}})
	keys(m, "up")
	if o := m.selOut(); o == nil {
		t.Fatalf("no unsent row selected:\n%s", plainScreen(m))
	}
	copies(t, keys(m, "y"), "not sent yet")
	if m.top() != modeSelection || len(s.posts) != 0 {
		t.Errorf("mode %v, posts %d", m.top(), len(s.posts))
	}
}

// C20 (B11): the help lists `y` for any server; the selection hint and an
// unsent row's keys have none.
func TestCopyHelpAndHints(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	m.servers[0].caps = nil
	found := false
	for _, l := range m.helpRows(80) {
		found = found || strings.Contains(l.styled(true, true), "Copy the text")
	}
	if !found {
		t.Error("the help lacks Copy the text")
	}
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	keys(m, "up")
	if bar := lastRow(m); strings.Contains(bar, "y copy") || strings.Contains(bar, " y ") {
		t.Errorf("status %q", bar)
	}
}
