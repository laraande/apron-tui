package ui

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The banner (slice M4.5a, docs/briefs/M4.5a.md).

// rex is the Options of a run in a terminal the environment names, with
// "desktop" in notify.
func rex() Options {
	return Options{Banner: BannerOptions{Desktop: true, Env: notify.OSC777}}
}

// bannerShell is unreadShell's #general (g) in view, with #ops (o), on
// two servers, the first "Example Chat"; the clock is *now.
func bannerShell(t *testing.T, o Options, now *time.Time) *Shell {
	t.Helper()
	m, _ := unreadShell(t, 100, 24, 3, 3, now)
	m.opts.Banner, m.opts.Bell, m.opts.ASCII = o.Banner, o.Bell, o.ASCII
	keys(m, "x")
	return m
}

// mention is a live mention of you by Bob in room.
func mention(room string) serverMsg {
	return wrote(room, client.WhyMention|client.WhyJoined, "bob", "Bob")
}

// wrote is a live message in room by id, named name, matching why.
func wrote(room string, why client.NotifyWhy, id, name string) serverMsg {
	return serverMsg{0, client.Notify{RoomID: room, Why: why, UserID: id, Name: name}}
}

// bannerOf is the title and body of the OSC 777 banner msg sends, ""
// and "" for none.
func bannerOf(t *testing.T, m *Shell, msg tea.Msg) (title, body string) {
	t.Helper()
	out := rawOf(feed(m, msg))
	i := strings.Index(out, "\x1b]777;notify;")
	if i < 0 {
		return "", ""
	}
	rest, _, ok := strings.Cut(out[i+len("\x1b]777;notify;"):], "\a")
	if !ok || strings.Count(out, "\x1b]777;") != 1 {
		t.Fatalf("banner %q", out)
	}
	title, body, _ = strings.Cut(rest, ";")
	return title, body
}

// banners feeds msg and reports how many banners went.
func banners(m *Shell, msg tea.Msg) int {
	n := m.banners.sent
	feed(m, msg)
	return m.banners.sent - n
}

// C2 (B2): one sequence for a message, a forced one in any terminal,
// which is not asked for its name.
func TestBannerOneSequence(t *testing.T) {
	var now time.Time
	for _, tc := range []struct {
		name string
		o    BannerOptions
		want string // the start of what is written
	}{
		{"desktop", BannerOptions{Desktop: true, Env: notify.OSC9}, "\x1b]9;"},
		{"osc777 over the terminal's", BannerOptions{Desktop: true, Env: notify.OSC9, Forced: notify.OSC777}, "\x1b]777;"},
		{"osc9 alone, unknown terminal", BannerOptions{Forced: notify.OSC9}, "\x1b]9;"},
		{"kitty", BannerOptions{Desktop: true, Env: notify.OSC99}, "\x1b]99;"},
	} {
		m := bannerShell(t, Options{Banner: tc.o}, &now)
		feed(m, tea.BlurMsg{})
		out := rawOf(feed(m, mention("o")))
		// OSC 99 is two parts of one banner.
		n := strings.Count(out, "\x1b]")
		if tc.o.Env == notify.OSC99 {
			n--
		}
		if !strings.HasPrefix(out, tc.want) || n != 1 {
			t.Errorf("%s: %q", tc.name, out)
		}
		if tc.o.Forced != notify.NoProtocol && (m.banners.asked || m.bannerQuery() != nil) {
			t.Errorf("%s: asked for its name", tc.name)
		}
	}
	m := bannerShell(t, Options{}, &now)
	feed(m, tea.BlurMsg{})
	if banners(m, mention("o")) != 0 || m.bannerQuery() != nil {
		t.Error("off by default")
	}
}

