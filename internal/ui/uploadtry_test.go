package ui

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// `Try again` of a failed upload (slice M4.2a9, docs/briefs/M4.2a9.md).

// endedWrite is the OutboxChanged that ends the write of post key in err, the
// file sent as user.
func endedWrite(key uint64, room, user string, err error, taken bool) serverMsg {
	return uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: key, RoomID: room, Name: "a.png", Size: 820},
		Err: err, User: user, Taken: taken})
}

// failPost sends line, a /upload, with its y, and gives it a red row.
func failPost(t *testing.T, m *Shell, s *outbox, line, user string, err error, taken bool) *failedUpload {
	t.Helper()
	uploadEnter(t, m, line)
	answerY(m)
	p := s.posts[len(s.posts)-1]
	feed(m, endedWrite(uint64(len(s.posts)), p.RoomID, user, err, taken))
	return m.failed[len(m.failed)-1]
}

// tryShell is uploadShell with the red row of a refused `/upload a.png the
// cap`, sent as lars.
func tryShell(t *testing.T, w int) (*Shell, *outbox, *disk) {
	t.Helper()
	m, s, d := uploadShell(t, Options{}, w, 30)
	failPost(t, m, s, "/upload a.png the cap", "lars", errFull, true)
	return m, s, d
}

// openMenu selects the newest red row and opens its menu.
func openMenu(t *testing.T, m *Shell) {
	t.Helper()
	for k := 0; k < 4 && !m.selecting(); k++ {
		past(m)
		keys(m, "esc")
	}
	keys(m, "G")
	for k := 0; k < 40; k++ {
		if it := m.selItem(); it != nil && it.lost != nil {
			break
		}
		keys(m, "up")
	}
	past(m)
	keys(m, "enter")
	if m.msgMenu == nil {
		t.Fatalf("no menu, bar %q:\n%s", noteText(m), plainScreen(m))
	}
	past(m)
}

// chooseTry chooses `Try again` in the open menu, without ending the look.
func chooseTry(m *Shell) tea.Cmd { return keys(m, "enter") }

// tryAsk chooses `Try again` on the newest red row and ends the look.
func tryAsk(t *testing.T, m *Shell) {
	t.Helper()
	openMenu(t, m)
	lookDone(t, m, chooseTry(m))
}

func opens(d *disk) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.asked)
}

// C1, C2 (B1, B2): the menu's rows, whatever the failure was, in a room open
// to read too; Enter on the row opens no file.
func TestUploadAgainMenu(t *testing.T) {
	want := []string{"Try again", "Copy text", "Discard"}
	for name, tc := range map[string]struct {
		err   error
		taken bool
	}{
		"refused":     {errFull, true},
		"no answer":   {safeget.ErrNoAnswer, true},
		"no address":  {safeget.ErrNoWriteURL, false},
		"session end": {context.Canceled, true},
	} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		failPost(t, m, s, "/upload a.png", "lars", tc.err, tc.taken)
		openMenu(t, m)
		if got := menuWords(m); !slices.Equal(got, want) || len(opens(d)) != 1 {
			t.Errorf("%s: %q, opened %q", name, got, opens(d))
		}
		if m.msgMenu.rows[0].letter != "" {
			t.Errorf("%s: a letter", name)
		}
	}
	m, s, _, _ := uploadReading(t)
	uploadEnter(t, m, "/upload a.png")
	answerY(m)
	feed(m, endedWrite(1, s.posts[0].RoomID, "lars", errFull, true))
	openMenu(t, m)
	if got := menuWords(m); !slices.Equal(got, want) {
		t.Errorf("open to read: %q", got)
	}
}

// C2 (B2): with another user ID the row says so, a held Enter does not choose
// it, and the file goes as the user of now.
func TestUploadAgainOtherUser(t *testing.T) {
	m, s, d := uploadShell(t, Options{}, 100, 30)
	failPost(t, m, s, "/upload a.png", "guest_1", errFull, true)
	keys(m, "esc")
	past(m)
	keys(m, "enter")
	if got := menuWords(m); got[0] != "Try again as @lars" {
		t.Fatalf("%q", got)
	}
	keys(m, "enter")
	if m.msgMenu == nil || m.look != nil {
		t.Fatal("a held Enter chose it")
	}
	past(m)
	lookDone(t, m, keys(m, "enter"))
	if got := askedText(m); got != "send a.png (2.1 MB) to #general? y/N" {
		t.Fatalf("asked %q", got)
	}
	answerY(m)
	if len(s.posts) != 2 || len(d.asked) != 2 {
		t.Errorf("posts %d, bar %q", len(s.posts), noteText(m))
	}
}

// C3, C4 (B3): each refusal says its words, opens nothing and keeps the row
// and the menu's row, and ends no look.
func TestUploadAgainRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
		want string
	}{
		{"not connected", func(m *Shell) { feed(m, state(client.Backoff, "")) }, "! not connected, nothing sent"},
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut, "denied")) }, "is not signed in: nothing sent"},
		{"no capability", func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "history") }, "this server doesn't take files"},
	} {
		m, _, d := tryShell(t, 100)
		tc.do(m)
		row := m.failed[0]
		if tc.name == "signed out" {
			// The view left the server's rooms with the sign-out.
			m.tryAgain(row)
		} else {
			openMenu(t, m)
			keys(m, "enter")
		}
		if !strings.Contains(noteText(m), tc.want) || len(opens(d)) != 1 || len(m.failed) != 1 || m.look != nil {
			t.Errorf("%s: bar %q, opened %q", tc.name, noteText(m), opens(d))
		}
		if tc.name != "signed out" {
			openMenu(t, m)
			if got := menuWords(m); got[0] != "Try again" {
				t.Errorf("%s: rows %q", tc.name, got)
			}
		}
	}
	// The room is gone, and the row is in the first room.
	m, s, d := uploadShell(t, Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	feed(m, nil)
	failPost(t, m, s, "/upload a.png", "lars", errFull, true)
	name := m.failed[0].room.String()
	feed(m, roomsLeave(0, "ops"))
	openMenu(t, m)
	keys(m, "enter")
	if got, want := noteText(m), name+" is no longer open: nothing sent"; got != want {
		t.Errorf("bar %q, want %q", got, want)
	}
	if len(opens(d)) != 1 || len(s.posts) != 1 || len(m.failed) != 1 {
		t.Errorf("opened %q, posts %d, rows %d", opens(d), len(s.posts), len(m.failed))
	}
	feed(m, roomsPut(0, client.Room{ID: "ops", Title: "ops", Tracked: true}))
	m.goTo(roomRef{0, "ops"})
	feed(m, nil)
	tryAsk(t, m)
	if askedText(m) == "" {
		t.Errorf("the room back: bar %q", noteText(m))
	}

	// No room to send to.
	m, _, _ = tryShell(t, 100)
	row := m.failed[0]
	row.roomID = ""
	if cmd := m.tryAgain(row); cmd == nil || noteText(m) != "! no room to send to yet: nothing sent" || m.look != nil {
		t.Errorf("no room: %q", noteText(m))
	}

	// A refusal ends no look under way.
	m, _, _ = tryShell(t, 100)
	openMenu(t, m)
	chooseTry(m)
	l := m.look
	feed(m, state(client.Backoff, ""))
	openMenu(t, m)
	keys(m, "enter")
	if m.look != l || noteText(m) != "! not connected, nothing sent" {
		t.Errorf("look ended, bar %q", noteText(m))
	}
}

