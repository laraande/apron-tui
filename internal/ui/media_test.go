package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Previews from the addresses a server lists for its media (slice M3.12d,
// docs/briefs/M3.12d.md). The session's list is a fake: listed says whether
// it names mediaOrigin, and frame tells the shell of a server frame.

const mediaOrigin = "https://media.example/files/"

type media struct {
	m      *Shell
	f      *fetcher
	listed bool
}

// mediaShell is picShell whose session lists mediaOrigin, after a first
// frame.
func mediaShell(w, h int, recs ...rec) *media {
	m, f := picShell(Options{}, w, h)
	x := &media{m: m, f: f, listed: true}
	m.hasPreview = func(_ int, url string) bool {
		return strings.HasPrefix(url, picOrigin) || x.listed && strings.HasPrefix(url, mediaOrigin)
	}
	m.fetchPreview = func(i int, ctx context.Context, url string) func() (client.Preview, error) {
		if !m.hasPreview(i, url) {
			return func() (client.Preview, error) { return client.Preview{}, client.ErrNoPreview }
		}
		f.asks = append(f.asks, picAsk{i, url, ctx})
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	x.frame(true)
	if len(recs) > 0 {
		feed(m, serverMsg{0, viewOf(recs...)})
	}
	return x
}

func mediaFrameEvent() serverMsg {
	return serverMsg{0, client.ServerChanged{Server: proto.Server{
		Apron: 11, Title: "Example Chat", Capabilities: []string{"rooms", "history", "ext:media"},
	}}}
}

// frame changes the session's list, then the shell hears of the frame.
func (x *media) frame(listed bool) {
	x.listed = listed
	feed(x.m, mediaFrameEvent())
}

// far is a file kept at the media address, near one at the server's own.
func far(name string) map[string]any {
	return upl(name, mediaOrigin+name, og(map[string]any{"image": map[string]any{"url": mediaOrigin + name}}))
}

func near(name string) map[string]any { return pics(name)[0] }

// stateAt is stateOf for the preview of the far file called name.
func stateAt(m *Shell, name string) string {
	for k, o := range m.previews {
		if o.url != mediaOrigin+name {
			continue
		}
		asking := m.previewAsks[k.ref.srv] != nil && m.previewAsks[k.ref.srv].key == k
		_, held := m.pictures.Get(k)
		switch {
		case o.failed != "":
			return "failed"
		case asking:
			return "asked"
		case o.got && held:
			return "drawn"
		case o.got:
			return "dropped"
		}
		return "waits"
	}
	return "closed"
}

// mediaStates bring the far file "a" of a message with the near file "o"
// before it, on the selected row, to each state of the brief's table.
var mediaStates = map[string]func(t *testing.T, m *Shell){
	"closed": func(*testing.T, *Shell) {},
	"waits":  func(_ *testing.T, m *Shell) { keys(m, "p") },
	"asked": func(t *testing.T, m *Shell) {
		keys(m, "p")
		picAnswer(t, m, pictureSize)
	},
	"drawn": func(t *testing.T, m *Shell) {
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		picAnswer(t, m, pictureSize)
	},
	"dropped": func(t *testing.T, m *Shell) {
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		picAnswer(t, m, pictureSize)
		dropFar(m)
	},
	"dropped, asked": func(t *testing.T, m *Shell) {
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		picAnswer(t, m, pictureSize)
		dropFar(m)
		feed(m, tea.FocusMsg{})
	},
	"failed": func(t *testing.T, m *Shell) {
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		picFail(t, m, "no answer")
	},
}

func dropFar(m *Shell) {
	for k, o := range m.previews {
		if o.url == mediaOrigin+"a" {
			m.pictures.Drop(k)
		}
	}
}

// mediaPlaces put the message in view, in another room (by leaving it once
// the state is reached), and in a server's notice.
var mediaPlaces = []string{"in view", "another room", "a notice"}

func mediaPlace(t *testing.T, place string) *media {
	t.Helper()
	if place != "a notice" {
		x := mediaShell(100, 60, picRec(1, "one", near("o"), far("a")))
		keys(x.m, "up")
		return x
	}
	x := mediaShell(100, 60)
	n := privateNotice("look")
	ev := n.ev.(client.MessageApplied)
	for _, f := range []map[string]any{near("o"), far("a")} {
		raw, _ := json.Marshal(f)
		embeds, _ := ev.Message.Body.Embeds.Get()
		ev.Message.Body.Embeds = proto.Some(append(embeds, raw))
	}
	n.ev = ev
	feed(x.m, n)
	keys(x.m, "up")
	return x
}

func leave(m *Shell) {
	m.goTo(roomRef{0, "o"})
	v := viewOf()
	v.RoomID = "o"
	feed(m, serverMsg{0, v})
}

// C13: a frame that does not name the address, against each state and place.
// B7: a drawn one stays; a waiting, loading or failed one closes with no
// words; one dropped and not asked for closes when its turn comes. B8: the
// hint goes with the list.
func TestPreviewFrameDropsAddress(t *testing.T) {
	for _, place := range mediaPlaces {
		for state, reach := range mediaStates {
			t.Run(place+" "+state, func(t *testing.T) {
				x := mediaPlace(t, place)
				m := x.m
				reach(t, m)
				var asked context.Context
				if a := m.previewAsks[0]; a != nil && stateAt(m, "a") == "asked" {
					asked = x.f.asks[len(x.f.asks)-1].ctx
				}
				if place == "another room" {
					leave(m)
				}
				x.frame(false)
				stays := map[string]string{"drawn": "drawn", "dropped": "dropped"}[state]
				if state == "dropped" && place != "another room" {
					// In view its turn came with the frame's update, and the
					// session answers that there is no preview.
					if a := m.previewAsks[0]; a != nil {
						feed(m, previewMsg{srv: 0, n: a.n, err: client.ErrNoPreview})
						stays = ""
					}
				}
				want := "closed"
				if stays != "" {
					want = stays
				}
				if got := stateAt(m, "a"); got != want {
					t.Errorf("a is %s, want %s", got, want)
				}
				if (state == "asked" || state == "dropped, asked") && (asked == nil || asked.Err() == nil) {
					t.Error("the ask is not cancelled")
				}
				if place == "another room" {
					m.goTo(roomRef{0, "g"})
					feed(m, serverMsg{0, viewOf(picRec(1, "one", near("o"), far("a")))})
				}
				hasNot(t, "after", m, "no preview:", "▤ a  p: preview")
				has(t, "after", m, "▤ o")
				if stays == "drawn" {
					has(t, "after", m, "▤ a  p: close")
				}
				if want == "closed" {
					has(t, "after", m, "▤ a  o: link")
				}
			})
		}
	}
}

// B4, B7, B8: a server that stops sending ext:media lists nothing: the hint
// goes, and a loading preview closes with no words, its ask cancelled.
func TestPreviewFrameDropsCapability(t *testing.T) {
	for _, state := range []string{"closed", "asked"} {
		t.Run(state, func(t *testing.T) {
			x := mediaPlace(t, "in view")
			mediaStates[state](t, x.m)
			has(t, "before", x.m, "▤ a  p: ")
			x.listed = false
			ev := mediaFrameEvent()
			ev.ev = client.ServerChanged{Server: proto.Server{
				Apron: 11, Title: "Example Chat", Capabilities: []string{"rooms", "history"},
			}}
			feed(x.m, ev)
			if got := stateAt(x.m, "a"); got != "closed" {
				t.Errorf("a is %s", got)
			}
			if state == "asked" && x.f.asks[len(x.f.asks)-1].ctx.Err() == nil {
				t.Error("the ask is not cancelled")
			}
			has(t, "after", x.m, "▤ a  o: link")
			hasNot(t, "after", x.m, "▤ a  p:", "no preview:")
		})
	}
}

// C14: a frame that names the address changes nothing for an open preview,
// and a card already on screen gets its hint.
func TestPreviewFrameNamesAddress(t *testing.T) {
	for _, place := range mediaPlaces {
		for state, reach := range mediaStates {
			t.Run(place+" "+state, func(t *testing.T) {
				x := mediaPlace(t, place)
				m := x.m
				reach(t, m)
				if place == "another room" {
					leave(m)
				}
				before, n, screen := stateAt(m, "a"), len(x.f.asks), plainScreen(m)
				x.frame(true)
				// As today: a dropped one in view is asked for by any update.
				if before == "dropped" && place != "another room" {
					before, n = "asked", n+1
				}
				if got := stateAt(m, "a"); got != before || len(x.f.asks) != n {
					t.Errorf("a was %s, is %s; %d asks, were %d", before, got, len(x.f.asks), n)
				}
				if a := m.previewAsks[0]; a != nil && x.f.asks[len(x.f.asks)-1].ctx.Err() != nil {
					t.Error("the ask is cancelled")
				}
				if got := plainScreen(m); got != screen {
					t.Errorf("the screen changed:\n%s\n%s", screen, got)
				}
			})
		}
		t.Run(place+" hint", func(t *testing.T) {
			x := mediaPlace(t, place)
			x.frame(false)
			has(t, "unlisted", x.m, "▤ a  o: link")
			x.frame(true)
			has(t, "listed", x.m, "▤ a  p: preview")
		})
	}
}

// C15: a drawn preview kept after its address went.
func TestPreviewKeptAfterAddressWent(t *testing.T) {
	drawn := func(t *testing.T, x *media) {
		t.Helper()
		keys(x.m, "p")
		for x.m.previewAsks[0] != nil {
			picAnswer(t, x.m, pictureSize)
		}
		x.frame(false)
	}
	t.Run("p closes and frees it", func(t *testing.T) {
		x := mediaShell(100, 60, picRec(1, "one", far("a")))
		keys(x.m, "up")
		drawn(t, x)
		has(t, "kept", x.m, "▤ a  p: close")
		pSays(t, "kept", x.m, "p close")
		var k previewKey
		for k = range x.m.previews {
		}
		keys(x.m, "p")
		if _, ok := x.m.pictures.Get(k); ok || len(x.m.previews) != 0 {
			t.Error("not freed")
		}
		hasNot(t, "closed", x.m, "p: ")
		pSays(t, "closed", x.m, "")
		keys(x.m, "p")
		has(t, "again", x.m, "no preview in this message")
	})
	t.Run("the near file keeps its hint", func(t *testing.T) {
		x := mediaShell(100, 60, picRec(1, "one", far("a"), near("o")))
		keys(x.m, "up")
		drawn(t, x)
		has(t, "kept", x.m, "▤ a  p: close", "▤ o  p: close")
		keys(x.m, "p")
		has(t, "closed", x.m, "▤ a  o: link", "▤ o  p: preview")
	})
	t.Run("holds its place among the first ten", func(t *testing.T) {
		embeds := []map[string]any{far("a")}
		for i := range 11 {
			embeds = append(embeds, near(fmt.Sprintf("n%02d", i)))
		}
		x := mediaShell(100, 200, picRec(1, "x", embeds...))
		keys(x.m, "up")
		drawn(t, x)
		has(t, "kept", x.m, "▤ a  p: close", "▤ n09  o: link", "▤ n10  o: link")
		keys(x.m, "p")
		keys(x.m, "p")
		if len(x.m.previews) != 10 || stateOf(x.m, "n09") == "closed" || stateOf(x.m, "n10") != "closed" {
			t.Errorf("%d open, n09 %s, n10 %s", len(x.m.previews), stateOf(x.m, "n09"), stateOf(x.m, "n10"))
		}
	})
	t.Run("hidden by the fold", func(t *testing.T) {
		var embeds []map[string]any
		for i := range 39 {
			if i == 9 {
				embeds = append(embeds, upl("a", mediaOrigin+"a", og(map[string]any{
					"description": "about a", "image": map[string]any{"url": mediaOrigin + "a"}})))
			}
			embeds = append(embeds, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
		}
		x := mediaShell(100, 70, picRec(1, "", embeds...))
		keys(x.m, "up")
		drawn(t, x)
		has(t, "open", x.m, "▤ a  p: close")
		keys(x.m, "enter", "1")
		has(t, "folded", x.m, "more lines", "▤ a  p: preview")
		pSays(t, "folded", x.m, "p preview")
		keys(x.m, "p")
		hasNot(t, "unfolded", x.m, "more lines")
		has(t, "unfolded", x.m, "▤ a  p: close")
		if got := stateAt(x.m, "a"); got != "drawn" {
			t.Errorf("a is %s", got)
		}
	})
}

// C16: the orders of events in the brief's second table, and a drawn and an
// asked one through a dropped connection and a frame with the same list.
func TestPreviewMediaOrders(t *testing.T) {
	start := func(t *testing.T) *media {
		x := mediaShell(100, 60, picRec(1, "one", far("a")))
		keys(x.m, "up")
		return x
	}
	snapshot := func(x *media) {
		r := picRec(1, "edited", far("a"))
		r.log = r.id + 100
		feed(x.m, serverMsg{0, viewOf(r)})
	}
	want := func(t *testing.T, x *media, state string) {
		t.Helper()
		if got := stateAt(x.m, "a"); got != state {
			t.Errorf("a is %s, want %s:\n%s", got, state, plainScreen(x.m))
		}
	}
	t.Run("the list, p, the frame", func(t *testing.T) {
		x := start(t)
		x.listed = false
		keys(x.m, "p")
		if a := x.m.previewAsks[0]; a != nil {
			feed(x.m, previewMsg{srv: 0, n: a.n, err: client.ErrNoPreview})
		}
		want(t, x, "closed")
		feed(x.m, mediaFrameEvent())
		has(t, "after", x.m, "▤ a  o: link")
		hasNot(t, "after", x.m, "no preview:")
	})
	t.Run("the frame, then the picture", func(t *testing.T) {
		x := start(t)
		keys(x.m, "p")
		n := x.m.previewAsks[0].n
		x.frame(false)
		feed(x.m, previewMsg{srv: 0, n: n, p: client.Preview{Size: pictureSize}})
		want(t, x, "closed")
	})
	t.Run("the picture, the frame, the terminal's answer", func(t *testing.T) {
		x := start(t)
		x.m.cell = x.m.cell.Sub(x.m.cell) // not told yet
		keys(x.m, "p")
		picAnswer(t, x.m, pictureSize)
		x.frame(false)
		want(t, x, "drawn")
		feed(x.m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
		want(t, x, "drawn")
		if len(x.m.View().Images) != 1 {
			t.Errorf("not drawn:\n%s", plainScreen(x.m))
		}
	})
	t.Run("the frame, then a new snapshot", func(t *testing.T) {
		x := start(t)
		keys(x.m, "p")
		picAnswer(t, x.m, pictureSize)
		x.frame(false)
		snapshot(x)
		want(t, x, "drawn")
		has(t, "kept", x.m, "▤ a  p: close")
	})
	for _, state := range []string{"drawn", "waits", "asked", "failed"} {
		t.Run("a new snapshot before the frame is heard, "+state, func(t *testing.T) {
			x := start(t)
			keys(x.m, "p")
			switch state {
			case "drawn":
				picAnswer(t, x.m, pictureSize)
			case "failed":
				picFail(t, x.m, "no answer")
			case "waits":
				x.m.previewAsks[0].key = previewKey{}
			}
			x.listed = false
			snapshot(x)
			if state == "drawn" {
				want(t, x, "drawn")
			} else {
				want(t, x, "closed")
			}
		})
	}
	t.Run("dropped and listed again before either is heard", func(t *testing.T) {
		x := mediaShell(100, 60, picRec(1, "one", far("a"), far("b")))
		keys(x.m, "up", "p")
		x.listed = false
		// a's request was sent before; b's turn comes while neither is listed.
		picAnswer(t, x.m, pictureSize)
		if got := stateAt(x.m, "b"); got != "asked" {
			t.Fatalf("b is %s", got)
		}
		feed(x.m, previewMsg{srv: 0, n: x.m.previewAsks[0].n, err: client.ErrNoPreview})
		x.listed = true
		feed(x.m, mediaFrameEvent(), mediaFrameEvent())
		want(t, x, "drawn")
		if got := stateAt(x.m, "b"); got != "closed" || len(x.f.asks) != 1 {
			t.Errorf("b is %s, %d requests", got, len(x.f.asks))
		}
		hasNot(t, "after", x.m, "no preview:", "loading")
		keys(x.m, "p")
		has(t, "all closed", x.m, "▤ a  p: preview", "▤ b  p: preview")
	})
	t.Run("dropped and listed again, no turn in between", func(t *testing.T) {
		x := start(t)
		keys(x.m, "p")
		x.listed = false
		x.listed = true
		feed(x.m, mediaFrameEvent(), mediaFrameEvent())
		want(t, x, "asked")
	})
	for _, state := range []string{"drawn", "asked"} {
		t.Run("a new sign-in, "+state, func(t *testing.T) {
			x := start(t)
			withAccounts(x.m, SignInOutcome{User: ada()})
			keys(x.m, "p")
			ask := x.f.asks[0].ctx
			if state == "drawn" {
				picAnswer(t, x.m, pictureSize)
			}
			feed(x.m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			want(t, x, "closed")
			if ask.Err() == nil {
				t.Error("the ask is not cancelled")
			}
			x.listed = false // the new session has had no frame
			x.m.connect(0, Server{Address: x.m.servers[0].addr, Session: &client.Session{}})
			x.frame(true)
			feed(x.m, serverMsg{0, client.SignedIn{You: *ada()}},
				serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "g", Title: "general"}}}}})
			x.m.goTo(roomRef{0, "g"})
			feed(x.m, serverMsg{0, viewOf(picRec(1, "one", far("a")))})
			want(t, x, "closed")
			has(t, "the first frame", x.m, "▤ a  p: preview")
		})
	}
	t.Run("dropped, heard, listed again", func(t *testing.T) {
		x := start(t)
		keys(x.m, "p")
		x.frame(false)
		x.frame(true)
		want(t, x, "closed")
		has(t, "back", x.m, "▤ a  p: preview")
	})
	t.Run("a kept one is as any drawn one", func(t *testing.T) {
		x := start(t)
		keys(x.m, "p")
		picAnswer(t, x.m, pictureSize)
		x.frame(false)
		x.frame(true)
		want(t, x, "drawn")
		keys(x.m, "p")
		has(t, "closed", x.m, "▤ a  p: preview")
	})
	t.Run("a message before the frame is heard", func(t *testing.T) {
		x := start(t)
		x.frame(false)
		x.listed = true
		feed(x.m, serverMsg{0, viewOf(picRec(1, "one", far("a")), picRec(2, "two", far("b")))})
		feed(x.m, mediaFrameEvent())
		has(t, "hints", x.m, "▤ a  p: preview", "▤ b  p: preview")
	})
	for _, state := range []string{"drawn", "asked"} {
		t.Run("a dropped connection and the same list, "+state, func(t *testing.T) {
			x := start(t)
			keys(x.m, "p")
			if state == "drawn" {
				picAnswer(t, x.m, pictureSize)
			}
			n := len(x.f.asks)
			feed(x.m, serverMsg{0, client.StateChanged{State: client.Backoff}})
			want(t, x, state)
			x.frame(true)
			feed(x.m, serverMsg{0, client.StateChanged{State: client.Live}})
			want(t, x, state)
			if len(x.f.asks) != n || x.f.asks[n-1].ctx.Err() != nil && state == "asked" {
				t.Errorf("%d asks, were %d", len(x.f.asks), n)
			}
		})
	}
}

