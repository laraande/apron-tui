package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// What the selected row offers (slice M4.1e1, B1, B2,
// docs/briefs/M4.1e1.md): one list, which the keys of selection mode take
// their guard and their refusal from, and which the status bar's selection
// hints read. An action that a row knows but refuses is in the list, with
// its reason; one that does nothing on the row is not.

// offer is one action the selected row offers.
type offer struct {
	act   action
	words string
	// named is the key that the selection hint names the action by, with
	// words after it; "" for a key that no hint names (B2).
	named string
	// note is what the key does that its hint does not say (B2); "" for
	// none.
	note string
	// refused are the reasons the action may be refused for, in the order
	// the key tries them; nil for one that never is. They are asked at the
	// press, by the hint for a named action and by the message menu, since
	// some of it costs a render.
	refused checks
}

// checks are reasons an action may be refused for: each says why, or nil.
type checks []func() *refusal

// no is why o is refused now, nil where it is not: the first reason.
func (o offer) no() *refusal {
	for _, c := range o.refused {
		if r := c(); r != nil {
			return r
		}
	}
	return nil
}

// gone is why o can never be done to its row, nil where it may be done
// some time: the first reason for good (M4.1e2, B7), also behind one for
// now.
func (o offer) gone() *refusal {
	for _, c := range o.refused {
		if r := c(); r != nil && r.sort == forGood {
			return r
		}
	}
	return nil
}

// sorting says whether a refusal of a message's action is for good or
// only for now (M4.1e2, B7): the message menu leaves out what is refused
// for good.
type sorting uint8

const (
	unsorted sorting = iota // of no message's action
	forGood                 // can never be done to this message
	forNow                  // may be done later
)

// refusal is why an action is refused: the status bar's words, their style,
// and their short form ("" for none).
type refusal struct {
	why   string
	st    style
	short string
	// hinted: the selection hint names the action all the same (B2).
	hinted bool
	sort   sorting
}

// warn is a refusal in the warning color.
func warn(why string) *refusal { return &refusal{why: why, st: stWarn} }

// sorted is warn of the sort s.
func sorted(why string, s sorting) *refusal {
	r := warn(why)
	r.sort = s
	return r
}

// goodRefusal is a refusal for good; nowRefusal one for now.
func goodRefusal(why string) *refusal { return sorted(why, forGood) }
func nowRefusal(why string) *refusal  { return sorted(why, forNow) }

// errRefusal is warn with the `! ` of an error.
func errRefusal(why string) *refusal { return warn("! " + why) }

// sayRefused says why in the status bar.
func (m *Shell) sayRefused(r *refusal) tea.Cmd {
	cmd := m.say(r.why, r.st)
	if r.short != "" {
		m.notice.short = sanitize.Line(r.short)
	}
	return cmd
}

// offerList collects the offers of a row.
type offerList []offer

func (l *offerList) add(a action, words string, refused ...func() *refusal) {
	*l = append(*l, offer{act: a, words: words, refused: refused})
}

// offers is what the selected row offers, in order; empty with no row
// selected (B2).
func (m *Shell) offers() []offer {
	it := m.selItem()
	if it == nil {
		return nil
	}
	var l offerList
	m.retryOffer(&l, it)
	m.rowOffers(&l, it)
	m.messageOffers(&l, it)
	m.textOffers(&l, it)
	m.placeOffers(&l, it)
	return l
}

// offerOf is the selected item and its offer of a; both nil where the row
// does not offer it.
func (m *Shell) offerOf(a action) (*item, *offer) {
	for _, o := range m.offers() {
		if o.act == a {
			return m.selItem(), &o
		}
	}
	return nil, nil
}

// allowed is the guard of a key on the selected row: the item where the row
// offers a and does not refuse it; else no item, and for a refusal the
// command that says why.
func (m *Shell) allowed(a action) (*item, tea.Cmd) {
	it, o := m.offerOf(a)
	if o == nil {
		return nil, nil
	}
	if r := o.no(); r != nil {
		return nil, m.sayRefused(r)
	}
	return it, nil
}