// C4 (B4): the terminal is asked once in a run, at the start or when r or
// e leaves "desktop" needing it; never Apple's Terminal; each answer
// gives its sequence.
func TestBannerAsk(t *testing.T) {
	asks := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		b, ok := cmd().(tea.BatchMsg)
		return ok && len(b) == 2 && b[0]() == tea.RequestTerminalVersion()
	}
	desktop := BannerOptions{Desktop: true}
	m := NewShell(oneServer(), Options{Banner: desktop})
	if !asks(m.bannerQuery()) {
		t.Fatal("not asked at the start")
	}
	if m.bannerQuery() != nil {
		t.Error("asked twice")
	}
	// Init asks.
	m = NewShell(oneServer(), Options{Banner: desktop})
	if m.Init(); !m.banners.asked {
		t.Error("Init did not ask")
	}
	for name, o := range map[string]BannerOptions{
		"Apple_Terminal": {Desktop: true, NoAsk: true},
		"named":          {Desktop: true, Env: notify.OSC777},
		"forced":         {Desktop: true, Forced: notify.OSC9},
		"no desktop":     {},
	} {
		if m := NewShell(oneServer(), Options{Banner: o}); m.bannerQuery() != nil {
			t.Errorf("%s: asked", name)
		}
	}
	// r puts "desktop" in, or takes out the word that forced.
	for name, from := range map[string]BannerOptions{"put in": {}, "no longer forced": {Desktop: true, Forced: notify.OSC9}} {
		m := NewShell(oneServer(), Options{Banner: from})
		m.applyOptions(Options{Banner: desktop})
		if !m.banners.asked || !m.banners.waiting {
			t.Errorf("%s: not asked", name)
		}
	}
	for name, want := range map[string]notify.Protocol{
		"rex 1.0.1": notify.OSC777, "Ghostty 1.2": notify.OSC777, "wezterm": notify.OSC777, "foot(1.16)": notify.OSC777,
		"iTerm2 3.5": notify.OSC9, "kitty(0.30)": notify.OSC99, "XTerm(390)": notify.NoProtocol,
	} {
		m := NewShell(oneServer(), Options{Banner: desktop})
		m.bannerQuery()
		feed(m, tea.TerminalVersionMsg{Name: name})
		if got := m.bannerInUse(); got != want || m.banners.waiting {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// C5 (B4, B5, B10): the terminal's name, states against inputs, as the
// brief's first table.
func TestBannerNameStates(t *testing.T) {
	var (
		desktop = BannerOptions{Desktop: true}
		named   = BannerOptions{Desktop: true, Env: notify.OSC9}
		apple   = BannerOptions{Desktop: true, NoAsk: true}
		forced  = BannerOptions{Desktop: true, Forced: notify.OSC777}
	)
	rexSays := tea.TerminalVersionMsg{Name: "rex 1.0.1"}
	other := tea.TerminalVersionMsg{Name: "XTerm(390)"}
	states := []struct {
		name string
		o    BannerOptions
		at   []tea.Msg // what came before
		ed   bool      // an editor takes the terminal
		// The row's value at the state, and after each input.
		now, put, takenOut, isForced, answer, passed string
		away                                         int // banners a message while away sends
	}{
		{"named by the environment", named, nil, false, "on, OSC 9", "on, OSC 9", "off", "on, OSC 777", "on, OSC 9", "on, OSC 9", 1},
		{"Apple_Terminal", apple, nil, false, "off", "off", "off", "on, OSC 777", "on, OSC 777", "off", 0},
		{"asked, waiting", desktop, nil, false, "asking the terminal", "asking the terminal", "off", "on, OSC 777", "on, OSC 777", "off", 0},
		{"waiting, an editor", desktop, nil, true, "asking the terminal", "asking the terminal", "off", "on, OSC 777", "on, OSC 777", "off", 0},
		{"asked, 2 s passed", desktop, []tea.Msg{bannerWaitMsg{}}, false, "off", "off", "off", "on, OSC 777", "on, OSC 777", "off", 0},
		{"answered, known", desktop, []tea.Msg{rexSays}, false, "on, OSC 777", "on, OSC 777", "off", "on, OSC 777", "on, OSC 777", "on, OSC 777", 1},
		{"answered, not known", desktop, []tea.Msg{other}, false, "off", "off", "off", "on, OSC 777", "on, OSC 777", "off", 0},
	}
	value := func(m *Shell) string {
		v, _ := m.bannerRow()
		return linePlain(v)
	}
	for _, s := range states {
		build := func() (*Shell, *time.Time) {
			now := new(time.Time)
			m := bannerShell(t, Options{Banner: s.o}, now)
			m.bannerQuery()
			feed(m, s.at...)
			if s.ed {
				m.handOver()
			}
			return m, now
		}
		check := func(input string, m *Shell, want string) {
			if got := value(m); got != want {
				t.Errorf("%s, %s: %q, want %q", s.name, input, got, want)
			}
		}
		m, _ := build()
		check("as it is", m, s.now)
		asked := m.banners.asked

		// r takes "desktop" out, then puts it back: never asked again.
		m, _ = build()
		m.applyOptions(Options{Banner: BannerOptions{NoAsk: s.o.NoAsk, Env: s.o.Env}})
		check("taken out", m, s.takenOut)
		m.applyOptions(Options{Banner: s.o})
		check("put back", m, s.put)
		if m.banners.asked != asked {
			t.Errorf("%s: asked again", s.name)
		}

		// A forced one, then taken out again.
		m, _ = build()
		f := forced
		f.Env, f.NoAsk = s.o.Env, s.o.NoAsk
		m.applyOptions(Options{Banner: f})
		check("forced", m, s.isForced)
		m.applyOptions(Options{Banner: s.o})
		check("no longer forced", m, s.put)

		m, _ = build()
		feed(m, rexSays)
		check("an answer", m, s.answer)
		// A second answer changes no name that is known.
		feed(m, tea.TerminalVersionMsg{Name: "iTerm2 3"})
		check("a second answer", m, s.answer)

		m, _ = build()
		feed(m, bannerWaitMsg{})
		check("2 s pass", m, s.passed)
		if s.name == "asked, waiting" {
			// A late answer counts.
			feed(m, rexSays)
			check("a late answer", m, "on, OSC 777")
		}

		m, now := build()
		feed(m, tea.BlurMsg{})
		want := s.away
		if s.ed {
			want = 0
		}
		if got := banners(m, mention("o")); got != want {
			t.Errorf("%s: a message sent %d banners, want %d", s.name, got, want)
		}
		// One that sent nothing is not sent later, nor counted.
		feed(m, rexSays)
		if s.ed {
			m.resumed()
			feed(m, tea.BlurMsg{})
		}
		if want == 0 && m.banners.sent != 0 {
			t.Errorf("%s: a banner went later", s.name)
		}
		*now = now.Add(time.Millisecond)
		if want == 0 && (s.o != named) && banners(m, mention("o")) != 1 {
			t.Errorf("%s: the stopped message held back the next", s.name)
		}
	}
	// An answer that nothing asked for is kept.
	m := NewShell(oneServer(), Options{})
	feed(m, rexSays)
	m.applyOptions(Options{Banner: desktop})
	if m.banners.asked || m.bannerInUse() != notify.OSC777 {
		t.Errorf("unasked answer: asked %v, %q", m.banners.asked, m.bannerInUse())
	}
}

// C8 (B8): a banner goes for what rings, only while you are away.
func TestBannerWhen(t *testing.T) {
	recovery := serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyMention, Missed: true, Messages: 1, Mentions: 1}}
	states := []struct {
		name string
		to   func(m *Shell, now *time.Time)
		want int
	}{
		{"in front", func(*Shell, *time.Time) {}, 0},
		{"focus out", func(m *Shell, _ *time.Time) { feed(m, tea.BlurMsg{}) }, 1},
		{"idle", func(_ *Shell, now *time.Time) { *now = now.Add(defaultIdleAfter) }, 1},
		{"back by focus", func(m *Shell, _ *time.Time) { feed(m, tea.BlurMsg{}, tea.FocusMsg{}) }, 0},
		{"back by a key", func(m *Shell, _ *time.Time) { feed(m, tea.BlurMsg{}); keys(m, "x") }, 0},
		{"back by a paste", func(m *Shell, _ *time.Time) { feed(m, tea.BlurMsg{}, tea.PasteMsg{Content: "x"}) }, 0},
		{"back by the mouse", func(m *Shell, _ *time.Time) { feed(m, tea.BlurMsg{}, tea.MouseClickMsg{X: 1, Y: 1}) }, 0},
	}
	for _, s := range states {
		for room, msg := range map[string]serverMsg{"the room on screen": mention("g"), "another room": mention("o"), "a recovery": recovery} {
			for _, bell := range []bool{false, true} {
				var now time.Time
				o := rex()
				o.Bell = bell
				m := bannerShell(t, o, &now)
				s.to(m, &now)
				if got := banners(m, msg); got != s.want {
					t.Errorf("%s, %s, bell %v: %d banners, want %d", s.name, room, bell, got, s.want)
				}
			}
		}
	}
	// An edit off screen that adds you rings in front, and sends none.
	var now time.Time
	m := bannerShell(t, rex(), &now)
	m.opts.Bell = true
	edit := serverMsg{0, client.Notify{RoomID: "g", Why: client.WhyMention, Edited: 12345, UserID: "bob", Name: "Bob"}}
	if got := banners(m, edit); got != 0 || m.rang != 1 {
		t.Errorf("an edit off screen: %d banners, %d rings", got, m.rang)
	}
	feed(m, tea.BlurMsg{})
	now = now.Add(time.Minute)
	if _, body := bannerOf(t, m, edit); body != "Bob mentioned you" {
		t.Errorf("an edit while away: %q", body)
	}
}

// N208, B12: the banner of an edit that adds you names the message's
// author; the snapshot does not say who saved it.
func TestN208_EditBannerNamesTheAuthor(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	feed(m, tea.BlurMsg{})
	edit := serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyMention, Edited: 12345, UserID: "dee", Name: "Dee"}}
	if _, body := bannerOf(t, m, edit); body != "Dee mentioned you" {
		t.Errorf("body %q, want the author's name", body)
	}
}

