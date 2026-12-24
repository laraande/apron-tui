package ui

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// fix-already-listed-long-title: the `already listed` notice keeps the
// listed server's host, the part that tells two servers apart (N78), at
// each width: the title gives way first, and only a host that does not fit
// alone is cut, from the left.
func TestN78_AlreadyListedKeepsTheHost(t *testing.T) {
	const tail = " is already listed"
	long := "chat.example.com." + strings.Repeat("a", 60) + ".attacker.net"
	for _, tc := range []struct {
		name, title, host, path string
		w                       int
		want                    string
	}{
		{"64-cell title", strings.Repeat("T", 64), "home.example", "/", 80, strings.Repeat("T", 37) + "… (home.example)" + tail},
		{"40-cell title", strings.Repeat("T", 40), "home.example", "/", 60, strings.Repeat("T", 17) + "… (home.example)" + tail},
		{"no room for a title", "Home Lab", "home.example", "/", 44, "home.example" + tail},
		{"long host", "Home Lab", long, "/", 80, "…" + long[len(long)-52:] + tail},
		{"long host, phone", "Home Lab", long, "/", 44, "…" + long[len(long)-16:] + tail},
		{"untitled, long host", "", long, "/", 80, "…" + long[len(long)-52:] + tail},
		{"untitled, long path", "", "home.example", "/" + strings.Repeat("p", 60), 80, "home.example" + tail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, fa := addShell(t, SignInOutcome{User: ada()})
			i := slices.IndexFunc(m.servers, func(s server) bool { return s.addr == "wss://home.example/" })
			if i < 0 {
				t.Fatal("no home.example server")
			}
			m.servers[i].title, m.servers[i].addr = tc.title, "wss://"+tc.host+tc.path
			addLineCmd(m, "/add-server wss://"+tc.host+tc.path)
			if len(fa.runs) != 0 || m.notice == nil {
				t.Fatalf("sign-ins %d, notice %v: want the notice", len(fa.runs), m.notice)
			}
			want := " INSERT  " + tc.want
			if got := strings.TrimRight(bar(m, tc.w), " "); got != want {
				t.Errorf("%d columns: status bar\n %q, want\n %q", tc.w, got, want)
			}
		})
	}
}

// alreadyListed is a shell just after /add-server named a server listed with
// title at addr, which is on home.example's row.
func alreadyListed(t *testing.T, title, addr string) (*Shell, int) {
	t.Helper()
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	i := slices.IndexFunc(m.servers, func(s server) bool { return s.addr == "wss://home.example/" })
	if i < 0 {
		t.Fatal("no home.example server")
	}
	m.servers[i].title, m.servers[i].addr = title, addr
	addLineCmd(m, "/add-server "+addr)
	if len(fa.runs) != 0 || m.notice == nil {
		t.Fatalf("sign-ins %d, notice %v: want the notice", len(fa.runs), m.notice)
	}
	return m, i
}

// noticeAt is the status bar's notice at w columns: the bar after its
// badge, up to two spaces (a key hint).
func noticeAt(m *Shell, w int) string {
	got, _, _ := strings.Cut(strings.TrimPrefix(bar(m, w), " INSERT  "), "  ")
	return strings.TrimRight(got, " ")
}

// fix-already-listed-long-title (F1–F5): each edge of the room, which is
// the bar's width less the badge and one cell (9 cells).
func TestN78_AlreadyListedEdges(t *testing.T) {
	const tail = " is already listed"
	title := strings.Repeat("T", 20)
	const home = "wss://home.example/"
	const chat = "wss://home.example/chat"
	const nas = "wss://nas/ws" // a host of fewer cells than minHost
	for _, tc := range []struct {
		name, title, addr string
		w                 int
		want              string
	}{
		{"whole", title, home, 62, title + " (home.example)" + tail},
		{"one cell less", title, home, 61, strings.Repeat("T", 18) + "… (home.example)" + tail},
		{"8 cells of title", title, home, 50, strings.Repeat("T", 7) + "… (home.example)" + tail},
		{"7 cells of title", title, home, 49, "home.example" + tail},
		{"short title whole in 3 cells", "Lab", home, 45, "Lab (home.example)" + tail},
		{"host whole", "Home Lab", home, 39, "home.example" + tail},
		{"host one cell less", "Home Lab", home, 38, "…me.example" + tail},
		{"8 cells of host", "Home Lab", home, 35, "…example" + tail},
		{"words cut", "Home Lab", home, 34, "…example is already list…"},
		{"untitled path whole", "", chat, 44, "home.example/chat" + tail},
		{"untitled path left out", "", chat, 43, "home.example" + tail},
		{"short host, untitled, path whole", "", nas, 33, "nas/ws" + tail},
		{"short host, untitled, path left out", "", nas, 32, "nas" + tail},
		{"short host, untitled, 4 cells", "", nas, 31, "nas" + tail},
		{"short host, untitled, words cut", "", nas, 29, "nas is already list…"},
		{"short host, titled, whole", "TV", nas, 35, "TV (nas)" + tail},
		{"short host, titled, title left out", "TV", nas, 34, "nas" + tail},
		{"short host, titled, 4 cells", "TV", nas, 31, "nas" + tail},
		{"wide title", strings.Repeat("漢", 20), home, 61, strings.Repeat("漢", 9) + "… (home.example)" + tail},
		{"wide title, odd room", strings.Repeat("漢", 20), home, 60, strings.Repeat("漢", 8) + "… (home.example)" + tail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := alreadyListed(t, tc.title, tc.addr)
			if got := noticeAt(m, tc.w); got != tc.want {
				t.Errorf("%d columns: %q, want %q", tc.w, got, tc.want)
			}
		})
	}
}