// C17: a frame that closes a preview moves the pane as M3.12c2's B16 says.
func TestPreviewClosedByFrameHoldsThePane(t *testing.T) {
	recs := []rec{}
	for i := range 40 {
		recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
	}
	recs[25] = picRec(25, "message 25", far("a"))
	recs[39] = picRec(39, "message 39", far("z"))
	t.Run("scrolled back the header stays", func(t *testing.T) {
		x := mediaShell(100, 30, recs...)
		keys(x.m, "up", "g")
		for range 25 {
			keys(x.m, "j")
		}
		keys(x.m, "p", "k", "j")
		row := rowWith(x.m, "▶ message")
		if row < 0 {
			t.Fatalf("out of view:\n%s", plainScreen(x.m))
		}
		has(t, "open", x.m, "loading the preview")
		x.frame(false)
		if got := rowWith(x.m, "▶ message"); got != row {
			t.Errorf("the header moved from %d to %d:\n%s", row, got, plainScreen(x.m))
		}
		hasNot(t, "closed", x.m, "loading")
	})
	t.Run("at the newest rows they stay", func(t *testing.T) {
		x := mediaShell(100, 30, recs...)
		keys(x.m, "up", "p")
		last := func() int { return rowWith(x.m, "▤ z") }
		newest := func() []string { return slices.DeleteFunc(screenRows(x.m), func(s string) bool { return s == "" }) }
		if last() < 0 || !x.m.pv.bottom {
			t.Fatalf("not at the newest:\n%s", plainScreen(x.m))
		}
		x.frame(false)
		if !x.m.pv.bottom || last() < 0 {
			t.Errorf("left the newest rows:\n%s", strings.Join(newest(), "\n"))
		}
	})
}