// C5 (B4): the path as first typed, opened apart from Update; what /upload
// refuses, a try refuses, and the red row stays.
func TestUploadAgainOpens(t *testing.T) {
	for _, line := range []string{"/upload 'a.png'", `/upload "a.png" cap`, `/upload ~/a.png`, `/upload a\.png two words`, `/upload a\ b.png cap`} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		d.write(t, "a b.png", 10)
		base := "a.png"
		if strings.Contains(line, "b.png") {
			base = "a b.png"
		}
		failPost(t, m, s, line, "lars", errFull, true)
		openMenu(t, m)
		cmd := chooseTry(m)
		if len(opens(d)) != 1 || noteText(m) != "looking at "+base+"…" {
			t.Errorf("%s: opened in Update: %q, bar %q", line, opens(d), noteText(m))
		}
		lookDone(t, m, cmd)
		if got := opens(d); len(got) != 2 || got[0] != got[1] || filepath.Base(got[1]) != base {
			t.Errorf("%s: paths %q", line, got)
		}
	}
	for name, tc := range map[string]struct {
		do   func(m *Shell, d *disk)
		want string
	}{
		"not found": {func(_ *Shell, d *disk) { _ = os.Remove(filepath.Join(d.dir, "a.png")) }, "not found on build-box"},
		"our own": {func(_ *Shell, d *disk) {
			_ = os.Remove(filepath.Join(d.dir, "a.png"))
			_ = os.WriteFile(filepath.Join(d.dir, "state", "tok"), []byte("x"), 0o600)
			_ = os.Symlink(filepath.Join(d.dir, "state", "tok"), filepath.Join(d.dir, "a.png"))
		}, "apron-tui"},
		"over the limits": {func(m *Shell, _ *disk) { feed(m, uploadServer(map[string]int64{"*/*": 10})) }, "a.png is too large for the server: at most 10 B"},
	} {
		m, s, d := tryShell(t, 100)
		tc.do(m, d)
		tryAsk(t, m)
		if m.confirm != nil || !strings.Contains(noteText(m), tc.want) || len(m.failed) != 1 || m.look != nil || len(s.posts) != 1 {
			t.Errorf("%s: bar %q, asked %q", name, noteText(m), askedText(m))
		}
	}
}

// symlinked makes a.png a link to real.png.
func symlinked(t *testing.T, d *disk) {
	t.Helper()
	real := filepath.Join(d.dir, "real.png")
	if err := os.Rename(filepath.Join(d.dir, "a.png"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(d.dir, "a.png")); err != nil {
		t.Fatal(err)
	}
}

// C6, C7 (B5, B6): the question of now; after no answer and after a session's
// end with the whole file taken, "may already be sent".
func TestUploadAgainQuestion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		taken bool
		link  bool
		read  bool
		want  string
	}{
		{"refused", errFull, true, false, false, "send a.png (900 B) to #general? y/N"},
		{"refused link", errFull, true, true, false, "send a.png (→ DIR/real.png, 900 B) to #general? y/N"},
		{"refused read", errFull, true, false, true, "join #Lab and send a.png (900 B)? y/N"},
		{"no answer", safeget.ErrNoAnswer, false, false, false, "a.png may already be sent; send it again? y/N"},
		{"ended whole", context.Canceled, true, false, false, "a.png may already be sent; send it again? y/N"},
		{"ended halfway", context.Canceled, false, false, false, "send a.png (900 B) to #general? y/N"},
		{"no answer link", safeget.ErrNoAnswer, true, true, false, "a.png (→ DIR/real.png) may already be sent; send it again? y/N"},
		{"no answer read", safeget.ErrNoAnswer, true, false, true, "a.png may already be sent; join #Lab and send it again? y/N"},
	} {
		var m *Shell
		var s *outbox
		var d *disk
		if tc.read {
			m, s, d, _ = uploadReading(t)
		} else {
			m, s, d = uploadShell(t, Options{}, 100, 30)
		}
		failPost(t, m, s, "/upload a.png", "lars", tc.err, tc.taken)
		d.write(t, "a.png", 900)
		if tc.link {
			symlinked(t, d)
		}
		if tc.read {
			// The join is no longer on its way.
			m.servers[0].agreed = nil
		}
		tryAsk(t, m)
		if got, want := askedText(m), strings.ReplaceAll(tc.want, "DIR", d.dir); got != want {
			t.Errorf("%s: %q, want %q, bar %q", tc.name, got, want, noteText(m))
		}
	}
	long := strings.Repeat("n", 60) + ".png"
	for _, w := range []int{60, 40} {
		m, s, d := uploadShell(t, Options{}, w, 30)
		d.write(t, long, 900)
		failPost(t, m, s, "/upload "+long, "lars", safeget.ErrNoAnswer, true)
		tryAsk(t, m)
		bar := statusBar(m)
		if !strings.Contains(bar, "nnnn") || !strings.Contains(bar, " may be sent; send again? y/N") {
			t.Errorf("%d: %q", w, bar)
		}
		t.Run(strconv.Itoa(w), func(t *testing.T) { golden.RequireEqual(t, []byte(screen(m))) })
	}
	q := uploadAsk{again: true, join: true, arrow: "→ ", name: sanitize.Line("s.png"), base: sanitize.Line("a.png"), real: sanitize.Line("/x/a.png")}
	if got, want := q.short(), "→ a.png may be sent; join, send again? y/N"; got != want {
		t.Errorf("%q", got)
	}
}

// C8 (B7): any key but y is a no, after the half second.
func TestUploadAgainAnswers(t *testing.T) {
	for _, k := range []string{"n", "esc", "enter", "x", "ctrl+c"} {
		m, s, d := tryShell(t, 100)
		tryAsk(t, m)
		keys(m, k)
		if m.confirm == nil && k != "ctrl+c" {
			// Ctrl+C is no settled key: it is a no at once.
			t.Errorf("%s answered in the first half second", k)
		}
		step(m, enterAgain)
		if k != "ctrl+c" {
			keys(m, k)
		}
		if m.confirm != nil || noteText(m) != nothingSent || len(s.posts) != 1 || len(m.failed) != 1 || m.look != nil {
			t.Errorf("%s: asked %q, bar %q", k, askedText(m), noteText(m))
		}
		d.closed(t, 1)
	}
	// An Enter within a second of the one that chose the row does nothing.
	m, _, _ := tryShell(t, 100)
	openMenu(t, m)
	cmd := chooseTry(m)
	lookDone(t, m, cmd)
	step(m, settleTime)
	keys(m, "enter")
	if m.confirm == nil {
		t.Error("the second Enter answered")
	}
}

