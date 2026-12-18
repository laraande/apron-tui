package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// capsFrame is a server frame with the capabilities caps.
func capsFrame(caps ...string) serverMsg {
	return serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Apron: 11, Capabilities: caps}}}
}

// connectWith is one connection's events up to live, its server frame
// with the capabilities caps.
func connectWith(caps ...string) []tea.Msg {
	return []tea.Msg{st(client.Connecting), st(client.AwaitServer), capsFrame(caps...),
		st(client.SigningIn), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}, Previous: "alice"}}, st(client.Live)}
}

// logStyle is the style of the entry of server 0's log with text, and
// whether there is one.
func logStyle(m *Shell, text string) (style, bool) {
	for _, e := range m.servers[0].log.entries {
		if e.text.String() == text {
			return e.st, true
		}
	}
	return 0, false
}

// C10 (slice M2.4e3, B6): a set compared at going live, or by a frame
// while live, that differs from the last compared one logs what was added
// and removed, sorted, in the warning color: after the frame's `server:`
// line and its warning while live, before `live` when going live, also
// after a reconnect.
func TestServerLogCapabilitiesChanged(t *testing.T) {
	m, now := logShell()
	feed(m, connectWith("rooms", "history")...)
	// While live: one added, both added and removed, one removed; the
	// frame's version warning first.
	feed(m, capsFrame("rooms", "history", "status"))
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Apron: 12, Capabilities: []string{"status", "uploads", "rooms", "agents"}}, OtherVersion: true}})
	feed(m, capsFrame("status", "uploads", "agents"))
	// After a reconnect.
	*now = now.Add(2 * time.Second)
	feed(m, backoffWhy(reasonReset, 0))
	feed(m, connectWith("status", "uploads", "agents", "history")...)
	want := []string{
		"09:50:00  connecting",
		"09:50:00  server: Example Chat, apron 11",
		"09:50:00  signed in as @alice",
		"09:50:00  live",
		"09:50:00  server: Example Chat, apron 11",
		"09:50:00  capabilities: added status",
		"09:50:00  server: Example Chat, apron 12",
		"09:50:00  warning: Example Chat speaks Apron v12; some features may not work",
		"09:50:00  capabilities: added agents, uploads; removed history",
		"09:50:00  server: Example Chat, apron 11",
		"09:50:00  capabilities: removed rooms",
		"09:50:02  " + reasonReset,
		"09:50:02  next try now",
		"09:50:02  connecting",
		"09:50:02  server: Example Chat, apron 11",
		"09:50:02  signed in as @alice",
		"09:50:02  capabilities: added history",
		"09:50:02  live · reconnected after 0s",
	}
	if got := logTexts(m, 0); !slices.Equal(got, want) {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, text := range []string{"capabilities: added status", "capabilities: added agents, uploads; removed history", "capabilities: removed rooms", "capabilities: added history"} {
		if got, ok := logStyle(m, text); !ok || got != stWarn {
			t.Errorf("%q: style %d (%t), want the warning color", text, got, ok)
		}
	}
}

// N19: (C11, slice M2.4e3, B6) the run's first compared set and a set
// that is the same log no capability line; nor does a frame before the
// connection is live. aprond without guests sends a reduced frame before
// sign-in and the whole one after the auth result, during the room
// listing (spec 3.2.2), so each connection goes SigningIn, SignedIn,
// Listing, the whole frame, RoomsListed, Live. A re-list's live is not
// going live.
func TestN19_CapabilitiesNotComparedBeforeLive(t *testing.T) {
	m, _ := logShell()
	connect := func() {
		feed(m, st(client.Connecting), st(client.AwaitServer), capsFrame("auth"),
			st(client.SigningIn), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}}},
			st(client.Listing), capsFrame("rooms", "history", "auth"),
			serverMsg{0, client.RoomsListed{}}, st(client.Live))
	}
	connect()
	feed(m, capsFrame("history", "rooms", "auth", "rooms"))                          // the same set, a duplicate
	feed(m, st(client.Listing), serverMsg{0, client.RoomsListed{}}, st(client.Live)) // a re-list
	feed(m, backoffWhy(reasonReset, 0))
	connect()
	for _, l := range logTexts(m, 0) {
		if strings.Contains(l, "capabilities") {
			t.Errorf("logged: %q", l)
		}
	}
	// A frame that changes the set before live and one that changes it
	// back before live: compared at live only, so nothing.
	feed(m, backoffWhy(reasonReset, 0), st(client.Connecting), capsFrame("auth"), st(client.SigningIn),
		capsFrame("rooms", "history", "auth"), st(client.Live))
	if got := logTexts(m, 0); strings.Contains(strings.Join(got, "\n"), "capabilities") {
		t.Errorf("logged:\n%s", strings.Join(got, "\n"))
	}
}

