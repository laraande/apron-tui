package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// N92's target in the pane (docs/DESIGN.md §4.6; slice M2.4c B7, B10).

// longRoom is room g, tracked and covered, with n messages a minute apart
// from 08:00, alternating authors so each draws a header; and its store.
func longRoom(n int) (*store.Store, []rec) {
	st := store.New(store.Config{History: true, Limits: store.Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}})
	var recs []rec
	for i := range n {
		from := []string{"alice", "bob"}[i%2]
		recs = append(recs, rec{id: at(0, 8, 0) + int64(i)*60000, from: from, name: from, text: fmt.Sprintf("message %d", i)})
	}
	st.SetTracked("g", true)
	st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(recs[n-1].id))
	for _, r := range recs {
		st.ApplyMessage([]byte(r.json()))
	}
	return st, recs
}

// C14, B7: storeView's hi is the message_id of the last message whose
// first row lies within two pane heights below the view, and the shell
// tells its session (Scrolled).
func TestStoreViewHi(t *testing.T) {
	st, _ := longRoom(120)
	m := statesShell(Options{}, 80, 20, roomViewOf(st, "g", "ada"))
	keys(m, "esc", "g")
	for range 10 {
		keys(m, "j")
	}
	keep, hi, bottom := m.storeView()
	if bottom || hi == 0 || hi <= keep {
		t.Fatalf("keep %d hi %d bottom %v", keep, hi, bottom)
	}
	_, n := m.paneSize()
	c := m.viewLayout(m.paneSize())
	limit := m.paneTop(c, n) + 3*n - 1
	items := m.items()
	for k, it := range items {
		if !it.message() {
			continue
		}
		f := c.first[k]
		switch {
		case it.key.id == hi && (f < 0 || f > limit):
			t.Errorf("hi %d starts at row %d, past %d", hi, f, limit)
		case it.key.id > hi && f >= 0 && f <= limit:
			t.Errorf("message %d starts at row %d, within %d, past hi %d", it.key.id, f, limit, hi)
		}
	}
	if s := m.servers[0]; s.hi != hi || s.keep != keep || !s.up {
		t.Errorf("told the session keep %d hi %d up %v, want %d %d", s.keep, s.hi, s.up, keep, hi)
	}
	keys(m, "G")
	if s := m.servers[0]; s.hi != 0 || s.up {
		t.Errorf("at the bottom: hi %d up %v", s.hi, s.up)
	}
}

// middleShell shows longRoom scrolled back in selection mode, then the
// store's middle trim at the pane's keep and hi.
func middleShell(t *testing.T) (*Shell, *store.Store, client.RoomView) {
	t.Helper()
	st, _ := longRoom(120)
	m := statesShell(Options{}, 80, 20, roomViewOf(st, "g", "ada"))
	keys(m, "esc", "g")
	for range 10 {
		keys(m, "j")
	}
	keep, hi, bottom := m.storeView()
	st.SetView("g", keep, hi, bottom)
	if rep := st.Evict(); len(rep.Trimmed) != 1 || rep.ViewLimited {
		t.Fatalf("no middle trim: %+v", rep)
	}
	return m, st, roomViewOf(st, "g", "ada")
}

// C18, B10: after a middle trim the pane keeps its rows on screen, its
// selection and its top line; the gap row below reads `not loaded: … ·
// Enter to load`, and loads from above when scrolled down to.
func TestN92_PaneStaysAfterMiddleTrim(t *testing.T) {
	m, _, v := middleShell(t)
	before, sel := plainScreen(m), m.pv.sel
	gaps := 0
	for _, r := range v.Rows {
		if r.Kind == store.RowGap {
			gaps++
		}
	}
	if gaps != 1 {
		t.Fatalf("%d gap rows", gaps)
	}
	asks := recordAsks(m)
	feed(m, serverMsg{0, v})
	if after := plainScreen(m); after != before || m.pv.sel != sel {
		t.Errorf("the pane moved:\n%s\nbefore:\n%s", after, before)
	}
	for range 60 {
		if selKind(m) == store.RowGap {
			break
		}
		keys(m, "j")
	}
	if selKind(m) != store.RowGap {
		t.Fatal("j never reached the gap row")
	}
	if got, s := rowText(m, "not loaded"), plainScreen(m); !strings.HasPrefix(got, "··· not loaded: ") || !strings.Contains(s, "Enter to load ···") {
		t.Errorf("gap row %q:\n%s", got, s)
	}
	if len(*asks) == 0 || (*asks)[len(*asks)-1].side != client.FromAbove {
		t.Errorf("asks %+v, want the gap from above", *asks)
	}
}

// recordAsks records the pages m asks for.
func recordAsks(m *Shell) *[]loadAsk {
	var asks []loadAsk
	m.loadPage = func(i int, a loadAsk) { asks = append(asks, a) }
	return &asks
}

// C19, B10, N120: the middle trim's gap holds R when it lies after the
// message at R and before the newest, and not when R is past it.
func TestN120_MiddleTrimGapHolds(t *testing.T) {
	_, _, v := middleShell(t)
	var gap client.ViewRow
	var after store.LogID // the first message after the gap
	var newest store.LogID
	for i, r := range v.Rows {
		if r.Kind == store.RowGap {
			gap = r
			after = v.Rows[i+1].Msg.ID
		}
		if r.Kind == store.RowMessage {
			newest = r.Msg.ID
		}
	}
	m := heldShell(80, 40, v, gap.From-1, 9)
	assertHeld(t, m, gap.From-1, 9)
	m = heldShell(80, 40, v, after, 3)
	assertRead(t, m, newest)
}