// C9 (B9): nothing goes while an editor or a sign-in has the terminal,
// nor before its return is handled; the return is input.
func TestBannerHandover(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	// A focus out before the return is forgotten.
	m.handOver()
	feed(m, tea.BlurMsg{})
	if banners(m, mention("o")) != 0 {
		t.Error("a banner while the terminal is held")
	}
	m.resumed()
	if banners(m, mention("o")) != 0 || banners(m, mention("g")) != 0 {
		t.Error("a banner after the return with no focus out")
	}
	// A focus out after it is one as any other: also for what waited.
	feed(m, tea.BlurMsg{})
	if banners(m, mention("o")) != 1 {
		t.Error("no banner after a focus out")
	}
	// Idle counts from the return.
	m = bannerShell(t, rex(), &now)
	m.handOver()
	now = now.Add(2 * defaultIdleAfter)
	m.resumed()
	if banners(m, mention("o")) != 0 {
		t.Error("idle right after the return")
	}
	now = now.Add(defaultIdleAfter)
	if banners(m, mention("o")) != 1 {
		t.Error("no banner after idle_after")
	}

	// The editor itself: its exit and the return's handling apart.
	o := reloadable(func() PrefsReload { return PrefsReload{Opts: rex(), Same: true} })
	o.Banner = rex().Banner
	m = bannerShell(t, rex(), &now)
	m.opts.Prefs = o.Prefs
	var ret tea.ExecCallback
	m.exec = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd { ret = fn; return nil }
	keys(m, "f2", "e")
	if ret == nil {
		t.Fatal("no editor")
	}
	feed(m, tea.BlurMsg{})
	if banners(m, mention("o")) != 0 {
		t.Error("a banner between the editor's end and its return")
	}
	feed(m, ret(nil))
	feed(m, tea.BlurMsg{})
	if banners(m, mention("o")) != 1 {
		t.Error("no banner after the return and a focus out")
	}

	// A sign-in.
	sm, _ := signedOutShell(t, SignInOutcome{Reason: "refused"})
	sm.opts.Banner = rex().Banner
	sm.handOver()
	feed(sm, tea.BlurMsg{})
	if banners(sm, mention("o")) != 0 {
		t.Error("a banner during a sign-in")
	}
}

// M4.5c C1-C3 (B1, B2, S-L7): one banner for each message, at most five in
// any 10 s over all rooms and servers; what comes past that is dropped.
func TestBannerRate(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	// A message in front is not counted.
	for range 10 {
		if banners(m, mention("o")) != 0 {
			t.Fatal("in front")
		}
	}
	feed(m, tea.BlurMsg{})
	// Five in one room within a second, each with its own sender.
	for i, name := range []string{"Bob", "Carol", "Dee", "Eve", "Fay"} {
		_, body := bannerOf(t, m, wrote("o", client.WhyMention, "u_"+name, name))
		if body != name+" mentioned you" {
			t.Errorf("message %d: %q", i, body)
		}
		now = now.Add(100 * time.Millisecond)
	}
	// So do five rooms at once.
	now = now.Add(time.Minute)
	first := now
	n := 0
	for _, room := range []string{"o", "g", "d", "e", "r_new"} {
		n += banners(m, mention(room))
	}
	if n != 5 {
		t.Errorf("five rooms at once: %d banners", n)
	}
	// A sixth sends none, of any room or server, and nothing follows it.
	other := mention("o")
	other.i = 1
	for _, msg := range []serverMsg{mention("o"), mention("r_other"), other} {
		if banners(m, msg) != 0 {
			t.Errorf("a sixth: %+v", msg)
		}
	}
	now = first.Add(10*time.Second - time.Millisecond)
	if banners(m, mention("o")) != 0 {
		t.Error("sent before 10 s were over")
	}
	now = first.Add(10 * time.Second)
	if out := rawOf(feed(m, tea.BlurMsg{})); strings.Contains(out, "\x1b]777;") {
		t.Errorf("sent later: %q", out)
	}
	if banners(m, mention("o")) != 1 {
		t.Error("none 10 s after the first")
	}

	// Neither one with no sequence nor one while an editor has the
	// terminal counts.
	now = now.Add(time.Minute)
	m.opts.Banner = BannerOptions{Desktop: true}
	for range 10 {
		banners(m, mention("o"))
	}
	m.opts.Banner = rex().Banner
	m.handOver()
	for range 10 {
		banners(m, mention("o"))
	}
	m.resumed()
	feed(m, tea.BlurMsg{})
	n = 0
	for range 4 {
		n += banners(m, mention("o"))
	}
	if n != 4 {
		t.Errorf("after ten with no sequence and ten with an editor: %d", n)
	}
	// Coming back, r and a pause leave the limit as it is.
	keys(m, "y")
	m.applyOptions(m.opts)
	feed(m, serverMsg{0, client.Quiet{On: true, Paused: true}}, serverMsg{0, client.Quiet{}}, tea.BlurMsg{})
	n = banners(m, mention("o")) + banners(m, mention("o"))
	if n != 1 {
		t.Errorf("after a return, r and a pause: %d, want the fifth only", n)
	}
}

// M4.5c C4, C5 (S-L7): 1 000 mentions in a minute, in one room and over 50:
// never more than five banners in any 10 s, and no title made for one that
// is dropped; the bell rings at most six times for a room, and once a
// second in all.
func TestBannerFlood(t *testing.T) {
	for _, rooms := range []int{1, 50} {
		var now time.Time
		o := rex()
		o.Bell = true
		m := bannerShell(t, o, &now)
		feed(m, tea.BlurMsg{})
		var sent, rang []time.Time
		byRoom := map[string]int{}
		for i := range 1000 {
			room := "r" + strconv.Itoa(i%rooms)
			before := m.rang
			if banners(m, mention(room)) != 0 {
				sent = append(sent, now)
			}
			if m.rang != before {
				rang = append(rang, now)
				byRoom[room]++
			}
			now = now.Add(time.Minute / 1000)
		}
		// Five in each of the six windows of the minute.
		if len(sent) != 30 {
			t.Errorf("%d rooms: %d banners in a minute", rooms, len(sent))
		}
		for i := 5; i < len(sent); i++ {
			if d := sent[i].Sub(sent[i-5]); d < 10*time.Second {
				t.Errorf("%d rooms: six banners in %v", rooms, d)
			}
		}
		for room, n := range byRoom {
			if n > 6 {
				t.Errorf("%d rooms: %s rang %d times", rooms, room, n)
			}
		}
		for i := 1; i < len(rang); i++ {
			if d := rang[i].Sub(rang[i-1]); d < time.Second {
				t.Errorf("%d rooms: two rings in %v", rooms, d)
			}
		}
		if len(rang) == 0 {
			t.Errorf("%d rooms: the bell never rang", rooms)
		}
		// The limit holds five times and nothing of a room, and a dropped
		// one makes nothing: no name, no title.
		now = sent[len(sent)-1]
		ev, _ := mention("o").ev.(client.Notify)
		if n := testing.AllocsPerRun(100, func() { m.bannerEvent(0, ev) }); n != 0 {
			t.Errorf("%d rooms: %v allocations for a dropped banner", rooms, n)
		}
	}
}