// N19: (the M2.4e3 pr-ready spec review, S1; a known limit, the user
// 2026-12-13) a server without `rooms` goes live at the auth result
// (spec 3.2.2), so when its frame before sign-in is reduced, the whole
// one comes while live: the first connection logs `added`, and each
// reconnect `removed` when it goes live and `added` again after.
// aprond's reduced frame keeps `rooms`, so it does not do this. The bug
// that a fix would close: docs/BACKLOG.md "The capability log line flaps
// on a server without `rooms`".
func TestN19_RoomlessReducedFrameLogsEachConnection(t *testing.T) {
	m, _ := logShell()
	connect := func() {
		feed(m, st(client.Connecting), st(client.AwaitServer), capsFrame("auth"),
			st(client.SigningIn), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}}},
			st(client.Live), capsFrame("auth", "typing"))
	}
	connect()
	feed(m, backoffWhy(reasonReset, 0))
	connect()
	var got []string
	for _, l := range logTexts(m, 0) {
		if _, text, ok := strings.Cut(l, "  "); ok && strings.HasPrefix(text, "capabilities") {
			got = append(got, text)
		}
	}
	want := []string{"capabilities: added typing", "capabilities: removed typing", "capabilities: added typing"}
	if !slices.Equal(got, want) {
		t.Errorf("capability lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// C10 (slice M2.4e3, B6; the M2.4e3 code review, C5): sets are compared
// as the frames give them, so two names that sanitize.Ident shows alike,
// cut at its width or differing only in an invisible character, are a
// change; each list is shown through sanitize.Ident.
func TestServerLogCapabilitiesComparedRaw(t *testing.T) {
	long := "x-" + strings.Repeat("a", 70)
	m, _ := logShell()
	feed(m, connectWith(long+"-v1", "rooms")...)
	feed(m, capsFrame(long+"-v2", "rooms"))
	feed(m, capsFrame(long+"-v2", "ro\u200boms"))
	shown := sanitize.Ident(long).String()
	want := []string{"capabilities: added " + shown + "; removed " + shown, "capabilities: added rooms; removed rooms"}
	var got []string
	for _, l := range logTexts(m, 0) {
		if _, text, ok := strings.Cut(l, "  "); ok && strings.HasPrefix(text, "capabilities") {
			got = append(got, text)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("capability lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// C12 (slice M2.4e3, B7): a tokenless guest's sign-in as another user_id
// logs `new guest identity:` in the plain color right after `signed in
// as`; a guest with a token, a first sign-in and the same id log none,
// and `identity changed:` is as e1 built it.
func TestServerLogNewGuestIdentity(t *testing.T) {
	m, _ := logShell()
	signIn := func(id, prev string, guest, token bool) serverMsg {
		return serverMsg{0, client.SignedIn{You: proto.User{UserID: id}, Previous: prev, NewIdentity: guest, TokenIssued: token, Scheme: "guest"}}
	}
	feed(m,
		signIn("guest-1", "", true, false),        // first
		signIn("guest-2", "guest-1", true, false), // new identity
		signIn("guest-2", "guest-2", true, false), // the same id
		signIn("guest-3", "guest-2", true, true),  // with a token
		signIn("bob", "guest-3", false, false),    // another account
	)
	want := []string{
		"09:50:00  signed in as @guest-1",
		"09:50:00  signed in as @guest-2",
		"09:50:00  new guest identity: @guest-2 (was @guest-1)",
		"09:50:00  signed in as @guest-2",
		"09:50:00  signed in as @guest-3",
		"09:50:00  signed in as @bob",
		"09:50:00  identity changed: now @bob (was @guest-3)",
	}
	if got := logTexts(m, 0); !slices.Equal(got, want) {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, ok := logStyle(m, "new guest identity: @guest-2 (was @guest-1)"); !ok || got != stPlain {
		t.Errorf("style %d (%t), want plain", got, ok)
	}
	// A user_id with nothing visible shows as `?`.
	feed(m, signIn("\u200b", "guest-2", true, false))
	if got := logTexts(m, 0); got[len(got)-1] != "09:50:00  new guest identity: @? (was @guest-2)" {
		t.Errorf("invisible: %q", got[len(got)-1])
	}
}

// C10 (slice M2.4e3, B6; the M2.4e3 pr-ready code review): a long change
// is cut on purpose, each list with the names that fit and `and N more`,
// never with the line's own `…` cut, and the names listed and counted add
// up to the change.
func TestServerLogCapabilitiesLongChange(t *testing.T) {
	m, _ := logShell()
	feed(m, connectWith("rooms")...)
	var many []string
	for i := range 60 {
		many = append(many, fmt.Sprintf("ext:capability-%03d", i))
	}
	feed(m, capsFrame(many...))
	var line string
	for _, l := range logTexts(m, 0) {
		if _, text, ok := strings.Cut(l, "  "); ok && strings.HasPrefix(text, "capabilities") {
			line = text
		}
	}
	added, removed, ok := strings.Cut(strings.TrimPrefix(line, "capabilities: added "), "; removed ")
	if !ok || removed != "rooms" || strings.Contains(line, "…") {
		t.Fatalf("line: %q", line)
	}
	listed, more, ok := strings.Cut(added, " and ")
	var n int
	if _, err := fmt.Sscanf(more, "%d more", &n); !ok || err != nil {
		t.Fatalf("added: %q, want names and `and N more`", added)
	}
	names := strings.Split(listed, ", ")
	if len(names)+n != len(many) || !slices.Equal(names, many[:len(names)]) {
		t.Errorf("listed %d and %d more, want %d in all: %q", len(names), n, len(many), added)
	}
	if w := sanitize.StringWidth(line); w > sanitize.MaxLineWidth {
		t.Errorf("line %d cells wide", w)
	}
}

// C10 (the M2.4e3 pr-ready re-check): with both lists past their share,
// each with its count, the line still fits in sanitize.MaxLineWidth, so
// neither count is cut.
func TestServerLogCapabilitiesBothListsLong(t *testing.T) {
	m, _ := logShell()
	// Names of 21 cells: ten fill 228 of a list's 230, and a four-digit
	// count after each list took the line past 512 before the fix.
	name := func(p string, i int) string { return fmt.Sprintf("%s-%04d-%s", p, i, strings.Repeat("x", 14)) }
	var old, now []string
	for i := range 1100 {
		old, now = append(old, name("o", i)), append(now, name("n", i))
	}
	feed(m, connectWith(old...)...)
	feed(m, capsFrame(now...))
	var line string
	for _, l := range logTexts(m, 0) {
		if _, text, ok := strings.Cut(l, "  "); ok && strings.HasPrefix(text, "capabilities") {
			line = text
		}
	}
	if w := sanitize.StringWidth(line); w > sanitize.MaxLineWidth || strings.Contains(line, "…") || !strings.HasSuffix(line, " more") || strings.Count(line, " more") != 2 {
		t.Errorf("line (%d cells): %q", w, line)
	}
}