// C9 (B7): looked at again at the y.
func TestUploadAgainStoppedAtYes(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
		want string
	}{
		{"room gone", func(m *Shell) { feed(m, roomsLeave(0, "general")) }, "nothing sent: #general is no longer open"},
		{"drop", func(m *Shell) { feed(m, state(client.Backoff, "")) }, "! not connected, nothing sent"},
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut, "denied")) }, "nothing sent"},
		{"another user_id", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		}, "nothing sent: you are signed in as another account now"},
		{"lower limits", func(m *Shell) { feed(m, uploadServer(map[string]int64{"*/*": 10})) }, "a.png is too large for the server: at most 10 B"},
		{"no capability", func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "history") }, "this server doesn't take files"},
		{"another room in view", func(m *Shell) {
			m.goTo(roomRef{0, "ops"})
			feed(m, nil)
		}, "nothing sent: #general is no longer open"},
		{"room back, another in view", func(m *Shell) {
			feed(m, roomsLeave(0, "general"))
			feed(m, roomsPut(0, client.Room{ID: "general", Title: "general", Tracked: true}))
			if m.cur.id == "general" || m.viewRoom(roomRef{0, "general"}) == nil {
				t.Fatalf("view %v, or the room is not back", m.cur)
			}
		}, "nothing sent: #general is no longer open"},
	} {
		m, s, d := tryShell(t, 100)
		tryAsk(t, m)
		tc.do(m)
		if m.confirm == nil {
			t.Errorf("%s: the question went", tc.name)
			continue
		}
		answerY(m)
		if len(s.posts) != 1 || m.look != nil || len(m.failed) != 1 || !strings.Contains(noteText(m), tc.want) {
			t.Errorf("%s: posts %d, bar %q", tc.name, len(s.posts), noteText(m))
		}
		d.closed(t, 1)
	}
	// A join that failed meanwhile asks the join's question.
	m, s, _, _ := uploadReading(t)
	uploadEnter(t, m, "/upload a.png")
	answerY(m)
	feed(m, endedWrite(1, "lab", "lars", errFull, true))
	join := pendingJoin(client.Queued)
	join.Key = 9
	feed(m, outboxOf(join))
	tryAsk(t, m)
	if got := askedText(m); got != "send a.png (2.1 MB) to #Lab? y/N" {
		t.Fatalf("asked %q, bar %q", got, noteText(m))
	}
	feed(m, outboxOf(denied(join)))
	answerY(m)
	if got := askedText(m); got != "join #Lab and send a.png (2.1 MB)? y/N" || len(s.posts) != 1 {
		t.Fatalf("at y: %q", got)
	}
	answerY(m)
	if len(s.posts) != 2 || !s.posts[1].Join {
		t.Errorf("posts %+v", s.posts)
	}
}

// C10 (B8): the question waits under what covers the messages; another room
// and the input end the look silently; a moved selection does not.
func TestUploadAgainHeld(t *testing.T) {
	for name, open := range map[string][2]string{"help": {"?", "esc"}, "switcher": {"ctrl+k", "esc"}, "rooms": {"left", "right"}} {
		m, _, d := tryShell(t, 100)
		openMenu(t, m)
		cmd := chooseTry(m)
		keys(m, open[0])
		if m.top() == modeSelection {
			t.Fatalf("%s: nothing over the messages", name)
		}
		lookDone(t, m, cmd)
		if m.confirm != nil || m.look == nil {
			t.Errorf("%s: asked %q, look %v", name, askedText(m), m.look != nil)
			continue
		}
		d.open(t, 1)
		keys(m, open[1])
		if m.confirm == nil {
			t.Errorf("%s: not asked after it closed, bar %q, stack %s", name, noteText(m), badges(m))
		}
	}
	// Another question.
	m, _, _ := tryShell(t, 100)
	openMenu(t, m)
	cmd := chooseTry(m)
	m.ask(&confirmState{question: "other? y/N", short: "other? y/N", settle: true,
		yes: func() tea.Cmd { return nil }, no: func() tea.Cmd { return nil }})
	lookDone(t, m, cmd)
	if askedText(m) != "other? y/N" {
		t.Fatalf("asked %q", askedText(m))
	}
	past(m)
	keys(m, "n")
	if got := askedText(m); got != "send a.png (2.1 MB) to #general? y/N" {
		t.Errorf("after: %q", got)
	}
	for name, leave := range map[string]func(m *Shell){
		"room":  func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, nil) },
		"input": func(m *Shell) { keys(m, "i") },
		"esc":   func(m *Shell) { keys(m, "esc") },
	} {
		m, _, d := tryShell(t, 100)
		openMenu(t, m)
		cmd := chooseTry(m)
		leave(m)
		if m.look != nil || noteText(m) != "" {
			t.Errorf("%s: look %v, bar %q", name, m.look != nil, noteText(m))
		}
		lookDone(t, m, cmd)
		if m.confirm != nil {
			t.Errorf("%s: asked %q", name, askedText(m))
		}
		d.closed(t, 1)
	}
	// Held, then the room left.
	m, _, d := tryShell(t, 100)
	openMenu(t, m)
	cmd = chooseTry(m)
	keys(m, "?")
	lookDone(t, m, cmd)
	m.goTo(roomRef{0, "ops"})
	feed(m, nil)
	if m.look != nil {
		t.Error("held look goes on in another room")
	}
	d.closed(t, 1)
	// A moved selection.
	m, _, _ = tryShell(t, 100)
	openMenu(t, m)
	cmd = chooseTry(m)
	keys(m, "up")
	lookDone(t, m, cmd)
	if m.confirm == nil {
		t.Errorf("a moved selection: bar %q", noteText(m))
	}
	// The row moves up to its message, which loads during the look.
	m, _, _ = tryShell(t, 100)
	id := at(4, 14, 26)
	m.failed[0].msg = store.LogID(id)
	openMenu(t, m)
	cmd = chooseTry(m)
	last := func() bool { its := m.items(); return its[len(its)-1].lost != nil }
	if !last() {
		t.Fatalf("the row is not at the bottom:\n%s", plainScreen(m))
	}
	v := viewOf(rec{id: id, from: "lars", name: "Lars", text: "the cap"},
		rec{id: at(4, 14, 28), from: "bob", name: "Bob", text: "later"})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	if last() || len(failRows(m)) != 1 {
		t.Fatalf("the row did not move:\n%s", plainScreen(m))
	}
	lookDone(t, m, cmd)
	if m.confirm == nil {
		t.Errorf("a moved row: bar %q", noteText(m))
	}
}

// C11 (B9): one look at a time.
func TestUploadAgainOneLook(t *testing.T) {
	m, _, d := tryShell(t, 100)
	openMenu(t, m)
	first := chooseTry(m)
	seq := m.look.seq
	openMenu(t, m)
	if cmd := chooseTry(m); cmd == nil || m.look.seq != seq || noteText(m) != "looking at a.png…" {
		t.Errorf("again: seq %d, bar %q", m.look.seq, noteText(m))
	}
	lookDone(t, m, first)
	if len(opens(d)) != 2 || m.confirm == nil {
		t.Errorf("opened %q, asked %q", opens(d), askedText(m))
	}

	// After a change of user ID, a new one.
	m, _, _ = tryShell(t, 100)
	openMenu(t, m)
	chooseTry(m)
	seq = m.look.seq
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
	openMenu(t, m)
	if got := menuWords(m); got[0] != "Try again as @lars2" {
		t.Fatalf("%q", got)
	}
	past(m)
	lookDone(t, m, keys(m, "enter"))
	if m.look == nil || m.look.seq == seq || m.confirm == nil {
		t.Errorf("seq %d, asked %q", m.look.seq, askedText(m))
	}

	// On another row: the first ends and its file is closed.
	m, s, d := tryShell(t, 100)
	d.write(t, "b.png", 10)
	failPost(t, m, s, "/upload b.png", "lars", errFull, true)
	openMenu(t, m)
	cmd := chooseTry(m)
	other := m.failed[0]
	if c := m.tryAgain(other); c == nil || m.look.try != other {
		t.Fatalf("no second look: bar %q", noteText(m))
	}
	lookDone(t, m, cmd) // the first's end: closed, nothing asked
	if m.confirm != nil {
		t.Errorf("asked %q", askedText(m))
	}
	d.closed(t, len(d.opened)-1)

	// An /upload still looked at ends, and its line stays.
	m, _, d = tryShell(t, 100)
	m.draft = []rune("/upload a.png")
	m.setPos(len(m.draft))
	m.comp.closed = true
	up := keys(m, "enter")
	keys(m, "esc")
	row := m.failed[0]
	try := m.tryAgain(row)
	lookDone(t, m, up)
	if m.confirm != nil || m.look == nil || m.look.try != row || string(m.draft) != "/upload a.png" {
		t.Errorf("look %+v, draft %q", m.look, string(m.draft))
	}
	d.closed(t, len(d.opened)-1)
	lookDone(t, m, try)

	// And /upload after a try.
	m, _, _ = tryShell(t, 100)
	openMenu(t, m)
	chooseTry(m)
	keys(m, "i")
	uploadEnter(t, m, "/upload a.png")
	if m.look == nil || m.look.try != nil || m.confirm == nil {
		t.Errorf("look %+v, bar %q", m.look, noteText(m))
	}
}