// C11 (B11): the title.
func TestBannerTitle(t *testing.T) {
	long := strings.Repeat("abcdefghij", 6)
	for _, tc := range []struct {
		name  string
		ascii bool
		setup []tea.Msg
		room  string
		one   bool // one server
		want  string
	}{
		{"two servers", false, nil, "o", false, "apron-tui · #ops · Example Chat"},
		{"one server", false, nil, "o", true, "apron-tui · #ops"},
		{"a thread", false, []tea.Msg{roomsPut(0, client.Room{ID: "t", Title: "plans", Parent: "o"})}, "t", true, "apron-tui · #ops › plans"},
		{"a private room", false, []tea.Msg{roomsPut(0, client.Room{ID: "v", Title: "vault", Private: true})}, "v", true, "apron-tui · 🔒 vault"},
		{"a long name", false, []tea.Msg{roomsPut(0, client.Room{ID: "o", Title: long})}, "o", true, "apron-tui · #" + long[:38] + "…"},
		{"a long server name", false, []tea.Msg{serverMsg{0, client.ServerChanged{Server: proto.Server{Title: long}}}}, "o", false, "apron-tui · #ops · " + long[:23] + "…"},
		{"no row", false, nil, "r_nowhere", true, "apron-tui · r_nowhere"},
		{"a room past the cut of a name", false, []tea.Msg{roomsPut(0, client.Room{ID: "o", Title: strings.Repeat(";", 70) + "ops"})}, "o", true, "apron-tui · #ops"},
		{"a private one", false, []tea.Msg{roomsPut(0, client.Room{ID: "v", Title: strings.Repeat("<", 70) + "vault", Private: true})}, "v", true, "apron-tui · 🔒 vault"},
		{"a thread and its room", false, []tea.Msg{roomsPut(0, client.Room{ID: "o", Title: strings.Repeat("&", 70) + "ops"}), roomsPut(0, client.Room{ID: "t", Title: strings.Repeat(";", 70) + "plans", Parent: "o"})}, "t", true, "apron-tui · #ops › plans"},
		{"a server", false, []tea.Msg{serverMsg{0, client.ServerChanged{Server: proto.Server{Title: strings.Repeat(";", 70) + "chat"}}}}, "o", false, "apron-tui · #ops · chat"},
		{"an ID with no row", false, nil, strings.Repeat(";", 70) + "nowhere", true, "apron-tui · nowhere [≈]"},
		{"an ID that lost a character, with no row", false, nil, "z;z", true, "apron-tui · zz [≈]"},
		{"and with one", false, []tea.Msg{roomsPut(0, client.Room{ID: "z;z"})}, "z;z", true, "apron-tui · #zz [≈]"},
		{"and private, its title a lock only", false, []tea.Msg{roomsPut(0, client.Room{ID: "z;z", Title: "🔒", Private: true})}, "z;z", true, "apron-tui · 🔒 zz [≈]"},
		{"and a thread", false, []tea.Msg{roomsPut(0, client.Room{ID: "z;z", Parent: "o"})}, "z;z", true, "apron-tui · #ops › zz [≈]"},
		{"and a long one, which keeps the mark", false, []tea.Msg{roomsPut(0, client.Room{ID: long + ";"})}, long + ";", true, "apron-tui · #" + long[:34] + "… [≈]"},
		{"and a title in its place", false, []tea.Msg{roomsPut(0, client.Room{ID: "z;z", Title: "zoo"})}, "z;z", true, "apron-tui · #zoo"},
		{"a thread under a long room name", false, []tea.Msg{roomsPut(0, client.Room{ID: "o", Title: "release planning release planning release planning"}), roomsPut(0, client.Room{ID: "t", Title: "hotfix", Parent: "o"})}, "t", true, "apron-tui · #release planning release plan… › hotfix"},
		{"a long thread under one", false, []tea.Msg{roomsPut(0, client.Room{ID: "o", Title: long}), roomsPut(0, client.Room{ID: "t", Title: long, Parent: "o"})}, "t", true, "apron-tui · #" + long[:10] + "… › " + long[:24] + "…"},
		{"a long thread under a short one", false, []tea.Msg{roomsPut(0, client.Room{ID: "t", Title: long, Parent: "o"})}, "t", true, "apron-tui · #ops › " + long[:32] + "…"},
		{"ASCII", true, nil, "o", false, "apron-tui - #ops - Example Chat"},
		{"ASCII, cut", true, []tea.Msg{roomsPut(0, client.Room{ID: "o", Title: long}), serverMsg{0, client.ServerChanged{Server: proto.Server{Title: long}}}}, "o", false, "apron-tui - #" + long[:36] + "... - " + long[:21] + "..."},
	} {
		var now time.Time
		o := rex()
		o.ASCII = tc.ascii
		m := bannerShell(t, o, &now)
		if tc.one {
			m.servers = m.servers[:1]
		}
		feed(m, tc.setup...)
		feed(m, tea.BlurMsg{})
		if got, _ := bannerOf(t, m, mention(tc.room)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// C12, C13 (B12, B13): the body.
func TestBannerBody(t *testing.T) {
	all := client.WhyMention | client.WhyReply | client.WhyPrivate | client.WhyJoined
	for _, tc := range []struct {
		name  string
		why   client.NotifyWhy
		about client.NotifyWhy
		muted bool
		ev    client.Notify // Missed, FirstLoad, Edited; Private where why doesn't say it
		want  string
	}{
		{"a mention", client.WhyMention, all, false, client.Notify{}, "Bob mentioned you"},
		{"a reply", client.WhyReply, all, false, client.Notify{}, "Bob replied to you"},
		{"private", client.WhyPrivate, all, false, client.Notify{}, "Private message from Bob"},
		{"joined", client.WhyJoined, all, false, client.Notify{}, "New message from Bob"},
		{"a mention that replies", client.WhyMention | client.WhyReply, all, false, client.Notify{}, "Bob mentioned you"},
		{"a private reply", client.WhyReply | client.WhyPrivate, all, false, client.Notify{}, "Bob replied to you"},
		{"a mention left out", client.WhyMention | client.WhyReply, all &^ client.WhyMention, false, client.Notify{}, "Bob replied to you"},
		{"only one left out", client.WhyJoined, DefaultNotifyAbout, false, client.Notify{}, ""},
		{"unset notify_about", client.WhyPrivate | client.WhyJoined, 0, false, client.Notify{}, "Private message from Bob"},
		{"muted, a mention", client.WhyMention | client.WhyReply, all, true, client.Notify{}, "Bob mentioned you"},
		{"muted, no mention", client.WhyReply | client.WhyJoined, all, true, client.Notify{}, ""},
		{"muted, mentions left out", client.WhyMention, all &^ client.WhyMention, true, client.Notify{}, ""},
		{"an edit", client.WhyMention, all, false, client.Notify{Edited: 12345}, "Bob mentioned you"},
		// M4.5c B3, B4: what a recovery or a join brought, in counts.
		{"one mention", client.WhyMention | client.WhyJoined, all, false, missed(1, 1), "1 mention while disconnected"},
		{"mentions", client.WhyMention, all, false, missed(2, 2), "2 mentions while disconnected"},
		{"one message", client.WhyJoined, all, false, missed(1, 0), "1 message while disconnected"},
		{"messages", client.WhyJoined, all, false, missed(5, 0), "5 messages while disconnected"},
		{"one private", client.WhyPrivate | client.WhyJoined, all, false, missed(1, 0), "1 private message while disconnected"},
		{"mentions and private", client.WhyMention | client.WhyPrivate | client.WhyJoined, all, false, missed(7, 2), "2 mentions, 5 private messages while disconnected"},
		{"mentions and messages", client.WhyMention | client.WhyJoined, all, false, missed(4, 1), "1 mention, 3 messages while disconnected"},
		{"mentions only chosen of a joined room", client.WhyMention | client.WhyJoined, DefaultNotifyAbout, false, missed(4, 1), "1 mention while disconnected"},
		{"a private room, private left out", client.WhyPrivate | client.WhyJoined, all &^ client.WhyPrivate, false, missed(3, 0), "3 messages while disconnected"},
		{"mentions left out, private", client.WhyMention | client.WhyPrivate | client.WhyJoined, all &^ client.WhyMention, false, missed(3, 1), "3 private messages while disconnected"},
		{"mentions left out, joined", client.WhyMention | client.WhyJoined, all &^ client.WhyMention, false, missed(3, 1), "3 messages while disconnected"},
		{"an edit made an unread one a mention", client.WhyMention | client.WhyPrivate | client.WhyJoined, all, false, client.Notify{Missed: true, Messages: 2, Mentions: 1, Others: 2}, "1 mention, 2 private messages while disconnected"},
		{"the same, mentions left out", client.WhyMention | client.WhyPrivate | client.WhyJoined, all &^ client.WhyMention, false, client.Notify{Missed: true, Messages: 2, Mentions: 1, Others: 2}, "2 private messages while disconnected"},
		// The kinds are of the counts, not of why, which is of the room's net
		// counts (found by the code review).
		{"a new mention where one was deleted", client.WhyPrivate | client.WhyJoined, DefaultNotifyAbout, false, missed(3, 1), "1 mention, 2 private messages while disconnected"},
		{"new private ones where as many were deleted", client.WhyMention, DefaultNotifyAbout, false, client.Notify{Missed: true, Private: true, Messages: 2, Mentions: 1, Others: 1}, "1 mention, 1 private message while disconnected"},
		{"the same, muted", client.WhyMention, DefaultNotifyAbout, true, client.Notify{Missed: true, Private: true, Messages: 2, Mentions: 1, Others: 1}, "1 mention while disconnected"},
		{"the same, not private", client.WhyMention, all, false, missed(2, 1), "1 mention, 1 message while disconnected"},
		{"a join", client.WhyPrivate | client.WhyJoined, all, false, client.Notify{Missed: true, FirstLoad: true, Messages: 3, Others: 3}, "3 private messages"},
		{"a join with a mention", client.WhyMention | client.WhyJoined, all, false, client.Notify{Missed: true, FirstLoad: true, Messages: 2, Mentions: 1, Others: 1}, "1 mention, 1 message"},
		{"a muted recovery", client.WhyJoined, all, true, missed(3, 0), ""},
		{"a muted recovery with a mention", client.WhyMention | client.WhyPrivate | client.WhyJoined, all, true, missed(3, 1), "1 mention while disconnected"},
		{"no + for a lower bound", client.WhyJoined, all, false, missed(100000, 0), "100000 messages while disconnected"},
	} {
		var now time.Time
		m := bannerShell(t, rex(), &now)
		m.opts.NotifyAbout = tc.about
		feed(m, tea.BlurMsg{})
		ev := tc.ev
		ev.RoomID, ev.Why, ev.Muted = "o", tc.why, tc.muted
		if !ev.Missed {
			ev.UserID, ev.Name = "bob", "Bob"
		} else if tc.why&client.WhyPrivate != 0 {
			ev.Private = true
		}
		if _, got := bannerOf(t, m, serverMsg{0, ev}); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// M4.5c B4: what a recovery rings for always has a count to say: over each
// notify_about, each Why, and the counts ringMissed can give with it (no kind
// in Why has a count of 0, and Others is at least Messages less Mentions).
func TestBannerMissedNeverEmpty(t *testing.T) {
	n := 0
	for about := client.NotifyWhy(1); about <= client.WhyMention|client.WhyReply|client.WhyPrivate|client.WhyJoined; about++ {
		for bits := range 16 { // mentions and messages in Why, private, muted
			for counts := range 27 {
				ev := client.Notify{Missed: true, Private: bits&4 != 0, Muted: bits&8 != 0,
					Messages: counts % 3, Mentions: counts / 3 % 3, Others: counts / 9}
				if bits&1 != 0 {
					ev.Why |= client.WhyMention
				}
				if bits&2 != 0 {
					ev.Why |= client.WhyJoined
					if ev.Private {
						ev.Why |= client.WhyPrivate
					}
				}
				if bits&1 != 0 && ev.Mentions == 0 || bits&2 != 0 && ev.Messages == 0 ||
					ev.Others > ev.Messages || ev.Others < ev.Messages-ev.Mentions {
					continue // not an event of ringMissed
				}
				m := &Shell{opts: Options{NotifyAbout: about}}
				chosen := m.triggers(ev.Muted)
				if ev.Why&chosen == 0 {
					continue // no banner
				}
				n++
				if missedCounts(ev, chosen).sum() == 0 {
					t.Errorf("notify_about %v, %+v: no count", about, ev)
				}
			}
		}
	}
	if n == 0 {
		t.Error("no event tried")
	}
}

// missed is the event of a recovery that brought messages, mentions of
// them.
func missed(messages, mentions int) client.Notify {
	return client.Notify{Missed: true, Messages: messages, Mentions: mentions, Others: messages - mentions}
}

// Banners at one reading of the clock have ids of their own in OSC 99, so
// that none replaces another (M4.5c, B1).
func TestBannerIDs(t *testing.T) {
	var now time.Time
	m := bannerShell(t, Options{Banner: BannerOptions{Forced: notify.OSC99}}, &now)
	feed(m, tea.BlurMsg{})
	ids := map[string]bool{}
	for range 5 {
		out := rawOf(feed(m, mention("o")))
		_, id, _ := strings.Cut(out, "\x1b]99;i=")
		id, _, _ = strings.Cut(id, ":")
		ids[id] = true
	}
	if len(ids) != 5 || ids[""] {
		t.Errorf("ids: %v", ids)
	}
}

// M4.5c C8 (B2): six rooms recovered at once send five banners.
func TestBannerRecoveredRooms(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	feed(m, tea.BlurMsg{})
	n := 0
	for _, room := range []string{"o", "g", "d", "e", "r_one", "r_two"} {
		ev := missed(1, 1)
		ev.RoomID, ev.Why = room, client.WhyMention
		n += banners(m, serverMsg{0, ev})
	}
	if n != 5 {
		t.Errorf("six rooms recovered: %d banners", n)
	}
}

// senderOf is the sender in the banner's body for id named name, with idx.
func senderOf(t *testing.T, idx *client.PeopleIndex, id, name string) string {
	t.Helper()
	var now time.Time
	m := bannerShell(t, rex(), &now)
	publish(m, idx)
	feed(m, tea.BlurMsg{})
	_, body := bannerOf(t, m, wrote("o", client.WhyMention, id, name))
	got, ok := strings.CutSuffix(body, " mentioned you")
	if !ok {
		t.Fatalf("body %q", body)
	}
	return got
}

// C14, C15 (B14, B15): the sender as a name, with the ID or as an ID, without the
// characters a banner may not hold.
func TestBannerSender(t *testing.T) {
	idx := generalIndex(client.Person{UserID: "ada", Name: "Ada"}, client.Person{UserID: "u_2", Name: "Twin"},
		client.Person{UserID: "u_3", Name: "Twin"}, client.Person{UserID: "u_4", Name: "R&D"},
		client.Person{UserID: "u_5", Name: strings.Repeat(";", 70) + "Long"}, client.Person{UserID: "z;z", Name: "Zed"}, client.Person{UserID: "q&q"},
		client.Person{UserID: "u_6", Name: strings.Repeat("w", 40)}, client.Person{UserID: "u_7", Name: "Solo"})
	mark := " [≈]"
	for _, tc := range []struct{ name, id, shown, want string }{
		{"a name", "bj", "Bartholomew", "Bartholomew"},
		{"one the index does not hold", "new", "Newcomer", "Newcomer"},
		{"their own name", "ada", "Ada", "Ada"},
		{"cut to 32", "bj", strings.Repeat("x", 40), strings.Repeat("x", 31) + "…"},
		{"nothing visible", "u_9", "\u200b", "@u_9"},
		{"no name", "u_9", "", "@u_9"},
		{"starts with ~", "u_9", "~sys", "~sys (@u_9)"},
		{"starts with @", "u_9", "@x", "@x (@u_9)"},
		{"starts with #", "u_9", "#x", "#x (@u_9)"},
		{"apron-tui", "u_9", "apron-tui", "apron-tui (@u_9)"},
		{"apron-tui, split", "u_9", "apron;-tui", "apron-tui (@u_9)"},
		{"starts as a quote", "u_9", "> x", "> x (@u_9)"},
		{"a # only", "u_9", "#", "@u_9"},
		{"a system identity", "~server", "Server", "~server"},
		{"a system identity named as a user", "~room", "Ada", "~room"},
		{"a system identity with no name", "~room", "", "~room"},
		{"a system identity that lost a character", "~ro;om", "Room", "~room" + mark},
		{"a long system identity", "~" + strings.Repeat("x", 40), "", "~" + strings.Repeat("x", 30) + "…"},
		{"another's too", "u_2", "Twin", "Twin (@u_2)"},
		{"their ID too", "bob", "bob", "bob"},
		{"their look-alike ID too", "Аda", "Аda", "Аda" + mark},
		{"another's ID", "evil", "u_2", "u_2 (@evil)"},
		{"another's, with a look-alike ID", "аda", "Ada", "Ada (@аda)" + mark},
		{"another's long name, cut for the ID", "evil", strings.Repeat("w", 40), strings.Repeat("w", 23) + "… (@evil)"},
		{"a long ID, cut for the name", strings.Repeat("y", 40), "Ada", "Ada (@" + strings.Repeat("y", 24) + "…)"},
		{"both long", strings.Repeat("y", 40), strings.Repeat("w", 40), strings.Repeat("w", 7) + "… (@" + strings.Repeat("y", 19) + "…)"},
		{"another's, split by a ;", "evil", "A;da", "Ada (@evil)"},
		{"another's, split by a <", "evil", "<A&da", "Ada (@evil)"},
		{"their own name, with an &", "u_4", "R&D", "RD"},
		{"as another's shows", "evil", "RD", "RD (@evil)"},
		{"as another's ID shows", "evil", "zz", "zz (@evil)"},
		{"as another's ID shows, who has no name", "evil", "qq", "qq (@evil)"},
		{"an ID that reads as the name", "q&q", "qq", "qq"},
		{"and as another's", "a;da", "ada", "ada (@ada)" + mark},
		{"as another's shows, split too", "evil", "R;D", "RD (@evil)"},
		{"the same as another's, with an &", "evil", "R&D", "RD (@evil)"},
		{"as another's shows, past the cut of a name", "evil", "Long", "Long (@evil)"},
		{"a name past the cut", "bj", strings.Repeat(";", 70) + "Bart", "Bart"},
		{"an ID past the cut", strings.Repeat(";", 70) + "mallory", "", "@mallory" + mark},
		{"a look-alike ID", "аda", "Ada", "Ada (@аda)" + mark},
		{"a look-alike ID, no name", "аda", "", "@аda" + mark},
		{"an ID that lost a character", "u;9", "", "@u9" + mark},
		{"a name of the three only", "u_9", ";<&", "@u_9"},
		{"nothing of either", ";<", ";<&", "someone"},
		{"an ID of @ only", "@;", "", "someone"},
		{"no sender", "", "", "someone"},
	} {
		if got := senderOf(t, idx, tc.id, tc.shown); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// The other bodies name someone too.
	var now time.Time
	m := bannerShell(t, rex(), &now)
	feed(m, tea.BlurMsg{})
	if _, got := bannerOf(t, m, wrote("o", client.WhyJoined, "", "")); got != "" {
		t.Errorf("joined is not in the default: %q", got)
	}
	m.opts.NotifyAbout = client.WhyJoined
	if _, got := bannerOf(t, m, wrote("o", client.WhyJoined, "", "")); got != "New message from someone" {
		t.Errorf("no sender: %q", got)
	}
}

// C14, C15: an author whom only the pane tells apart, as one quoted by a
// link, counts by the name as a banner shows it.
func TestBannerSenderInPane(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	p := &paneData{owners: map[string]map[string]bool{}}
	for _, name := range []string{"R&D", "Q & A"} {
		addOwner(p.owners, "u_4", client.Person{UserID: "u_4", Name: name})
	}
	addOwner(p.owners, "r&d", client.Person{UserID: "r&d", Name: "Rod"})
	addOwner(p.owners, "z;z", client.Person{UserID: "z;z"})
	m.panes[roomRef{0, "o"}] = p
	for _, tc := range []struct{ id, name, want string }{
		{"evil", "RD", "RD (@evil)"}, {"evil", "R&D", "RD (@evil)"}, {"evil", "Q A", "Q A (@evil)"}, {"bj", "R&DX", "RDX"},
		{"evil", "zz", "zz (@evil)"}, {"z;z", "zz", "zz"}, {"u_4", "Q & A", "Q A"},
	} {
		if got := m.bannerSender(0, client.Notify{RoomID: "o", UserID: tc.id, Name: tc.name}); got != tc.want {
			t.Errorf("%s named %q: %q, want %q", tc.id, tc.name, got, tc.want)
		}
	}
}

// N86, B14: a name another user has too is followed by the ID in a banner,
// as in the pane (§3.3.1).
func TestN86_BannerSharedNameKeepsID(t *testing.T) {
	idx := generalIndex(client.Person{UserID: "alice", Name: "Alice"}, client.Person{UserID: "mallory", Name: "Alice"})
	if got := senderOf(t, idx, "mallory", "Alice"); got != "Alice (@mallory)" {
		t.Errorf("sender %q, want Alice (@mallory)", got)
	}
}

// C15 (B15): an untitled private room is named after its people as a banner
// shows them: the three characters go before the names are compared and cut,
// with the other such rooms, you, the people index and the room's own pane.
func TestBannerPeopleRoom(t *testing.T) {
	people := func(ps ...client.Person) *client.People { return &client.People{Known: true, Others: ps} }
	who := func(id, name string) client.Person { return client.Person{UserID: id, Name: name} }
	ada, evil := who("ada", "Ada"), who("evil", "A;da")
	mark := " [≈]"
	for _, tc := range []struct {
		name   string
		people *client.People
		other  *client.People // another such room's
		idx    []client.Person
		pane   []client.Person
		want   string
	}{
		{"a name", people(ada), nil, nil, nil, "Ada"},
		{"their own name, known to the index", people(ada), nil, []client.Person{ada}, nil, "Ada"},
		{"split, Ada in another room", people(evil), people(ada), nil, nil, "Ada (@evil)"},
		{"split, Ada in the index", people(evil), nil, []client.Person{ada, evil}, nil, "Ada (@evil)"},
		{"split, Ada in the pane", people(evil), nil, nil, []client.Person{ada}, "Ada (@evil)"},
		{"Ada, beside one split in the index", people(ada), nil, []client.Person{ada, evil}, nil, "Ada (@ada)"},
		{"Ada, beside an ID split in the index", people(ada), nil, []client.Person{ada, who("A;da", "Rod")}, nil, "Ada (@ada)"},
		{"Ada, beside one split in the pane", people(ada), nil, nil, []client.Person{evil}, "Ada (@ada)"},
		{"Ada, beside an ID split in the pane", people(ada), nil, nil, []client.Person{who("A;da", "Rod")}, "Ada (@ada)"},
		{"your name, split", people(who("evil", "M;e")), nil, nil, nil, "Me (@evil)"},
		{"past the cut of a name", people(who("ann", strings.Repeat(";", 70)+"Ann")), nil, nil, nil, "Ann"},
		{"two that read the same", people(who("u_1", "R&D"), who("u_2", "RD")), nil, nil, nil, "RD (@u_1), RD (@u_2)"},
		{"a long name keeps the ID", people(who("evil", strings.Repeat("w", 50))), people(who("u_1", strings.Repeat("w", 50))), nil, nil, strings.Repeat("w", 23) + "… (@evil)"},
		{"by an ID that lost a character", people(who("z;z", "")), nil, nil, nil, "zz" + mark},
		{"and a name that reads as it", people(who("z;z", "zz")), people(who("zz", "")), nil, nil, "zz (@zz)" + mark},
		{"nothing left of one of two", people(ada, who(";", "<")), nil, nil, nil, "? [≈], Ada"},
		{"nothing left of one, another named ?", people(who(";", ""), who("u", "?")), nil, nil, nil, "? (@u), ? [≈]"},
		{"a long ID that lost a character", people(who("77777777-7b1e-4c55-9d02-aa10ffee999;9", "")), nil, nil, nil, "77777777-7b1e-4c55-9d02-aa10ffe…" + mark},
		{"and with more to follow", people(who("77777777-7b1e-4c55-9d02-aa10ffee999;9", ""), who("zed", "Zed")), nil, nil, nil, "77777777-7b1e-4c55-9d02-aa10ffe…" + mark + "…"},
		{"a long ID that lost none", people(who("77777777-7b1e-4c55-9d02-aa10ffee9999", "")), nil, nil, nil, "77777777-7b1e-4c55-9d02-aa10ffee9999"},
		{"the cut inside the second", people(who("aaron", "Aaron Abernathy-Wellington-Smyth"), who("evil", "M;e")), nil, nil, nil, "Aaron Abernathy-Wellington-Smyth, …"},
		{"the cut inside the third", people(ada, who("bob", "Bob"), who("zed", strings.Repeat("z", 30))), nil, nil, nil, "Ada, Bob, …"},
		{"the cut inside the first", people(who("w", strings.Repeat("w", 40)), who("zed", "Zed")), nil, nil, nil, strings.Repeat("w", 36) + "…"},
		{"the cut inside the only one", people(who("w", strings.Repeat("w", 40))), nil, nil, nil, strings.Repeat("w", 36) + "…"},
		{"the cut inside the count", &client.People{Known: true, Others: []client.Person{who("w", strings.Repeat("w", 33))}, More: 300}, nil, nil, nil, strings.Repeat("w", 33) + ", …"},
		{"two that just fit", people(who("w", strings.Repeat("w", 32)), who("zed", "Zed")), nil, nil, nil, strings.Repeat("w", 32) + ", Zed"},
		{"a lock in front of the first", people(who("l", "🔒 Lee"), who("zed", "🔓 Zed")), nil, nil, nil, "Lee, 🔓 Zed"},
		{"nothing left of the only one", people(who(";", "<")), nil, nil, nil, ""},
		{"only you", people(), nil, nil, nil, "You"},
		{"not known yet", &client.People{}, nil, nil, nil, "Private room"},
		{"more than are held", &client.People{Known: true, Others: []client.Person{ada}, More: 3}, nil, nil, nil, "Ada, +3"},
	} {
		var now time.Time
		m := bannerShell(t, rex(), &now)
		m.servers = m.servers[:1]
		m.servers[0].youID, m.servers[0].youName = "me", "Me"
		rooms := []client.Room{{ID: "v", Private: true, People: tc.people}}
		if tc.other != nil {
			rooms = append(rooms, client.Room{ID: "w", Private: true, People: tc.other})
		}
		feed(m, roomsPut(0, rooms...))
		if tc.idx != nil {
			publish(m, generalIndex(tc.idx...))
		}
		if tc.pane != nil {
			p := &paneData{owners: map[string]map[string]bool{}}
			addOwners(p.owners, tc.pane...)
			m.panes[roomRef{0, "v"}] = p
		}
		want := "apron-tui"
		if tc.want != "" {
			want += " · 🔒 " + tc.want
		}
		if got := m.bannerTitle(0, "v"); got != want {
			t.Errorf("%s: %q, want %q", tc.name, got, want)
		}
	}
}

// C15 (B15): in ASCII mode, whose lock, mark and ellipsis are wider, a long
// ID keeps its mark too, and a member that does not fit is left out whole.
func TestBannerPeopleRoomASCII(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	m.servers, m.opts.ASCII = m.servers[:1], true
	long := client.Person{UserID: "77777777-7b1e-4c55-9d02-aa10ffee999;9"}
	for _, tc := range []struct {
		others []client.Person
		want   string
	}{
		{[]client.Person{long}, "77777777-7b1e-4c55-9d02-a... [~=]"},
		{[]client.Person{long, {UserID: "zed", Name: "Zed"}}, "77777777-7b1e-4c55-9d02-a... [~=]..."},
		{[]client.Person{{UserID: "ada", Name: "Ada"}, {UserID: "zed", Name: strings.Repeat("z", 33)}}, "Ada, ..."},
	} {
		feed(m, roomsPut(0, client.Room{ID: "v", Private: true, People: &client.People{Known: true, Others: tc.others}}))
		if got, want := m.bannerTitle(0, "v"), "apron-tui - [p] "+tc.want; got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// B11, B15: a thread under a room named after its people: the room's part
// gives way at a member's end too.
func TestBannerPeopleRoomThread(t *testing.T) {
	var now time.Time
	m := bannerShell(t, rex(), &now)
	m.servers = m.servers[:1]
	feed(m, roomsPut(0,
		client.Room{ID: "v", Private: true, People: &client.People{Known: true, Others: []client.Person{{UserID: "ada", Name: "Ada"}, {UserID: "b", Name: "Bartholomew"}}}},
		client.Room{ID: "t", Title: strings.Repeat("t", 30), Parent: "v", Private: true}))
	if got, want := m.bannerTitle(0, "t"), "apron-tui · 🔒 Ada, … › 🔒 "+strings.Repeat("t", 24)+"…"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// B15: naming a room after its people takes work in proportion to them, on
// the UI goroutine: the authors of its pane are walked once, not once for
// each member. Counted in allocations, which each author whose name holds one
// of the three characters costs at each walk; the walk is the same one for
// plain names, which cost none.
func TestBannerPeopleRoomWork(t *testing.T) {
	for _, name := range []string{"R&D ", "Ada "} {
		work := func(n int) float64 {
			var now time.Time
			m := bannerShell(t, rex(), &now)
			var ps []client.Person
			for i := range n {
				ps = append(ps, client.Person{UserID: "u_" + strconv.Itoa(i), Name: name + strconv.Itoa(i)})
			}
			feed(m, roomsPut(0, client.Room{ID: "v", Private: true, People: &client.People{Known: true, Others: ps}}))
			p := &paneData{owners: map[string]map[string]bool{}}
			addOwners(p.owners, ps...)
			m.panes[roomRef{0, "v"}] = p
			return testing.AllocsPerRun(3, func() { m.bannerTitle(0, "v") })
		}
		if one, two := work(200), work(400); two > 2.5*one {
			t.Errorf("%q: %.0f allocations for 200 members, %.0f for 400", name, one, two)
		}
	}
}

// C15 (B15): a room, a thread's part of its name or a server with nothing
// left goes with its separator.
func TestBannerNothingLeft(t *testing.T) {
	const pre = "apron-tui"
	for _, tc := range []struct{ title, private, public, thread, under string }{
		{";<&", pre, pre, pre + " · #ops", pre + " · plans"},
		// "#" and "@" alone are nothing too.
		{"<#&", pre + " · 🔒 #", pre, pre + " · #ops", pre + " · plans"},
		{"&@&", pre + " · 🔒 @", pre + " · #@", pre + " · #ops", pre + " · #@ › plans"},
	} {
		var now time.Time
		m := bannerShell(t, rex(), &now)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: tc.title}}},
			roomsPut(0, client.Room{ID: "v", Title: tc.title, Private: true}),
			roomsPut(0, client.Room{ID: "w", Title: tc.title}),
			roomsPut(0, client.Room{ID: "t", Title: tc.title, Parent: "o"}),
			roomsPut(0, client.Room{ID: "u", Title: "plans", Parent: "w"}), tea.BlurMsg{})
		for _, r := range []struct{ room, want string }{
			{"v", tc.private}, {"w", tc.public}, {"t", tc.thread}, {"u", tc.under}, {"o", pre + " · #ops"},
		} {
			if got, _ := bannerOf(t, m, mention(r.room)); got != r.want {
				t.Errorf("title %q, room %s: %q, want %q", tc.title, r.room, got, r.want)
			}
			now = now.Add(time.Minute)
		}
	}
}

// C16 (B15, S-L7, S-M11): hostile names leave no control, ;, < or & in a
// banner, what comes after them is there, and no message's text is.
func TestBannerHostile(t *testing.T) {
	var now time.Time
	o := rex()
	m := bannerShell(t, o, &now)
	bad := hostile.All + ";<&"
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: bad + "SRV"}}},
		roomsPut(0, client.Room{ID: "o", Title: bad + "ROOM"}), tea.BlurMsg{})
	title, body := bannerOf(t, m, wrote("o", client.WhyMention, "bob"+bad, bad+"WHO"))
	for _, s := range []string{title, body} {
		if strings.ContainsAny(s, notify.Reserved) || strings.ContainsFunc(s, unicode.IsControl) {
			t.Errorf("%q holds a control or a reserved character", s)
		}
		hostile.Check(t, "banner", s, nil)
	}
	if !strings.Contains(title, "ROOM") || !strings.Contains(title, "SRV") || !strings.Contains(body, "WHO") {
		t.Errorf("markers: %q %q", title, body)
	}
	// No message text: the room's newest message says "message c".
	now = now.Add(time.Minute)
	out := rawOf(feed(m, mention("g")))
	if strings.Contains(out, "message c") {
		t.Errorf("the message's text is in %q", out)
	}
}

// C17 (item 8, S-L7): a pause, dnd and a muted room, from the server's
// frames to what is written; a mention gets through a muted room.
func TestBannerSilenced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fs := fakeserver.StartMem(t)
		s, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
		if err != nil {
			t.Fatal(err)
		}
		m := NewShell([]Server{{Address: fs.URL, Session: s}}, rex())
		now := time.Now()
		m.now = func() time.Time { return now }
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := make(chan client.Event, 1000)
		go func() { _ = s.Run(ctx) }()
		go func() {
			for e := range s.Events() {
				events <- e
			}
		}()
		// written feeds what the session told, and returns the banners.
		written := func() string {
			synctest.Wait()
			var out string
			for {
				select {
				case e := <-events:
					out += rawOf(feed(m, serverMsg{0, e}))
					synctest.Wait()
				default:
					return out
				}
			}
		}
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
		c := fs.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","status"]}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"r","log_id":"1","title":"ops","latest_log_id":"100","history_log_id":"1"}]}`)
		h := c.Expect("history")
		c.Reply(h.ID, `{"messages":[],"more":false,"latest_log_id":"100","history_log_id":"1"}`)
		written()
		feed(m, tea.BlurMsg{})
		id := 200
		say := func(mentions bool) string {
			id++
			now = now.Add(time.Minute)
			extra := ""
			if mentions {
				extra = `,"mentions":["ada"]`
			}
			n := strconv.Itoa(id)
			c.Notify("message", `{"message_id":"`+n+`","log_id":"`+n+`","room_id":"r","from":{"user_id":"bob","name":"Bob"},"body":{"text":"secret"`+extra+`}}`)
			return written()
		}
		status := func(method, params string) { c.Notify(method, params); written() }
		want := "\x1b]777;notify;apron-tui · #ops;Bob mentioned you\a"
		if got := say(true); got != want {
			t.Fatalf("a mention: %q", got)
		}
		status("status", `{"mute":true}`)
		if got := say(true); got != "" {
			t.Errorf("paused: %q", got)
		}
		status("status", `{"mute":false}`)
		status("user", `{"you":{"user_id":"ada","status":"dnd"}}`)
		if got := say(true); got != "" {
			t.Errorf("dnd: %q", got)
		}
		status("user", `{"you":{"user_id":"ada","status":"online"}}`)
		status("status", `{"room_id":"r","mute":true}`)
		if got := say(false); got != "" {
			t.Errorf("a muted room: %q", got)
		}
		if got := say(true); got != want {
			t.Errorf("a mention in a muted room: %q", got)
		}
	})
}

