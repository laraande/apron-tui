package ui

import (
	"context"
	"errors"
	"image"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
)

// Pictures downloaded by themselves (docs/DESIGN.md §8.10; slice M4.3a,
// docs/briefs/M4.3a.md), with auto_pictures = "download": the counted
// pictures of a joined room whose cards are in view are fetched with no
// key, one at a time at a server, and yours go first. One on your own
// network, at another address than the chat server's, is not contacted
// (slice M4.3a2, docs/briefs/M4.3a2.md). What is known of a picture that is
// not open is kept in Shell.auto; an open one is in Shell.previews, never in
// both.

const (
	// autoTotal is the most bytes of all that loads by itself, on all
	// servers, until quit (B11).
	autoTotal = 200 << 20
	// autoTotalWords are said once, when a picture would have loaded after
	// it (B12).
	autoTotalWords = "200 MiB of pictures loaded: p loads the next"
	// The reasons on a card whose picture was held back (B17).
	heldLarge   = "large"
	heldNetwork = "your network"
)

type autoState uint8

const (
	autoLoading autoState = iota + 1 // its server's one ask
	autoReady                        // kept in memory, or dropped from it
	autoHeld                         // held back, with why
	autoFailed
	autoAway // put away: not loaded again by itself (B20)
)

// autoPic is what is known of a picture that is not open. why is the reason
// it was once held back, kept while it is ready, for when it is dropped.
type autoPic struct {
	url   string
	state autoState
	size  image.Point
	why   string
}

// downloading reports that pictures load by themselves here: the setting,
// where pictures can be shown.
func (m *Shell) downloading() bool { return m.opts.AutoDownload && m.canShow() }

// marksCards reports that the card rows of files that are not open are
// marked too: the room in view is one you joined (B4).
func (m *Shell) marksCards() bool { return m.downloading() && m.roomOf(m.cur) != nil }

// held reports that k's picture is held back, and is what says so on its
// card: one drawn once by your p, and dropped since, is held again (B17).
func (m *Shell) held(k previewKey, e *autoPic) bool {
	if e.why == "" {
		return false
	}
	_, kept := m.pictures.Get(k)
	return e.state == autoHeld || e.state == autoReady && !kept
}

// mayLoad reports that a picture of server i may start to load by itself:
// the room counts as being read, and the connection is live (B5, B6).
func (m *Shell) mayLoad(i int) bool {
	return m.downloading() && m.inView() && m.servers[i].state == client.Live && !addr.IsInsecure(m.servers[i].addr)
}

// lookAtCards brings what is known of the pictures whose cards are in view
// to what the pane shows of them: a ready one that was dropped is held again,
// or is not asked for (B17, B21).
func (m *Shell) lookAtCards(cards []*fileRow) {
	for _, f := range cards {
		m.autoLooked++
		e := m.auto[f.key]
		if e == nil || e.state != autoReady {
			continue
		}
		if _, kept := m.pictures.Get(f.key); kept {
			continue
		}
		if e.why == "" {
			delete(m.auto, f.key)
			continue
		}
		e.state = autoHeld
		m.lay, m.quotesFrom = nil, nil
	}
}

// loadByItself asks for the topmost picture in view that is not known,
// where its server has no ask (B7).
func (m *Shell) loadByItself(cards []*fileRow) tea.Cmd {
	for _, f := range cards {
		k := f.key
		srv := k.ref.srv
		// M4.3a2, B10: a marked card's file has a preview, so its URL is
		// not looked at again here.
		if m.previews[k] != nil || m.auto[k] != nil || m.previewAsks[srv] != nil || !m.mayLoad(srv) {
			continue
		}
		if m.autoBytes >= autoTotal {
			if m.autoSaid {
				return nil
			}
			m.autoSaid = true
			return m.say(autoTotalWords, stFaint) // B12
		}
		return tea.Batch(m.askByItself(k, f.url), m.askImageSupport()) // B19
	}
	return nil
}

// askByItself is askPreview for a picture that nobody asked for.
func (m *Shell) askByItself(k previewKey, url string) tea.Cmd {
	srv := k.ref.srv
	ctx, cancel := context.WithCancel(context.Background())
	m.askCount++
	n := m.askCount
	m.previewAsks[srv] = &previewAsk{key: k, n: n, cancel: cancel, byItself: true, limited: true}
	m.auto[k] = &autoPic{url: url, state: autoLoading}
	var fetch func() (client.Preview, int64, error)
	if m.fetchAuto != nil {
		fetch = m.fetchAuto(srv, ctx, url)
	} else {
		fetch = m.servers[srv].session.FetchByItself(ctx, url)
	}
	return func() tea.Msg {
		p, bytes, err := fetch()
		return previewMsg{srv: srv, n: n, p: p, bytes: bytes, err: err}
	}
}

// autoDone applies the answer to an ask by itself. None of them changes a
// row: only a card's hint (B16, B17, B18).
func (m *Shell) autoDone(k previewKey, msg previewMsg) {
	e := m.auto[k]
	if e == nil {
		return
	}
	switch {
	case errors.Is(msg.err, context.Canceled):
		e.state = autoAway // the session ended (B23)
	case errors.Is(msg.err, client.ErrNoPreview):
		delete(m.auto, k)
		m.readFilesAgain(k) // M4.3a2, B10: else asked for again
	case errors.Is(msg.err, client.ErrOwnNetwork):
		e.state, e.why = autoHeld, heldNetwork // M4.3a2, B7
	case errors.Is(msg.err, client.ErrTooLarge):
		e.state, e.why = autoHeld, heldLarge // B25
	case msg.err != nil:
		e.state = autoFailed
	default:
		e.state, e.size = autoReady, msg.p.Size
		m.pictures.Add(k, msg.p)
		return
	}
	m.lay, m.quotesFrom = nil, nil
}