// C12 (B10): the file comes after all during the look and the question.
func TestUploadAgainCameAfterAll(t *testing.T) {
	const said = "a.png was sent after all"
	for _, when := range []string{"opening", "held", "asked"} {
		m, s, d := tryShell(t, 100)
		openMenu(t, m)
		cmd := chooseTry(m)
		if when == "held" {
			keys(m, "?")
		}
		if when != "opening" {
			lookDone(t, m, cmd)
		}
		feed(m, fileCame(1))
		if when == "opening" {
			lookDone(t, m, cmd)
		}
		if m.confirm != nil || m.look != nil || noteText(m) != said || len(s.posts) != 1 || len(m.failed) != 0 {
			t.Errorf("%s: asked %q, bar %q", when, askedText(m), noteText(m))
		}
		d.closed(t, 1)
		if when != "asked" {
			continue
		}
		if got := keys(m, "y"); got != nil {
			if _, ok := payload(got); ok {
				t.Error("y copied")
			}
		}
		keys(m, "d")
		past(m)
		if len(s.posts) != 1 || noteText(m) != said && noteText(m) != "" {
			t.Errorf("bar %q", noteText(m))
		}
	}
	// Ctrl+C in the half second does nothing: the bar keeps its words, and
	// the keys after it are still held.
	m, _, _ := tryShell(t, 100)
	tryAsk(t, m)
	feed(m, fileCame(1))
	if cmd := keys(m, "ctrl+c"); quitsNow(cmd) || noteText(m) != said {
		t.Errorf("Ctrl+C quit, or took the bar's words: %q", noteText(m))
	}
	if _, ok := payload(keys(m, "y")); ok || noteText(m) != said {
		t.Errorf("a y after the Ctrl+C copied: bar %q", noteText(m))
	}
	step(m, settleTime)
	if cmd := keys(m, "ctrl+c"); !quitsNow(cmd) {
		t.Error("Ctrl+C after it did not quit")
	}
	// d in the next second, on the row the selection came to, does nothing.
	m, s, _ := tryShell(t, 100)
	failPost(t, m, s, "/upload notes.txt", "lars", errFull, true)
	tryAsk(t, m)
	feed(m, fileCame(2))
	step(m, settleTime)
	if it := m.selItem(); it == nil || it.lost == nil || m.confirm != nil {
		t.Fatalf("not on the other red row:\n%s", plainScreen(m))
	}
	keys(m, "d")
	if len(m.failed) != 1 {
		t.Error("d discarded the other row")
	}
	past(m)
	keys(m, "d")
	if len(m.failed) != 0 {
		t.Error("d after the second discarded nothing")
	}
	// Also where you moved to the other row yourself, during the look, long
	// before the question closed.
	m, s, _ = tryShell(t, 100)
	failPost(t, m, s, "/upload notes.txt", "lars", errFull, true)
	openMenu(t, m)
	tried := m.selItem().lost
	cmd := chooseTry(m)
	keys(m, "up")
	past(m)
	lookDone(t, m, cmd)
	past(m)
	if it := m.selItem(); it == nil || it.lost == nil || it.lost == tried || m.confirm == nil {
		t.Fatalf("not asked on the other red row:\n%s", plainScreen(m))
	}
	feed(m, fileCame(tried.key))
	step(m, settleTime)
	keys(m, "d")
	if m.confirm != nil || len(m.failed) != 1 || m.failed[0] == tried {
		t.Error("d discarded the row you moved to")
	}
	past(m)
	keys(m, "d")
	if len(m.failed) != 0 {
		t.Error("d after the second discarded nothing on the row you moved to")
	}
}

// quitsNow reports that cmd quits the program.
func quitsNow(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		return slices.ContainsFunc(msg, quitsNow)
	}
	return false
}

// payload reports a command that writes the clipboard.
func payload(cmd tea.Cmd) (string, bool) {
	if cmd == nil {
		return "", false
	}
	switch msg := cmd().(type) {
	case tea.RawMsg:
		s, ok := msg.Msg.(string)
		return s, ok && strings.Contains(s, "]52;")
	case tea.BatchMsg:
		for _, c := range msg {
			if s, ok := payload(c); ok {
				return s, true
			}
		}
	}
	return "", false
}

// C13 (B10): a sign-in as another user and a failed Adopt end both, with
// nothing said of the file.
func TestUploadAgainSignIn(t *testing.T) {
	for name, drop := range map[string]func(m *Shell, next *client.Session){
		"another user": func(m *Shell, next *client.Session) {
			m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: next}, SignInOutcome{User: &proto.User{UserID: "eve"}})
		},
		"failed adopt": func(m *Shell, next *client.Session) {
			m.connect(0, Server{Address: m.servers[0].addr, Session: next})
		},
	} {
		for _, when := range []string{"opening", "asked"} {
			m, s, d := tryShell(t, 100)
			var made [2]*client.Session
			for i := range made {
				sn, err := client.New(client.Config{Address: "wss://chat.example/"})
				if err != nil {
					t.Fatal(err)
				}
				made[i] = sn
			}
			m.servers[0].session = made[0]
			openMenu(t, m)
			cmd := chooseTry(m)
			if when == "asked" {
				lookDone(t, m, cmd)
			}
			drop(m, made[1])
			feed(m, nil)
			if when == "opening" {
				lookDone(t, m, cmd)
			}
			if m.confirm != nil || m.look != nil || len(s.posts) != 1 || strings.Contains(noteText(m), "a.png") {
				t.Errorf("%s %s: asked %q, bar %q", name, when, askedText(m), noteText(m))
			}
			d.closed(t, 1)
		}
	}
}