// retryOffer adds retry: on an unsent row what its keys say; in a room open to
// read it reads the room again on any other row; else on a failure's row or
// notice, it runs the room's recovery again.
func (m *Shell) retryOffer(l *offerList, it *item) {
	if o := m.selOut(); o != nil {
		i := m.cur.srv
		if o.blocked {
			// M4.1e4, B9: refused for now, for what its queue holds.
			l.add(actRetry, "retry", m.retryRefusal(gaRetryPost), func() *refusal { return m.queueRefusal(i, o) })
			return
		}
		if !o.retry {
			return
		}
		x := offer{act: actRetry, words: o.does("R", "retry"), refused: checks{
			m.retryRefusal(gaRetryPost), func() *refusal { return m.headWaits(i, o) }}}
		if strings.HasPrefix(x.words, "in ") {
			// B2: `Enter retry in 5s` is shown while the press is waited out.
			x.note = "waited out"
		}
		*l = append(*l, x)
		return
	}
	if it.uploadGoes() {
		// A running write has nothing to retry; a red row's retry is in the
		// menu alone (M4.2a9, B1), in a room open to read too.
		return
	}
	failure := m.selRetry()
	x := offer{act: actRetry, words: "retry"}
	switch {
	case m.reading():
		if failure {
			// B2: it reads the room again, also on its failure row.
			x.note = "reads the room again"
		} else {
			x.words = "read again"
		}
		x.refused = checks{m.readRefusal}
	case failure:
		x.refused = checks{m.retryRefusal(gaRetryRow)}
	case it.local != nil && it.local.kind == store.RowFailure && it.local.tracked && it.retrying:
		x.refused = checks{m.retryRefusal(gaRetryRow), func() *refusal { return nowRefusal(tryingText) }}
	default:
		return
	}
	*l = append(*l, x)
}

// retryRefusal is a retry of kind a refused while the session ended or
// signed out (the gate table's Retries, gate.go). B2: the hint names it all
// the same.
func (m *Shell) retryRefusal(a gateAct) func() *refusal {
	return func() *refusal {
		s := &m.servers[m.cur.srv]
		if m.gate(s, a) != vRefuse {
			return nil
		}
		r := notSignedInRefusal(s)
		r.hinted = true
		return r
	}
}

// readRefusal is readAgain's refusal of a session ended or signed out. B2:
// the hint names the retry all the same.
func (m *Shell) readRefusal() *refusal {
	if !m.signedOff(m.cur, gaRetryRow) {
		return nil
	}
	r := notSignedInRefusal(&m.servers[m.cur.srv])
	r.hinted = true
	return r
}

// rowOffers adds Enter (fold, unfold or load) and p.
func (m *Shell) rowOffers(l *offerList, it *item) {
	if h := m.foldHint(); h != "" {
		l.add(actLoad, strings.TrimPrefix(h, "Enter "))
	} else if it.loadable() {
		l.add(actLoad, "load")
	}
	if w, _ := m.paneSize(); w > 0 && !it.block() {
		l.add(actPreview, "preview", func() *refusal { _, r := m.previewFiles(it); return r })
	}
}

// previewFiles are the files p previews on item it, or why it does not.
func (m *Shell) previewFiles(it *item) ([]previewFile, *refusal) {
	files := m.countedFiles(m.panes[m.cur], it)
	switch {
	case len(files) == 0:
		return nil, goodRefusal("no preview in this message")
	case !m.canShow():
		return nil, goodRefusal("no preview: this terminal can't show one")
	}
	return files, nil
}

// onServer reports a message of the room that the server holds: what r, +,
// t, e, d and the move act on.
func (it *item) onServer() bool {
	return it.message() && it.row.Kind == store.RowMessage && it.row.Msg.ID != 0
}

// messageOffers adds r, +, t, e and d.
func (m *Shell) messageOffers(l *offerList, it *item) {
	if it.onServer() {
		*l = append(*l, offer{act: actReply, words: "reply", named: "r", refused: m.replyChecks(it)})
		l.add(actReact, "react", m.reactChecks(it)...)
	}
	out := m.selOut()
	if it.onServer() || it.out != nil && !it.out.sent && it.out.e.Save == nil && it.out.e.React == nil && !isCommandEntry(it.out.e) && !isThreadEntry(it.out.e) {
		l.add(actThreadFrom, "start a thread", m.threadChecks(it)...)
	}
	switch {
	case out != nil && out.edit:
		// B2: `e edit` is shown while an edit, a title or the command line
		// is open, where e refuses.
		l.add(actEditPost, out.does("e", "edit"), func() *refusal {
			r := m.busyRefusal()
			if r != nil {
				r.hinted = true
			}
			return r
		})
	case out != nil && m.editWaits(out):
		l.add(actEditPost, "edit", func() *refusal {
			return nowRefusal("can't edit it while it is being sent")
		}, m.busyRefusal)
	case it.onServer():
		l.add(actEditPost, "edit", m.editChecks(it)...)
	}
	switch {
	case it.write != nil:
		l.add(actDelete, "cancel upload") // M4.2a3, B4: no refusal, in any state
	case out != nil || it.lost != nil:
		l.add(actDelete, "discard")
	case it.onServer():
		l.add(actDelete, "delete", m.deleteChecks(it)...)
	}
}