// readFilesAgain has the files of k's message or notice read again, by the
// session's list as it is now, which may be newer than the last server frame
// the UI handled (M4.3a2, B10). As after that frame (mediaFrame), its open
// previews whose address left the list close first, holding the pane's place.
func (m *Shell) readFilesAgain(k previewKey) {
	m.closeHeld(m.unlisted(func(o previewKey) bool { return o.ref == k.ref && o.item == k.item }))
	if p := m.panes[k.ref]; p != nil {
		delete(p.files, k.item)
		m.lay, m.quotesFrom = nil, nil
	}
}

// cancelByItself stops server i's ask that nobody asked for: its picture is
// then not asked for (B8, B9), nor asked for again where its address left the
// server's list meanwhile (M4.3a2, B10).
func (m *Shell) cancelByItself(i int) {
	a := m.previewAsks[i]
	if a == nil || !a.byItself {
		return
	}
	a.cancel()
	delete(m.previewAsks, i)
	delete(m.auto, a.key)
	m.readFilesAgain(a.key)
}

// openCard makes the open preview of f: with what is known of its picture,
// a ready one is drawn with no request (B22), and the ask that loads it by
// itself becomes yours (B9).
func (m *Shell) openCard(f previewFile) {
	n := &openPreview{url: f.url}
	if o := m.previews[f.key]; o != nil {
		n.why = o.why
	}
	if e := m.auto[f.key]; e != nil && e.url == f.url {
		n.why = e.why
		if _, kept := m.pictures.Get(f.key); kept && e.state == autoReady {
			n.got, n.size = true, e.size
		}
		if a := m.previewAsks[f.key.ref.srv]; a != nil && a.key == f.key {
			a.byItself = false
		}
		delete(m.auto, f.key)
	} else if e != nil {
		m.forgetAuto(f.key)
	}
	m.previews[f.key] = n
	m.previewGen++
}

// closeByKey is p closing k's preview: with the setting on, in a joined
// room, a picture in memory stays ready, and any other is put away, or says
// again why it was held back (B20).
func (m *Shell) closeByKey(k previewKey) {
	o := m.previews[k]
	if o == nil {
		return
	}
	// A drawn one whose address left the server's list is freed.
	if !m.downloading() || m.roomOf(k.ref) == nil || !m.serverHasPreview(k.ref.srv, o.url) {
		m.closePreview(k)
		return
	}
	_, kept := m.pictures.Get(k)
	e := &autoPic{url: o.url, state: autoAway, size: o.size, why: o.why}
	switch {
	case o.got && kept:
		e.state = autoReady
	case o.why != "":
		e.state = autoHeld
	}
	m.closeOpen(k, e.state != autoReady)
	m.auto[k] = e
}

// putAway keeps the picture of url from loading by itself (B23); one that
// had been held back, with why, says so again (B17).
func (m *Shell) putAway(k previewKey, url, why string) {
	if !m.downloading() || m.roomOf(k.ref) == nil {
		return
	}
	e := &autoPic{url: url, state: autoAway, why: why}
	if why != "" {
		e.state = autoHeld
		m.lay, m.quotesFrom = nil, nil // closing it may have laid it out
	}
	m.auto[k] = e
}

// forgetAuto lets go of what is known of k, a picture that is not open: its
// ask, and its picture (B23).
func (m *Shell) forgetAuto(k previewKey) {
	e := m.auto[k]
	if e == nil {
		return
	}
	if a := m.previewAsks[k.ref.srv]; a != nil && a.key == k && a.byItself {
		a.cancel()
		delete(m.previewAsks, k.ref.srv)
	}
	delete(m.auto, k)
	if m.previews[k] == nil {
		m.pictures.Drop(k)
	}
	if e.state == autoFailed || e.state == autoHeld || e.why != "" {
		m.lay, m.quotesFrom = nil, nil
	}
}

// autoChanged applies a change of the setting (B3): off cancels what loads
// by itself, frees what is ready and forgets the rest, also why an open
// picture was once held back.
func (m *Shell) autoChanged(on bool) {
	m.lay, m.quotesFrom = nil, nil
	m.autoStale = true
	if on {
		return
	}
	for k := range m.auto {
		m.forgetAuto(k)
	}
	for _, o := range m.previews {
		o.why = ""
	}
}

// sweepAuto forgets what is known of pictures that went (B23): all of them
// where none can be shown, and after a change of a view, a list, the room in
// view or an account, those whose message, file, room, URL or listing went,
// or that are no longer counted. A room out of view is looked at when its
// new view comes, as for open previews.
func (m *Shell) sweepAuto(prev roomRef) {
	stale := m.autoStale || m.cur != prev
	m.autoStale = false
	if len(m.auto) == 0 || !stale && m.canShow() {
		return
	}
	var items []item
	if p := m.panes[m.cur]; p != nil && p.view != nil {
		items = m.items()
	}
	for k, e := range m.auto {
		m.autoLooked++
		p := m.panes[k.ref]
		switch {
		case !m.canShow() || p == nil || m.roomOf(k.ref) == nil || !m.serverHasPreview(k.ref.srv, e.url):
		case k.item.n > 0: // a server's notice, kept in the ring
			if slices.ContainsFunc(p.notices, func(n notice) bool { return n.key == k.item }) {
				continue
			}
		case k.ref != m.cur || p.view == nil:
			continue
		default:
			i, found := slices.BinarySearchFunc(items, k.item, func(it item, k itemKey) int { return it.key.cmp(k) })
			if found && slices.ContainsFunc(m.countedFiles(p, &items[i]), func(f previewFile) bool {
				return f.key == k && f.url == e.url
			}) {
				continue
			}
		}
		m.forgetAuto(k)
	}
}