// C14 (B11): the first message's deletion changes nothing of the try, and
// the new message is never deleted for it.
func TestUploadAgainFirstDeleted(t *testing.T) {
	for _, tc := range []struct {
		when  string
		other bool // deleted by another client, not by the cleanup
	}{{"opening", false}, {"asked", false}, {"after", false}, {"opening", true}, {"asked", true}, {"after", true}} {
		when := tc.when
		m, s, _ := tryShell(t, 100)
		var asked, want []uint64
		id := at(4, 14, 26)
		m.deleteEmptied = func(_ int, key uint64) (client.OutboxEntry, bool) {
			asked = append(asked, key)
			return emptied(100+key, id, client.Queued), true
		}
		del := func() {
			v := viewOf(rec{id: at(4, 14, 21), from: "bob", name: "Bob", text: "hi"},
				rec{id: id, log: id + 1, from: "lars", name: "Lars", extra: map[string]any{"deleted": true}})
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
			if !tc.other {
				want = []uint64{1}
				feed(m, due(1, id))
			}
		}
		openMenu(t, m)
		cmd := chooseTry(m)
		if when == "opening" {
			del()
		}
		lookDone(t, m, cmd)
		if when == "asked" {
			del()
		}
		answerY(m)
		if when == "after" {
			del()
		}
		if len(s.posts) != 2 || !slices.Equal(asked, want) || len(s.discards) != 0 {
			t.Errorf("%+v: posts %d, deletions %v, bar %q", tc, len(s.posts), asked, noteText(m))
		}
	}
}

// C15 (B12): the first file comes after the y.
func TestUploadAgainFirstCame(t *testing.T) {
	const said = "the first a.png was sent after all"
	sent := func(t *testing.T, w int) (*Shell, *outbox) {
		m, s, _ := tryShell(t, w)
		tryAsk(t, m)
		answerY(m)
		if len(s.posts) != 2 {
			t.Fatalf("not sent: %q", noteText(m))
		}
		return m, s
	}
	for name, before := range map[string]func(m *Shell){
		"waiting": func(m *Shell) { feed(m, outboxOf(fileEntry(2, "", client.Queued))) },
		"written": func(m *Shell) {
			feed(m, uploadEnds([]client.Upload{{Key: 2, RoomID: "general", Name: "a.png"}}))
		},
		"failed": func(m *Shell) { feed(m, endedWrite(2, "general", "lars", errFull, true)) },
		"discarded": func(m *Shell) {
			feed(m, endedWrite(2, "general", "lars", errFull, true))
			m.discardFailed(m.failed[0])
		},
		"cancelled": func(m *Shell) {
			feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 2, Name: "a.png", RoomID: "general"}, Cancelled: true, Err: context.Canceled}))
		},
		"another room": func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, nil) },
		"another user_id": func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		},
		"dropped": func(m *Shell) { feed(m, state(client.Backoff, "")) },
		"signed in again": func(m *Shell) {
			feed(m, outboxOf(fileEntry(2, "", client.Queued)), state(client.Backoff, ""), state(client.SignedOut, "denied"))
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}, Previous: "lars"}}, state(client.Live, ""))
		},
	} {
		m, s := sent(t, 100)
		before(m)
		posts, rows := len(s.posts), len(m.failed)
		m.notice = nil
		feed(m, fileCame(1))
		if noteText(m) != said || len(s.posts) != posts || len(s.discards) != 0 || len(m.failed) != rows {
			t.Errorf("%s: bar %q, rows %d", name, noteText(m), len(m.failed))
		}
		m.notice = nil
		feed(m, fileCame(1))
		if noteText(m) != "" {
			t.Errorf("%s: twice: %q", name, noteText(m))
		}
	}
	// In one event with the new write's cancel, alone.
	m, _ := sent(t, 100)
	feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 1}}, Uploaded: []client.UploadEnd{{
		Upload: client.Upload{Key: 2, Name: "a.png", RoomID: "general"}, Cancelled: true, Err: context.Canceled}}}})
	if noteText(m) != said {
		t.Errorf("one event: %q", noteText(m))
	}
	// After an open question, and giving way to a failure.
	m, _ = sent(t, 100)
	keys(m, "i")
	uploadEnter(t, m, "/upload a.png")
	feed(m, fileCame(1))
	if m.confirm == nil || noteText(m) == said {
		t.Fatalf("asked %q, bar %q", askedText(m), noteText(m))
	}
	past(m)
	keys(m, "n")
	if noteText(m) != said {
		t.Errorf("after the question: %q", noteText(m))
	}
	m, _ = sent(t, 100)
	feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 1}}, Uploaded: []client.UploadEnd{{
		Upload: client.Upload{Key: 9, Name: "c.png", RoomID: "ops"}, Err: errFull}}}})
	if !strings.HasPrefix(noteText(m), "c.png was not sent") {
		t.Errorf("failure: %q", noteText(m))
	}
	// The second try's too, when a third was made.
	m, _ = sent(t, 100)
	feed(m, endedWrite(2, "general", "lars", safeget.ErrNoAnswer, true))
	tryAsk(t, m)
	answerY(m)
	for _, k := range []uint64{1, 2} {
		m.notice = nil
		feed(m, fileCame(k))
		if noteText(m) != said {
			t.Errorf("key %d: %q", k, noteText(m))
		}
	}
	// Both in one event: the last is said.
	m, s, _ := uploadShell(t, Options{}, 100, 30)
	failPost(t, m, s, "/upload a.png", "lars", errFull, true)
	m.failed[0].name = sanitize.Line("first.png")
	tryAsk(t, m)
	answerY(m)
	feed(m, endedWrite(2, "general", "lars", safeget.ErrNoAnswer, true))
	tryAsk(t, m)
	answerY(m)
	m.notice = nil
	feed(m, fileCame(1, 2))
	if noteText(m) != said || len(m.tried) != 0 || len(m.unsaid) != 0 {
		t.Errorf("both at once: %q", noteText(m))
	}
	// Narrow: the name is cut.
	m, s, d := uploadShell(t, Options{}, 40, 30)
	long := strings.Repeat("n", 80) + ".png"
	d.write(t, long, 10)
	failPost(t, m, s, "/upload "+long, "lars", errFull, true)
	m.failed[0].name = sanitize.Line(long)
	tryAsk(t, m)
	answerY(m)
	keys(m, "i")
	m.notice = nil
	feed(m, fileCame(1))
	if bar := strings.TrimSpace(statusBar(m)); !strings.HasSuffix(bar, " was sent after all") || !strings.Contains(bar, "the first nn") {
		t.Errorf("%q", bar)
	}
	// Nothing after a sign-in as another user.
	m, _ = sent(t, 100)
	next, err := client.New(client.Config{Address: "wss://chat.example/"})
	if err != nil {
		t.Fatal(err)
	}
	m.servers[0].session = &client.Session{}
	m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: next}, SignInOutcome{User: &proto.User{UserID: "eve"}})
	m.notice = nil
	feed(m, fileCame(1))
	if strings.Contains(noteText(m), "after all") {
		t.Errorf("another user: %q", noteText(m))
	}
}

// B12: a file whose name shows nothing is `the first file`, and one that is
// named `the file` keeps its name (found by the code review).
func TestUploadAgainFirstCameNoName(t *testing.T) {
	for _, tc := range []struct{ name, line, want, narrow string }{
		{"\u2800", "/upload \u2800", "the first file was sent after all", "the first fi… was sent after all"},
		{"the file", `/upload the\ file`, "the first the file was sent after all", "the first th… was sent after all"},
	} {
		for _, w := range []int{100, 40} {
			m, s, d := uploadShell(t, Options{}, w, 30)
			d.write(t, tc.name, 10)
			uploadEnter(t, m, tc.line)
			answerY(m)
			feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 1, RoomID: "general", Name: tc.name, Size: 10},
				Err: errFull, User: "lars", Taken: true}))
			tryAsk(t, m)
			answerY(m)
			if len(s.posts) != 2 {
				t.Fatalf("%q: not sent: %q", tc.name, noteText(m))
			}
			keys(m, "i")
			m.notice = nil
			feed(m, fileCame(1))
			if noteText(m) != tc.want {
				t.Errorf("%q, %d columns: %q, want %q", tc.name, w, noteText(m), tc.want)
			}
			shown := tc.want
			if w == 40 {
				shown = tc.narrow // as any name
			}
			if bar := statusBar(m); !strings.Contains(bar, shown) {
				t.Errorf("%q, %d columns: bar %q", tc.name, w, bar)
			}
		}
	}
}