// replyChecks are why r does not reply to the message of item it.
func (m *Shell) replyChecks(it *item) checks {
	deleted := it.row.Msg.Deleted
	return checks{
		func() *refusal {
			r := m.busyRefusal()
			if r != nil {
				// An edit is no draft to reply from (M3.5a2). B2: `r reply`
				// is shown all the same.
				r.hinted = !deleted
			}
			return r
		},
		func() *refusal {
			if deleted {
				return goodRefusal("can't reply to a deleted message")
			}
			return nil
		},
	}
}

// reactChecks are why + does not open the picker on the message of item it
// (B2, B3).
func (m *Shell) reactChecks(it *item) checks {
	why := func() (string, sorting) {
		return reactRefusal(m.current(), it.row.Msg.Deleted, it.row.Mine)
	}
	return checks{
		func() *refusal {
			if !m.reading() {
				return nil
			}
			return m.joinRefused(m.cur, gaReactSend) // M3.10k1, B6
		},
		func() *refusal {
			w, sort := why()
			if w == "" {
				return nil
			}
			r := reactRefused(w)
			r.sort = sort
			return r
		},
	}
}

// threadChecks are why t does not start a thread from item it, in order.
func (m *Shell) threadChecks(it *item) checks {
	i := m.cur.srv
	return checks{
		m.busyRefusal,
		func() *refusal {
			switch {
			case it.out != nil:
				return nowRefusal("not sent yet: no thread can start from it")
			case it.row.Msg.Deleted:
				return goodRefusal("can't start a thread from a deleted message")
			}
			return nil
		},
		func() *refusal {
			if !m.reading() {
				return nil
			}
			// M3.10k2, B6, B8.
			if r := m.joinStops(m.cur, gaCreate); r != nil {
				return r
			}
			if m.threadStranded() {
				return nowRefusal(strandedText)
			}
			return nil
		},
		func() *refusal {
			if m.lacksRooms(i) {
				return goodRefusal(m.servers[i].name().String() + " has no rooms")
			}
			return nil
		},
		func() *refusal {
			if s := &m.servers[i]; m.refused(s, gaCreate) {
				return nowRefusal(s.name().String() + " is not signed in: nothing sent")
			}
			return nil
		},
	}
}

// editChecks are why e does not edit the message of item it (B1, B2).
func (m *Shell) editChecks(it *item) checks {
	return checks{
		m.busyRefusal,
		func() *refusal {
			if why, sort, _ := m.editWhy(it); why != "" {
				return sorted(why, sort)
			}
			return nil
		},
		func() *refusal {
			if m.reading() {
				// M3.10k2, B6: opened while not live, Enter then refuses.
				return m.joinStops(m.cur, gaEditSave)
			}
			return nil
		},
	}
}

// deleteChecks are why d does not ask about the message of item it.
func (m *Shell) deleteChecks(it *item) checks {
	return checks{
		func() *refusal {
			if why, sort := m.deleteRefusal(it); why != "" {
				return sorted(why, sort)
			}
			return nil
		},
		func() *refusal {
			if m.reading() {
				return m.joinRefused(m.cur, gaDeleteSave)
			}
			return nil
		},
	}
}

// textOffers adds y (and c), the link, o and v.
func (m *Shell) textOffers(l *offerList, it *item) {
	if it.local == nil {
		l.add(actCopy, "copy the text", func() *refusal { _, r := m.copyTextOf(it); return r })
		if i := m.cur.srv; i >= 0 && i < len(m.servers) {
			l.add(actCopyLink, "copy a link", func() *refusal { return linkRefusal(it) })
		}
	}
	if it.viewable() {
		l.add(actLinks, "list the links", func() *refusal { _, r := m.linksIn(it); return r })
		l.add(actView, "view")
	}
}

// copyTextOf is what y copies of item it, or why it copies nothing (B8).
func (m *Shell) copyTextOf(it *item) (string, *refusal) {
	if it.message() && it.row.Msg.Deleted {
		return "", goodRefusal("can't copy a deleted message")
	}
	text := m.copyText(it)
	if text == "" {
		return "", goodRefusal("no text to copy")
	}
	if len(text) > notify.MaxCopy {
		why := "too large to copy"
		if it.viewable() {
			if m.opensPicture() {
				why += "; Enter, then Read as plain text" // M4.1e3, B7
			} else {
				why += "; press v"
			}
		}
		return "", nowRefusal(why)
	}
	return text, nil
}