// C19 (B16): the Preferences' row in each state, as drawn.
func TestBannerPrefsGolden(t *testing.T) {
	var b strings.Builder
	for _, tc := range []struct {
		name    string
		o       BannerOptions
		waiting bool
	}{
		{"none of the words", BannerOptions{}, false},
		{"osc777", BannerOptions{Forced: notify.OSC777}, false},
		{"osc9", BannerOptions{Desktop: true, Forced: notify.OSC9}, false},
		{"name known, 777", BannerOptions{Desktop: true, Env: notify.OSC777}, false},
		{"name known, 9", BannerOptions{Desktop: true, Env: notify.OSC9}, false},
		{"name known, 99", BannerOptions{Desktop: true, Env: notify.OSC99}, false},
		{"asked", BannerOptions{Desktop: true}, true},
		{"not known", BannerOptions{Desktop: true}, false},
	} {
		m := NewShell(oneServer(), Options{Banner: tc.o})
		m.banners.waiting = tc.waiting
		v, does := m.bannerRow()
		b.WriteString(tc.name + ": " + linePlain(v) + " (" + strconv.Itoa(int(v[0].st)) + ")\n  " + does + "\n")
	}
	// The row is after the status record's.
	m := NewShell(oneServer(), Options{Banner: rex().Banner})
	var rows []string
	for _, l := range m.prefsRows(72) {
		rows = append(rows, linePlain(l))
	}
	all := strings.Join(rows, "\n")
	from, to := strings.Index(all, "status record"), strings.Index(all, "title_unread")
	if from < 0 || to < from {
		t.Fatalf("rows:\n%s", all)
	}
	b.WriteString(all[from:to])
	golden.RequireEqual(t, []byte(b.String()))
}

// C22 (B18): "osc9" and "osc777" say nothing at the start.
func TestBannerNoStartLine(t *testing.T) {
	var now time.Time
	m := bannerShell(t, Options{Banner: BannerOptions{Forced: notify.OSC9}}, &now)
	if s := plainScreen(m); strings.Contains(s, "notify") || strings.Contains(s, "osc") {
		t.Errorf("a line at the start:\n%s", s)
	}
}