// fix-already-listed-long-title (F6): one notice is fitted at each draw,
// and names the server as it was when it was said.
func TestN78_AlreadyListedFittedAtEachDraw(t *testing.T) {
	m, i := alreadyListed(t, "Home Lab", "wss://home.example/")
	const whole = "Home Lab (home.example) is already listed"
	const narrow = "home.example is already listed"
	for _, tc := range []struct {
		w    int
		want string
	}{{100, whole}, {44, narrow}, {100, whole}} {
		if got := noticeAt(m, tc.w); got != tc.want {
			t.Errorf("%d columns: %q, want %q", tc.w, got, tc.want)
		}
	}
	m.servers[i].title, m.servers[i].addr = "Other", "wss://other.example/"
	for w, want := range map[int]string{100: whole, 44: narrow} {
		if got := noticeAt(m, w); got != want {
			t.Errorf("changed server, %d columns: %q, want %q", w, got, want)
		}
	}
	// A pause takes some of the room, and gives it back.
	at := func() string {
		got := strings.TrimRight(bar(m, 70), " ")
		got, _, _ = strings.Cut(strings.TrimPrefix(got, " INSERT  "), "  ")
		return got
	}
	if got := at(); got != whole {
		t.Fatalf("no pause: %q", got)
	}
	pauseShell(m)
	if got := at(); !strings.HasPrefix(got, narrow+" · paused") {
		t.Errorf("paused: %q, want %q and the pause", got, narrow)
	}
	m.servers[0].quiet = client.Quiet{}
	if got := at(); got != whole {
		t.Errorf("pause ended: %q", got)
	}
}

// fix-already-listed-long-title (F7): a hostile title and address reach
// the bar only through sanitize, at each width, and never the query.
func TestN78_AlreadyListedHostileAtEachWidth(t *testing.T) {
	for _, tc := range []struct{ title, addr string }{
		{"Lab\x1b[31m\u202e" + strings.Repeat("漢\u2066", 40), "wss://ho\x1b]0;x\x07st\u202e.example/?token=secret"},
		{"\x1b]52;c;x\x07" + strings.Repeat("T\u009b", 70), "wss://home\u0085\u2066.example:8443/\x9b31m?token=secret"},
		{"", "\x1b[2J\u202dhome.example" + strings.Repeat("漢", 60) + "?token=secret"},
		{"\x1b\u202e", "wss://home.example/" + strings.Repeat("p\u200b", 60) + "?token=secret"},
	} {
		m, _, _ := addShell(t, SignInOutcome{User: ada()})
		m.sayListed(tc.title, tc.addr)
		for w := 10; w <= 160; w++ {
			b := bar(m, w)
			if j := strings.IndexFunc(b, unsafeRune); j >= 0 || strings.Contains(b, "secret") {
				t.Fatalf("%q at %d: %q", tc.addr, w, b)
			}
			if n := sanitize.StringWidth(b); n != w {
				t.Fatalf("%q at %d: %d cells: %q", tc.addr, w, n, b)
			}
		}
	}
}