// C16 (B13): an outbox that takes nothing keeps the row.
func TestUploadAgainNotTaken(t *testing.T) {
	m, s, d := tryShell(t, 100)
	tryAsk(t, m)
	s.err = client.ErrOutboxGone
	answerY(m)
	if len(m.failed) != 1 || noteText(m) != "! not sent: the session ended" || m.look != nil || len(m.tried) != 0 {
		t.Errorf("bar %q, rows %d", noteText(m), len(m.failed))
	}
	d.closed(t, 1)
}

// C17 (B13): the row goes, the selection to the nearest, one less failed.
func TestUploadAgainRowGoes(t *testing.T) {
	m, s, _ := tryShell(t, 100)
	failPost(t, m, s, "/upload notes.txt", "lars", errFull, true)
	if linePlain(m.countLine()) != "2 failed" {
		t.Fatalf("%q", linePlain(m.countLine()))
	}
	tryAsk(t, m)
	answerY(m)
	it := m.selItem()
	if len(m.failed) != 1 || m.failed[0].key != 1 || linePlain(m.countLine()) != "1 failed" || it == nil || it.lost != m.failed[0] {
		t.Errorf("rows %d, count %q:\n%s", len(m.failed), linePlain(m.countLine()), plainScreen(m))
	}

	// Scrolled up, the top row stays.
	l, _, recs := longShell(t, 16)
	l.opts.Files = m.opts.Files
	feed(l, uploadServer(nil))
	feed(l, writeFailed(5, "general", "a.png", recs[9].id, errFull))
	l.failed[0].line = "/upload a.png"
	keys(l, "up", "g")
	w, n := l.paneSize()
	c := l.viewLayout(w, n)
	l.setTop(c, rowOfPart(c, 3, partHeader))
	l.pv.sel = itemKey{store.LogID(recs[4].id), 0, 0}
	l.pv.bottom = false
	feed(l, nil)
	was := shownRows(l)[0]
	lookDone(t, l, l.tryAgain(l.failed[0]))
	answerY(l)
	if got := shownRows(l)[0]; got != was || len(l.failed) != 0 {
		t.Errorf("top row %q, was %q, bar %q", got, was, noteText(l))
	}
}

// C18 (B14): the words, and nothing of the input is touched.
func TestUploadAgainWords(t *testing.T) {
	m, s, _ := tryShell(t, 100)
	hist := slices.Clone(m.historyHere())
	openMenu(t, m)
	m.draft, m.reply = []rune("half a line"), &replyDraft{id: proto.LogID(bobRec.id)}
	m.draftAt = m.cur
	edit := &editDraft{base: store.Message{ID: store.LogID(adaRec.id)}}
	m.edit = edit
	lookDone(t, m, chooseTry(m))
	answerY(m)
	if m.edit != edit {
		t.Error("the edit was closed")
	}
	if noteText(m) != "sending a.png again" || string(m.draft) != "half a line" || m.reply == nil ||
		!slices.Equal(m.historyHere(), hist) || s.posts[1].ReplyTo != "" {
		t.Errorf("bar %q, draft %q, history %q", noteText(m), string(m.draft), m.historyHere())
	}
	// Another upload's words that waited are said instead.
	m, _, _ = tryShell(t, 100)
	tryAsk(t, m)
	feed(m, writeFailed(9, "ops", "c.png", 0, errFull))
	answerY(m)
	if !strings.HasPrefix(noteText(m), "c.png was not sent") {
		t.Errorf("%q", noteText(m))
	}
	// Narrow.
	m, s, d := uploadShell(t, Options{}, 40, 30)
	long := strings.Repeat("n", 80) + ".png"
	d.write(t, long, 10)
	failPost(t, m, s, "/upload "+long, "lars", errFull, true)
	m.failed[0].name = sanitize.Line(long)
	tryAsk(t, m)
	answerY(m)
	if bar := strings.TrimSpace(statusBar(m)); !strings.Contains(bar, "sending nnnn") || !strings.HasSuffix(bar, " again") {
		t.Errorf("%q", bar)
	}
}

// C19 (B15; N108): a new message, no caption and no mentions, to the first
// one's room with its reply, in a thread too.
func TestN108_TryAgainIsNewMessage(t *testing.T) {
	for _, room := range []roomRef{{0, "general"}, {0, "o1"}} {
		m, s, _ := uploadShell(t, Options{}, 100, 30)
		if room.id == "o1" {
			goThread(m, room)
		}
		m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
		m.draftAt = m.cur
		failPost(t, m, s, "/upload a.png hi @bob", "lars", errFull, true)
		openMenu(t, m)
		m.reply = &replyDraft{id: proto.LogID(bobRec.id)}
		m.draftAt = m.cur
		lookDone(t, m, chooseTry(m))
		answerY(m)
		p := s.posts[1]
		if p.RoomID != room.id || p.Text != "" || len(p.Mentions) != 0 || postFile(p) == nil || postFile(p).Name != "a.png" ||
			p.ReplyTo != proto.LogID(adaRec.id).String() || p.Join {
			t.Errorf("%s: %+v", room.id, p)
		}
		if c := m.replyCopies[replyCopyKey{0, 2}]; c == nil || c.r.id != proto.LogID(adaRec.id) {
			t.Errorf("%s: no quote for the row", room.id)
		}
		e := fileEntry(2, "", client.Queued)
		e.Post.RoomID, e.Post.ReplyTo = room.id, p.ReplyTo
		feed(m, outboxOf(e))
		// general holds the target; the thread does not.
		if want := map[string]string{"general": "↪ Ada: deploy is done", "o1": "↪ "}[room.id]; !strings.Contains(plainScreen(m), want) {
			t.Errorf("%s: the row lacks the reply:\n%s", room.id, plainScreen(m))
		}
	}
}

// N169: a try carries the first one's reply also where its target was deleted
// since; the row's quote says so, and a refusal fails the new message.
func TestN169_TryAgainReplyToDeletedStillSends(t *testing.T) {
	m, s, _ := uploadShell(t, Options{}, 100, 30)
	m.reply = &replyDraft{id: proto.LogID(bobRec.id)}
	m.draftAt = m.cur
	failPost(t, m, s, "/upload a.png", "lars", errFull, true)
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	tryAsk(t, m)
	answerY(m)
	want := strconv.FormatInt(bobRec.id, 10)
	if len(s.posts) != 2 || s.posts[1].ReplyTo != want {
		t.Fatalf("posts %+v, bar %q", s.posts, noteText(m))
	}
	e := fileEntry(2, "", client.Queued)
	e.Post.ReplyTo = want
	feed(m, outboxOf(denied(e)))
	if got := plainScreen(m); !strings.Contains(got, "failed: posting needs membership") || !strings.Contains(quoteRow(got), "message unavailable") {
		t.Errorf("failed row:\n%s", got)
	}
	keys(m, "i", "esc")
	past(m)
	keys(m, "e")
	if m.reply == nil || m.reply.id != proto.LogID(bobRec.id) || string(m.draft) != "/upload a.png" {
		t.Errorf("reply %v, draft %q", m.reply, string(m.draft))
	}
}