// linkRefusal is why no link is copied to item it.
func linkRefusal(it *item) *refusal {
	switch {
	case it.uploadGoes():
		return goodRefusal("a failed upload has no link") // M4.2a7, B11; M4.2a3, B6
	case it.echo != nil || it.out != nil && !it.out.sent && isCommandEntry(it.out.e):
		return goodRefusal("a command has no link")
	case it.out != nil && !it.out.sent && isThreadEntry(it.out.e):
		return goodRefusal("a new thread has no link")
	case it.out != nil && (it.out.sent || aboutID(it.out.e) != 0):
		return nil
	case it.out != nil:
		return nowRefusal("not sent yet: no link")
	case it.notice:
		return goodRefusal("a notice has no link")
	}
	return nil
}

// linksIn is the links o lists of item it, or why it lists none.
func (m *Shell) linksIn(it *item) ([]linkItem, *refusal) {
	list := m.linksOf(it)
	if len(list) == 0 {
		return nil, goodRefusal("no links in this message")
	}
	return list, nil
}

// placeOffers adds move and mark read.
func (m *Shell) placeOffers(l *offerList, it *item) {
	switch {
	case m.reading():
		// M3.10i B7; M3.10k1, B18: a move and a mark are refused on any row.
		l.add(actMove, "move", func() *refusal {
			r := m.peekRefused(gaMessage)
			r.sort = forGood // M4.1e2, B7: any move in a room open to read
			return r
		})
		l.add(actMarkRead, "mark read", func() *refusal { return m.peekRefused(gaMarkRead) })
		return
	case it.uploadGoes() || it.out != nil && !it.out.sent && (it.out.e.Save != nil || !isCommandEntry(it.out.e) && !isThreadEntry(it.out.e)):
		// M4.2a7, B11: a failed upload's row as a failed edit's (M4.2a3, B6).
		l.add(actMove, "move", func() *refusal { return nowRefusal("not sent" + m.glyphs().dash + "d discards it") })
	case it.out != nil:
	case it.onServer():
		l.add(actMove, "move", func() *refusal {
			if why, sort := m.moveRefusal(it); why != "" {
				return sorted(why, sort)
			}
			return nil
		}, func() *refusal {
			if len(m.moveStops(m.cur, nil)) == 0 {
				return goodRefusal("no other room to move to")
			}
			return nil
		})
	}
	if m.selMarkable() {
		l.add(actMarkRead, "mark read", func() *refusal {
			if why := m.markCheck(false); why != "" {
				return &refusal{why: why, st: stPlain}
			}
			return nil
		})
	}
}

// does is what the row's key k does, else or.
func (o *outRow) does(k, or string) string {
	for _, r := range o.rowKeys {
		if r.key == k {
			return r.does
		}
	}
	return or
}

// namedHints are the selection hint's parts, by action: the key and the
// words of each named offer that is not refused, or is named all the same.
func namedHints(offers []offer) map[action]string {
	out := map[action]string{}
	for _, o := range offers {
		if o.named == "" {
			continue
		}
		if r := o.no(); r != nil && !r.hinted {
			continue
		}
		out[o.act] = o.named + " " + o.words
	}
	return out
}

// notSignedInRefusal is notSignedIn's words.
func notSignedInRefusal(s *server) *refusal {
	r := errRefusal(s.name().String() + " is not signed in: nothing sent")
	r.sort = forNow
	return r
}

// joinRefused is joinRefusal's words, nil where the write may start.
func (m *Shell) joinRefused(ref roomRef, a gateAct) *refusal {
	if r := m.joinStops(ref, a); r != nil {
		return r
	}
	if m.servers[ref.srv].state != client.Live {
		r := errRefusal("not connected, nothing sent")
		r.sort = forNow
		return r
	}
	return nil
}

// joinStops is joinStopped's words.
func (m *Shell) joinStops(ref roomRef, a gateAct) *refusal {
	s := &m.servers[ref.srv]
	switch {
	case m.signedOff(ref, a):
		return notSignedInRefusal(s)
	case m.lacksRooms(ref.srv):
		return goodRefusal(s.name().String() + " has no rooms")
	}
	return nil
}