// C19 ([S-M11]): hostile data as an entry and as the list's shape reaches no
// screen: it is the one without it, with the row after the card.
func TestPreviewHostileMediaList(t *testing.T) {
	run := func(origins any) string {
		srv := fakeserver.Start(t)
		sess, err := client.New(client.Config{Address: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		changed := make(chan client.ServerChanged, 8)
		go func() {
			defer close(done)
			_ = sess.Run(ctx)
		}()
		go func() {
			for e := range sess.Events() {
				if ev, ok := e.(client.ServerChanged); ok {
					changed <- ev
				}
			}
		}()
		defer func() {
			cancel()
			<-done
		}()
		frame, err := json.Marshal(map[string]any{"apron": 11, "title": "Fake", "auth": []string{"guest"},
			"capabilities": []string{"rooms", "history", "ext:media"},
			"ext":          map[string]any{"media": map[string]any{"origins": origins}}})
		if err != nil {
			t.Fatal(err)
		}
		srv.Accept().SendServer(string(frame))
		var ev client.ServerChanged
		select {
		case ev = <-changed:
		case <-time.After(10 * time.Second):
			t.Fatal("no server frame")
		}
		m, _ := picShell(Options{}, 100, 30)
		m.hasPreview = func(_ int, url string) bool { return sess.HasPreview(url) }
		feed(m, serverMsg{0, ev})
		feed(m, serverMsg{0, viewOf(picRec(1, "x", far("a")), picRec(2, "after the card"))})
		has(t, "drawn", m, "after the card")
		return m.View().Content
	}
	// The media address is not loopback, so a ws://127.0.0.1 server's https
	// entry counts.
	for name, c := range map[string]struct {
		bad, plain any
	}{
		"an entry": {[]string{hostile.All, "https://media.example", "https://" + hostile.All}, []string{"https://media.example"}},
		"a shape":  {map[string]any{hostile.All: hostile.All}, []string{}},
		"a string": {hostile.All, []string{}},
	} {
		plain, got := run(c.plain), run(c.bad)
		hostile.Check(t, name, got, hostile.Styles(plain))
		if got != plain {
			t.Errorf("%s: the screen differs", name)
		}
	}
}

// C3 (B3): from a ws:// server of another machine nothing is fetched,
// whatever it lists: the line says why, and it and the hints stay through
// frames with a list and without one, and through a reconnect. The session
// is a real one, whose frames list the address.
func TestPreviewInsecureServerThroughFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		dials := 0 // to any address but the chat server's
		sess, err := client.New(client.Config{Address: "ws://chat.example/ws", Insecure: true,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if address != "chat.example:80" {
					dials++
					return nil, errors.New("refused")
				}
				return srv.Dial(ctx, network, address)
			}})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := picShell(Options{}, 100, 30)
		m.hasPreview = func(_ int, url string) bool { return sess.HasPreview(url) }
		var fetch func() (client.Preview, error)
		m.fetchPreview = func(_ int, ctx context.Context, url string) func() (client.Preview, error) {
			fetch = sess.FetchPreview(ctx, url)
			return fetch
		}
		ctx, cancel := context.WithCancel(t.Context())
		events := make(chan client.Event, 256)
		var wg sync.WaitGroup
		wg.Go(func() { _ = sess.Run(ctx) })
		wg.Go(func() {
			for e := range sess.Events() {
				events <- e
			}
		})
		defer wg.Wait()
		defer cancel()
		// hear hands the shell the session's frames and states so far. Its
		// rooms and sign-ins are left out: the account stays the same.
		hear := func() (states []client.State, frames int) {
			synctest.Wait()
			for {
				select {
				case e := <-events:
					switch ev := e.(type) {
					case client.StateChanged:
						states = append(states, ev.State)
					case client.ServerChanged:
						frames++
					default:
						continue
					}
					feed(m, serverMsg{0, e})
				default:
					return states, frames
				}
			}
		}
		const listed = `{"apron":11,"title":"Fake","auth":["guest"],"capabilities":["history","ext:media"],` +
			`"ext":{"media":{"origins":["https://media.example"]}}}`
		const plain = `{"apron":11,"title":"Fake","auth":["guest"],"capabilities":["history"]}`
		stays := func(step string) {
			t.Helper()
			has(t, step, m, "no preview: the connection is not secure", "▤ a  p: close", "▤ b  p: close")
		}

		c := srv.Accept()
		c.SendServer(listed)
		if _, n := hear(); n != 1 {
			t.Fatalf("%d frames", n)
		}
		feed(m, serverMsg{0, viewOf(picRec(1, "x", far("a"), far("b")))})
		has(t, "listed", m, "▤ a  p: preview", "▤ b  p: preview")
		keys(m, "up", "p")
		p, ferr := fetch()
		feed(m, previewMsg{srv: 0, n: m.previewAsks[0].n, p: p, err: ferr})
		stays("pressed")
		for _, frame := range []string{listed, plain, listed} {
			c.SendServer(frame)
			if _, n := hear(); n != 1 {
				t.Fatalf("%d frames", n)
			}
			stays("a frame")
		}
		c.Close()
		if states, _ := hear(); !slices.Contains(states, client.Backoff) {
			t.Fatalf("no drop: %v", states)
		}
		stays("the connection down")
		c = srv.Accept()
		c.SendServer(plain)
		if _, n := hear(); n != 1 {
			t.Fatalf("%d frames after the reconnect", n)
		}
		stays("reconnected, nothing listed")
		c.SendServer(listed)
		hear()
		stays("reconnected, listed")
		if dials != 0 {
			t.Errorf("%d dials", dials)
		}
	})
}