// C20 (B16): e gives the line without the caption; the new write's failure
// has a row with its own try.
func TestUploadAgainAfter(t *testing.T) {
	m, s, _ := uploadShell(t, Options{}, 100, 30)
	failPost(t, m, s, `/upload 'a.png' the cap`, "lars", safeget.ErrNoAnswer, true)
	tryAsk(t, m)
	if !strings.Contains(askedText(m), "may already") {
		t.Fatalf("asked %q", askedText(m))
	}
	answerY(m)
	feed(m, outboxOf(fileEntry(2, "", client.Queued)))
	keys(m, "i", "esc")
	past(m)
	keys(m, "e")
	if got := string(m.draft); got != `/upload 'a.png'` {
		t.Errorf("e: %q, bar %q:\n%s", got, noteText(m), plainScreen(m))
	}
	m, s, d := uploadShell(t, Options{}, 100, 30)
	failPost(t, m, s, "/upload a.png cap", "lars", safeget.ErrNoAnswer, true)
	tryAsk(t, m)
	answerY(m)
	feed(m, endedWrite(2, "general", "lars", errFull, true))
	tryAsk(t, m)
	if got := askedText(m); got != "send a.png (2.1 MB) to #general? y/N" {
		t.Errorf("asked %q", got)
	}
	answerY(m)
	if len(s.posts) != 3 || len(opens(d)) != 3 {
		t.Errorf("posts %d", len(s.posts))
	}
}

// C21: the cells of the tables not tried elsewhere.
func TestUploadAgainStates(t *testing.T) {
	// The open menu closes, by itself, and opens no file.
	swap := func(m *Shell) (next *client.Session) {
		for _, to := range []**client.Session{&m.servers[0].session, &next} {
			sn, err := client.New(client.Config{Address: "wss://chat.example/"})
			if err != nil {
				t.Fatal(err)
			}
			*to = sn
		}
		return next
	}
	for name, do := range map[string]func(m *Shell){
		"came":       func(m *Shell) { feed(m, fileCame(1)) },
		"moved":      func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, nil) },
		"signed out": func(m *Shell) { feed(m, state(client.SignedOut, "denied")) },
		"another user": func(m *Shell) {
			next := swap(m)
			m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: next}, SignInOutcome{User: &proto.User{UserID: "eve"}})
			feed(m, nil)
		},
		"failed adopt": func(m *Shell) {
			m.connect(0, Server{Address: m.servers[0].addr, Session: swap(m)})
			feed(m, nil)
		},
		"row moves": func(m *Shell) {
			m.failed[0].msg = store.LogID(at(4, 14, 26))
			v := viewOf(rec{id: at(4, 14, 26), from: "lars", name: "Lars", text: "the cap"},
				rec{id: at(4, 14, 28), from: "bob", name: "Bob", text: "later"})
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
		},
		"room gone":      func(m *Shell) { feed(m, roomsLeave(0, "general")) },
		"selection gone": func(m *Shell) { m.pv.sel = m.items()[0].key; feed(m, nil) },
		"esc":            func(m *Shell) { keys(m, "esc") },
		"tap":            func(m *Shell) { tapText(t, m, "Ada") },
		"identity": func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		},
	} {
		m, _, d := tryShell(t, 100)
		openMenu(t, m)
		do(m)
		if m.msgMenu != nil || len(opens(d)) != 1 {
			t.Errorf("%s: menu %v", name, m.msgMenu != nil)
		}
	}
	// It stays open over a drop; the row says why when chosen then (B3).
	m, _, d := tryShell(t, 100)
	openMenu(t, m)
	feed(m, state(client.Backoff, ""))
	if m.msgMenu == nil {
		t.Fatal("a drop closed the menu")
	}
	chooseTry(m)
	if noteText(m) != "! not connected, nothing sent" || len(opens(d)) != 1 || len(m.failed) != 1 {
		t.Errorf("chosen after a drop: bar %q", noteText(m))
	}
	// A sign-out while the file is opened, or held, ends the look: the view
	// leaves the room.
	for _, held := range []bool{false, true} {
		m, s, d := tryShell(t, 100)
		openMenu(t, m)
		cmd := chooseTry(m)
		if held {
			keys(m, "?")
			lookDone(t, m, cmd)
		}
		feed(m, state(client.SignedOut, "denied"))
		if !held {
			lookDone(t, m, cmd)
		}
		if m.look != nil || m.confirm != nil || len(s.posts) != 1 {
			t.Errorf("signed out, held %v: look %v, asked %q", held, m.look != nil, askedText(m))
		}
		d.closed(t, 1)
	}
	// So does a change to another account's user ID in a room open to read.
	// The same account's new one keeps the room: refused as the question
	// would open (B7).
	for _, same := range []bool{false, true} {
		m, s, d, _ := uploadReading(t)
		failPost(t, m, s, "/upload a.png", "lars", errFull, true)
		openMenu(t, m)
		cmd := chooseTry(m)
		feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: same}})
		if (m.cur == labRef) != same {
			t.Fatalf("same account %v: view %v", same, m.cur)
		}
		if !same && m.look != nil {
			t.Error("the look goes on in another room")
		}
		lookDone(t, m, cmd)
		if m.look != nil || m.confirm != nil || len(s.posts) != 1 ||
			same && noteText(m) != "nothing sent: you are signed in as another account now" {
			t.Errorf("open to read, same account %v: look %v, asked %q, bar %q", same, m.look != nil, askedText(m), noteText(m))
		}
		d.closed(t, 1)
	}
	// Under the question the y is refused, and the menu then has B2's words.
	m, s, _ := tryShell(t, 100)
	tryAsk(t, m)
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
	answerY(m)
	if len(s.posts) != 1 || len(m.failed) != 1 {
		t.Fatalf("posts %d, bar %q", len(s.posts), noteText(m))
	}
	openMenu(t, m)
	if got := menuWords(m); got[0] != "Try again as @lars2" {
		t.Errorf("after the refused y: %q", got)
	}
	// The question: a tap does nothing, another row's file leaves it
	// open.
	m, s, _ = tryShell(t, 100)
	failPost(t, m, s, "/upload notes.txt", "lars", errFull, true)
	tryAsk(t, m)
	past(m)
	tapText(t, m, "quiet")
	feed(m, fileCame(1))
	if m.confirm == nil || len(m.unsaid) != 1 {
		t.Errorf("asked %q, %d wait", askedText(m), len(m.unsaid))
	}
	answerY(m)
	if noteText(m) != "a.png was sent after all" {
		t.Errorf("%q", noteText(m))
	}
	// The same row's file and another failure in one event.
	m, _, _ = tryShell(t, 100)
	tryAsk(t, m)
	feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 1}}, Uploaded: []client.UploadEnd{{
		Upload: client.Upload{Key: 9, Name: "c.png", RoomID: "ops"}, Err: errFull}}}})
	if m.confirm != nil || !strings.HasPrefix(noteText(m), "c.png was not sent") {
		t.Errorf("asked %q, bar %q", askedText(m), noteText(m))
	}
}