// fix-already-listed-long-title (F2–F5): over random names, addresses and
// widths the name fits its cells, and the notice its room, with the whole
// host where that fits beside the words; where the host does not, the
// notice is at most the words and minHost cells of it.
func TestN78_AlreadyListedWidthProperty(t *testing.T) {
	const words = " is already listed"
	r := rand.New(rand.NewPCG(1, 2))
	parts := []string{"a", "b", ".", "/", " ", "漢", "é", "e\u0301", "👨‍👩‍👧", "🇫🇮", "\x1b[31m", "\u202e", "\u200b", "?q=1", "%", ":8443"}
	text := func() string {
		var b strings.Builder
		for range r.IntN([]int{6, 90}[r.IntN(2)]) { // short names too
			b.WriteString(parts[r.IntN(len(parts))])
		}
		return b.String()
	}
	for range 5000 {
		s := server{title: text(), addr: "wss://" + text()}
		cells := 1 + r.IntN([]int{40, 200}[r.IntN(2)])
		if got := s.nameWithHost(cells); got.Width() > cells {
			t.Fatalf("%q %q: %d cells in %d: %q", s.title, s.addr, got.Width(), cells, got.String())
		}
		host := cutLeft(s.host(), maxHost)
		most := max(cells, len(words)+min(host.Width(), minHost))
		got := s.listedNotice(cells)
		if got.Width() > most {
			t.Fatalf("%q %q: notice %d cells in %d: %q", s.title, s.addr, got.Width(), cells, got.String())
		}
		if host.Width()+len(words) <= cells && !strings.Contains(got.String(), host.String()) {
			t.Fatalf("%q %q: notice in %d without the whole host: %q", s.title, s.addr, cells, got.String())
		}
	}
}

// fix-already-listed-long-title (F8): another notice is still cut from its
// end; who types does not show beside a narrowed notice; a narrowed notice
// does not show beside a question, which shows it whole or not at all.
func TestN78_AlreadyListedChangesNothingElse(t *testing.T) {
	m, _ := alreadyListed(t, "Home Lab", "wss://home.example/")
	m.say("abcdefghij "+strings.Repeat("k", 60), stPlain)
	if got, want := noticeAt(m, 40), "abcdefghij "+strings.Repeat("k", 19)+"…"; got != want {
		t.Errorf("another notice: %q, want %q", got, want)
	}

	m = typingShell(Options{}, 140, 20)
	m.sayListed("Home Lab", "wss://home.example/")
	typingNow(m, tAda)
	if got := barText(m, 140); !strings.Contains(got, "typing") {
		t.Fatalf("whole notice: no typing in %q", got)
	}
	if got := barText(m, 49); !strings.Contains(got, "home.example is already listed") || strings.Contains(got, "typing") {
		t.Errorf("narrowed notice: %q", got)
	}
	m.ask(&confirmState{question: "send? y/N", short: "send?"})
	if got := barText(m, 100); !strings.Contains(got, "Home Lab (home.example) is already listed") {
		t.Errorf("question, room for the notice: %q", got)
	}
	if got := barText(m, 44); strings.Contains(got, "listed") || strings.Contains(got, "home.example") {
		t.Errorf("question, no room: %q", got)
	}
}

// fix-already-listed-long-title (F2, F3): the screen on a narrow terminal.
func TestAddServerListedNarrowGolden(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		w           int
	}{
		{"long-title", strings.Repeat("T", 64), 80},
		{"phone", "Home Lab", 44},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(Options{}, tc.w, 12)
			withAccounts(m, SignInOutcome{})
			i := slices.IndexFunc(m.servers, func(s server) bool { return s.addr == "wss://home.example/" })
			m.servers[i].title = tc.title
			addLineCmd(m, "/add-server home.example")
			settled(m)
			checkGrid(t, m, tc.w, 12)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// With RUNEWIDTH_EASTASIAN set, the … before a cut host is 2 cells: the cut
// must leave room for it, or the bar cuts the notice's words, and a short
// host loses its start. The variable is read at start-up, so this and the
// property test run in a child.
func TestHostCutWithEastAsianWidth(t *testing.T) {
	if os.Getenv("APRON_TEST_EASTASIAN_CHILD") == "1" {
		if w := sanitize.StringWidth("…"); w != 2 {
			t.Fatalf("… is %d cells, want 2", w)
		}
		for cells, want := range []string{"", "", "…", "…t", "…et", "…net"} {
			if got := cutLeft("chat.attacker.net", cells); got.String() != want || got.Width() > cells {
				t.Errorf("cutLeft in %d: %q, %d cells, want %q", cells, got.String(), got.Width(), want)
			}
		}
		long := "wss://chat.example.com." + strings.Repeat("a", 60) + ".attacker.net/"
		m, _ := alreadyListed(t, "Home Lab", long)
		if got := noticeAt(m, 80); !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "a.attacker.net is already listed") {
			t.Errorf("long host at 80 columns: %q", got)
		}
		m, _ = alreadyListed(t, "", "wss://nas/ws")
		if got := noticeAt(m, 29); !strings.HasPrefix(got, "nas is already ") {
			t.Errorf("short host at 29 columns: %q", got)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^(TestHostCutWithEastAsianWidth|TestN78_AlreadyListedWidthProperty)$", "-test.v")
	cmd.Env = append(os.Environ(), "APRON_TEST_EASTASIAN_CHILD=1", "RUNEWIDTH_EASTASIAN=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("with RUNEWIDTH_EASTASIAN=1: %v\n%s", err, out)
	}
}