// C22: over random orders, each opened file is closed once or handed to the
// session once, one y posts at most one message, and no question is open for
// a row that is gone.
func TestUploadAgainOrders(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 1))
		m, s, d := tryShell(t, 100)
		var cmd tea.Cmd
		var trace []string
		steps := map[string]func(){
			"try": func() {
				if len(m.failed) > 0 && m.confirm == nil && m.msgMenu == nil {
					if m.top() != modeSelection {
						keys(m, "esc")
					}
					if m.top() == modeSelection {
						was := m.lookSeq
						if c := m.tryAgain(m.failed[0]); m.lookSeq != was {
							cmd = c
						}
					}
				}
			},
			"answer": func() {
				if cmd != nil {
					lookDone(t, m, cmd)
					cmd = nil
				}
			},
			"came": func() { feed(m, fileCame(1)) },
			"d": func() {
				if len(m.failed) > 0 {
					m.discardFailed(m.failed[0])
					feed(m, nil)
				}
			},
			"room":   func() { m.goTo(roomRef{0, "ops"}); feed(m, nil) },
			"back":   func() { m.goTo(roomRef{0, "general"}); feed(m, nil) },
			"drop":   func() { feed(m, state(client.Backoff, "")) },
			"live":   func() { feed(m, state(client.Live, "")) },
			"sign":   func() { feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}}) },
			"y":      func() { step(m, settleTime); keys(m, "y") },
			"n":      func() { step(m, settleTime); keys(m, "n") },
			"escape": func() { step(m, settleTime); keys(m, "esc") },
		}
		names := []string{"try", "try", "try", "answer", "answer", "answer", "came", "d", "room", "back", "drop", "live", "sign", "y", "y", "n", "escape"}
		for range 14 {
			name := names[r.IntN(len(names))]
			trace = append(trace, name)
			before := len(s.posts)
			steps[name]()
			if len(s.posts) > before+1 || len(s.posts) > before && name != "y" {
				t.Fatalf("seed %d %v: %d posts from %s", seed, trace, len(s.posts)-before, name)
			}
			// The test opens no other question.
			if l := m.look; (m.confirm != nil || l != nil && l.asking) && (l == nil || !slices.Contains(m.failed, l.try)) {
				t.Fatalf("seed %d %v: a question for a row that is gone", seed, trace)
			}
		}
		steps["answer"]()
		m.endLook()
		handed := map[client.File]int{}
		for _, p := range s.posts {
			handed[postFile(p).File]++
		}
		for i, f := range d.opened {
			switch handed[f] {
			case 0:
				d.closed(t, i)
			case 1:
				d.open(t, i)
			default:
				t.Fatalf("seed %d %v: file %d handed %d times", seed, trace, i, handed[f])
			}
		}
	}
}

// C23 (S-M11): a hostile name, target, room name and user ID are safe in the
// menu, each question and the bar's words. The marker of each is before its
// hostile text, so that it shows where the text is cut, at 40 columns too.
func TestUploadAgainHostile(t *testing.T) {
	screens := func(bad string) []string {
		var out []string
		for _, w := range []int{100, 40} {
			for _, read := range []bool{false, true} {
				var m *Shell
				var s *outbox
				var d *disk
				if read {
					m, s, d, _ = uploadReading(t)
					feed(m, tea.WindowSizeMsg{Width: w, Height: 30})
				} else {
					m, s, d = uploadShell(t, Options{}, w, 30)
				}
				failPost(t, m, s, "/upload a.png the cap", "lars", errFull, true)
				m.servers[0].agreed = nil // the join is no longer on its way
				name, target := "NAME"+bad+".png", ""
				m.opts.Files = &Files{Open: func(string) (*sendfile.File, error) {
					f, err := os.Open(filepath.Join(d.dir, "a.png"))
					if err != nil {
						return nil, err
					}
					return &sendfile.File{File: f, Size: 3, Name: name, RealPath: target}, nil
				}}
				ref := m.cur
				row := m.failed[0]
				row.name, row.room, row.user = sanitize.Line(name), sanitize.Line("ROOM"+bad), "lars"
				if read {
					feed(m, listing(0, client.NotJoinedRoom{ID: ref.id, Title: "ROOM" + bad, Members: 2}))
				} else {
					feed(m, roomsPut(0, client.Room{ID: ref.id, Title: "ROOM" + bad, Tracked: true}))
				}
				draw := func(want ...string) {
					t.Helper()
					got := screen(m)
					bar := ansi.Strip(got)
					if m.msgMenu == nil {
						bar = statusBar(m)
					}
					for _, x := range want {
						if !strings.Contains(bar, x) {
							t.Errorf("%d columns, read %v: %q not in %q", w, read, x, bar)
						}
					}
					out = append(out, got)
				}
				you := m.servers[0].youID
				m.servers[0].youID = "YOU" + bad
				openMenu(t, m)
				draw("Try again as @YOU")
				keys(m, "esc")
				m.servers[0].youID = you
				for _, maybe := range []bool{false, true} {
					for _, link := range []bool{false, true} {
						row.maybe, target = maybe, ""
						file := "NAME"
						if link {
							target = "/real/PATH" + strings.ReplaceAll(bad, "/", "")
							file = "PATH"
						}
						tryAsk(t, m)
						if m.confirm == nil {
							t.Fatalf("%d columns, read %v: no question, bar %q", w, read, noteText(m))
						}
						switch {
						case w == 100 && bad == "" && read && maybe:
							draw(file, "may already be sent; join ", "ROOM", "send it again? y/N")
						case w == 100 && bad == "" && read:
							draw("join ", "ROOM", " and send ", file)
						case maybe:
							draw(file[:3], "sen")
						default:
							draw(file[:2])
						}
						step(m, enterAgain)
						keys(m, "n")
					}
				}
				target = ""
				// The room goes under the question: B7's words at the y.
				if !read {
					tryAsk(t, m)
					l := m.look
					feed(m, roomsLeave(0, ref.id))
					answerY(m)
					if m.look == l || len(m.failed) != 1 {
						t.Fatalf("%d columns: bar %q", w, noteText(m))
					}
					draw("nothing sent: ")
					if !strings.Contains(noteText(m), "ROOM") {
						t.Errorf("%d columns: %q", w, noteText(m))
					}
				}
				row.roomID = "gone"
				m.tryAgain(row)
				draw("ROO", " is no longer")
				row.roomID = ref.id
				m.triedAgain(row)
				draw("NAME", " again")
				m.notice = nil
				feed(m, fileCame(1))
				draw("the first N", " was sent after ")
				// B10's words, of a row that goes.
				m.failed = append(m.failed, &failedUpload{srv: 0, key: 7, roomID: ref.id, name: sanitize.Line(name)})
				m.notice = nil
				feed(m, fileCame(7))
				draw("NAME", " was sent after all")
			}
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}

// C21 (B7): what changes while the file is opened is looked at as the
// question would open.
func TestUploadAgainChangedWhileOpening(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(m *Shell)
		want string
	}{
		"drop": {func(m *Shell) { feed(m, state(client.Backoff, "")) }, "! not connected, nothing sent"},
		"user_id": {func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		}, "nothing sent: you are signed in as another account now"},
		"capability": {func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "history") }, "this server doesn't take files"},
	} {
		m, s, d := tryShell(t, 100)
		openMenu(t, m)
		cmd := chooseTry(m)
		tc.do(m)
		lookDone(t, m, cmd)
		if m.confirm != nil || m.look != nil || noteText(m) != tc.want || len(m.failed) != 1 || len(s.posts) != 1 {
			t.Errorf("%s: asked %q, bar %q", name, askedText(m), noteText(m))
		}
		d.closed(t, 1)
	}
}
