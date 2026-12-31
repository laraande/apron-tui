package client

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The server's word on a file, and the cleanup after it (docs/DESIGN.md
// §8.7, "Sending a file", steps 7 and 9; slice M4.2a8,
// docs/briefs/M4.2a8.md). A write that ended badly, or was cancelled, is
// followed in the message's current snapshot: where that shows the file
// after all, the failure is taken back, and where it shows a message left
// with no text and no file, its deletion is due. The UI alone knows whether
// the message is being edited, so the session offers the deletion
// (OutboxChanged.Due) and the UI asks for it (DeleteEmptied).

// Due is a message whose deletion is due.
type Due struct {
	// Key is the key of the post whose write emptied it, which
	// DeleteEmptied takes.
	Key     uint64
	Message proto.LogID
}

// followed is what the writes of one post's files have in common, and, once
// one of them ended with anything but a 2xx, what is followed of its message
// (M4.2b2, B11, B12).
type followed struct {
	key uint64
	msg proto.LogID
	// user is whose entry the post was as its result came. After a retry as
	// another user that is not always who the message is from, so a look
	// reads its sender too.
	user string
	// several: the post has more than one file. Then only an embed known by
	// its embed_id is one of its uploads.
	several bool
	// open counts the files that wait or are being written, and arrived says
	// that one ended with a 2xx or was told as come: the message is then
	// never deleted by itself.
	open    int
	arrived bool
	// failed are the writes that ended badly and whose file has not come.
	failed []*failedFile
	// read is the log_id of the snapshot last read, room the message's room
	// then, and empty that it showed no text and nothing in the embeds but
	// these uploads, none with a url.
	read  proto.LogID
	room  string
	empty bool
	// due: the last look found the deletion due. asked: it was asked for,
	// once. never: it is not to be asked for at all.
	due, asked, never bool
}

// failedFile is one write that ended with anything but a 2xx.
type failedFile struct {
	place int
	// embed is the result's embed_id, "" for none: in a message with one file
	// its one upload embed is then meant (B1), and with several no embed.
	embed string
	// started: the request's headers were written (B6).
	started bool
	// fresh: its end has not been told and its message not looked at.
	fresh bool
	// read is the log_id of the snapshot last read for it, and seen what
	// that showed.
	read proto.LogID
	seen sight
}

// cleanup is what a cleanup's deletion keeps to look again at its message
// (B7).
type cleanup struct{ of *followed }

// sight is what a snapshot shows of a write's file and its message.
type sight struct {
	// came: the upload has its url. lacks: the message has no such embed, so
	// the server dropped it. Neither: nothing is said yet (B1).
	came, lacks bool
	// empty: no text, and nothing in the embeds but this upload, without a
	// url (B6).
	empty bool
}

// due reports a message to delete, for a write that started or not (B6).
// N106: a message left with no text and no file.
func (s sight) due(started bool) bool { return s.empty && (s.lacks || !started) }

// readSight reads raw for the upload named embed, or, with none, the
// message's one upload embed: of several, nothing is concluded (B1). What
// can't be read concludes neither that the file is gone nor that the message
// is empty.
func readSight(raw jsontext.Value, embed string) sight { return sightOf(proto.ReadParts(raw), embed) }

// sightOf is readSight of the parts p.
func sightOf(p proto.Parts, embed string) sight {
	var ours []proto.EmbedRef
	for _, e := range p.Embeds {
		if embed != "" && e.ID == embed || embed == "" && e.Kind == "upload" {
			ours = append(ours, e)
		}
	}
	s := sight{lacks: len(ours) == 0 && !p.Unread}
	if embed != "" || len(ours) == 1 {
		s.came = slices.ContainsFunc(ours, func(e proto.EmbedRef) bool { return e.URL != "" })
	}
	s.empty = !p.Text && !p.Unread && len(ours) == len(p.Embeds) && (embed != "" || len(ours) <= 1) &&
		!slices.ContainsFunc(ours, func(e proto.EmbedRef) bool { return e.HasURL })
	return s
}

// sights is what the parts p show of each of g's failed writes, in their
// order, and whether they show a message with no text and nothing in the
// embeds but these uploads, none with a url. With several files an embed is
// one of them only by its embed_id, and a file without one has no sight
// (N204; B11, B12).
func (g *followed) sights(p proto.Parts) (each []sight, empty bool) {
	each = make([]sight, len(g.failed))
	if !g.several {
		for i, f := range g.failed {
			each[i] = sightOf(p, f.embed)
			empty = each[i].empty
		}
		return each, empty
	}
	ours := map[string]bool{}
	for i, f := range g.failed {
		if f.embed == "" {
			continue
		}
		ours[f.embed] = true
		s := sight{lacks: !p.Unread}
		for _, e := range p.Embeds {
			if e.ID == f.embed {
				s.lacks = false
				s.came = s.came || e.URL != ""
			}
		}
		each[i] = s
	}
	empty = !p.Text && !p.Unread && !slices.ContainsFunc(p.Embeds, func(e proto.EmbedRef) bool { return e.HasURL || !ours[e.ID] })
	return each, empty
}

// gone reports a message that sights found empty with each failed file gone
// from it or never started (B12).
func (g *followed) gone(each []sight, empty bool) bool {
	if !empty || g.arrived {
		return false
	}
	for i, f := range g.failed {
		s := each[i]
		s.empty = true // the message's, not this file's alone
		if (!g.several || f.embed != "") && !s.due(f.started) {
			return false
		}
	}
	return true
}

// dueNow is gone for what was last read of the message.
func (g *followed) dueNow() bool {
	each := make([]sight, len(g.failed))
	for i, f := range g.failed {
		each[i] = f.seen
	}
	return g.open == 0 && g.gone(each, g.empty)
}

// dueAt is gone for the snapshot raw, looked at again at the deletion's turn
// (B7).
func (g *followed) dueAt(raw jsontext.Value) bool { return g.gone(g.sights(proto.ReadParts(raw))) }

// finish notes that u ended with err: the end to tell, and, but for a 2xx
// and a result without a usable message_id, the write to follow (B1). ob.mu
// held.
func (ob *outbox) finish(u *upload, err error) {
	ob.uploaded = append(ob.uploaded, u.end(err))
	msg, perr := proto.ParseLogID(u.MessageID)
	g := u.of
	if g == nil {
		g = &followed{key: u.Key, msg: msg, user: u.user, open: 1}
	}
	g.open--
	if err == nil {
		g.arrived = true
		return
	}
	if perr != nil {
		return
	}
	g.failed = append(g.failed, &failedFile{place: u.Place, embed: u.EmbedID, started: u.progress.Began(), fresh: true})
	if !slices.Contains(ob.followed, g) {
		ob.followed = append(ob.followed, g)
	}
}

// keep notes that the user saved an edit of message id or asked to delete
// it: it is never deleted by itself (B9). ob.mu held.
func (ob *outbox) keep(id proto.LogID) {
	if ob.kept == nil {
		ob.kept = map[proto.LogID]bool{}
	}
	ob.kept[id] = true
}

// adoptFollowed takes over old's followed messages, to be looked at in the
// new session's store (Adopt). A write of old that still runs, as the end of
// the program leaves one, no longer changes them: its end is under old's lock.
// It stays counted as open, so its message is not deleted by itself. Both locks
// held.
func (ob *outbox) adoptFollowed(old *outbox) {
	ob.followed, ob.kept, ob.came = old.followed, old.kept, old.came
	old.followed, old.kept, old.came, old.due = nil, nil, nil, nil
	for _, u := range old.uploads {
		u.of = nil
	}
	for _, g := range ob.followed {
		g.due, g.read, g.room, g.empty = false, 0, "", false
		for _, f := range g.failed {
			f.fresh, f.read, f.seen = false, 0, sight{}
		}
	}
}

// cancelDeleted ends the waiting files of a message the session holds as
// deleted, as cancelled ones end (M4.2b2, B10). ob.mu held.
func (ob *outbox) cancelDeleted(st *sessionState) {
	if st == nil || st.store == nil {
		return
	}
	ob.uploads = slices.DeleteFunc(ob.uploads, func(u *upload) bool {
		if !u.Waiting {
			return false
		}
		m, held := st.store.Message(u.of.msg)
		if !held || !m.Deleted {
			return false
		}
		u.cancelled = true
		ob.endWaiting(u, context.Canceled)
		return true
	})
}

// look looks at the messages of the followed writes: a file that came is
// told and ends its following, as a deleted message ends all of them, and the
// deletions that are due now are noted. A snapshot is read only when its
// log_id is new for a file. st is the session's state, l the connection's
// loop, nil between connections, when none is due. ob.mu held.
func (ob *outbox) look(st *sessionState, l *loop) {
	ob.cancelDeleted(st)
	var due []Due
	ob.followed = slices.DeleteFunc(ob.followed, func(g *followed) bool {
		var fresh []int // the places of the files not looked at before
		for _, f := range g.failed {
			if f.fresh {
				fresh = append(fresh, f.place)
			}
			f.fresh = false
		}
		g.due = false
		if st == nil || st.store == nil {
			return false
		}
		m, held := st.store.Message(g.msg)
		if !held {
			return false
		}
		if m.Deleted {
			return true // B1
		}
		if slices.ContainsFunc(g.failed, func(f *failedFile) bool { return f.read != m.Log }) {
			each, empty := g.sights(proto.ReadParts(m.Raw))
			for i, f := range g.failed {
				f.read, f.seen = m.Log, each[i]
			}
			g.read, g.room, g.empty = m.Log, m.RoomID, empty
			ob.reads++
		}
		g.failed = slices.DeleteFunc(g.failed, func(f *failedFile) bool {
			if !f.seen.came {
				return false
			}
			ob.tellCame(UploadRef{g.key, f.place}, slices.Contains(fresh, f.place))
			g.arrived = true
			return true
		})
		if len(g.failed) == 0 {
			return true
		}
		if l == nil || l.state != Live || g.asked || g.never || ob.kept[g.msg] || g.user != ob.user || m.From != ob.user ||
			!m.Delivered || !g.dueNow() || l.cleanable(m) != cleanNow {
			return false
		}
		if l.server == nil || !l.server.HasCapability("edit") {
			g.never = true // B8: the server doesn't allow deleting
			return false
		}
		g.due = true
		due = append(due, Due{Key: g.key, Message: g.msg})
		return false
	})
	if !slices.Equal(due, ob.due) {
		ob.due, ob.dirty = due, true
	}
}

// tellCame notes that the file of the write ref came: on its end where that
// is not told yet (B4), else by itself (B2). N109: a snapshot that comes
// after the write failed takes the failure back. ob.mu held.
func (ob *outbox) tellCame(ref UploadRef, fresh bool) {
	ob.dirty = true
	if i := slices.IndexFunc(ob.uploaded, func(u UploadEnd) bool { return u.Key == ref.Key && u.Place == ref.Place }); fresh && i >= 0 {
		ob.uploaded[i].Came = true
		return
	}
	ob.came = append(ob.came, ref)
}

// cameLive notes that the snapshot of message m of yours came live now (B8,
// sessionState.liveEra), where its room is joined now: of another room later
// records may not come, so once it is joined only its recovery vouches for
// what is held.
func (l *loop) cameLive(m *proto.Message) {
	if l.store == nil || m.From == nil || m.From.UserID != l.st.userID {
		return
	}
	if m.RoomID != "" && l.server.HasCapability("rooms") {
		if joined, known := l.st.joinedRoom(m.RoomID); !known || !joined {
			return
		}
	}
	id, err1 := proto.ParseLogID(m.MessageID)
	lg, err2 := proto.ParseLogID(m.LogID)
	// A room that waits for a row takes no newer snapshot, so what it holds
	// may be behind.
	if err1 == nil && err2 == nil && !l.waiting(m.RoomID) {
		l.store.MarkLive(id, lg, l.st.liveEra)
	}
}

// cleanState is whether a message's cleanup can go (B8).
type cleanState uint8

const (
	// cleanNow: its room is joined and its snapshot current.
	cleanNow cleanState = iota
	// cleanLater: the room is recovering or failed to.
	cleanLater
	// cleanNot: the room is not joined or not known to be, or the snapshot
	// not known current.
	cleanNot
)

// cleanable reports whether m, the snapshot held, may be deleted by itself:
// its room is joined (on a server without rooms, any), that room's recovery
// has not failed, and the snapshot is known to be current
// (snapshotCurrent).
func (l *loop) cleanable(m store.Message) cleanState {
	room := m.RoomID
	if room != "" && l.server.HasCapability("rooms") {
		// Not known: live without a listing (N62), for as long as this
		// connection lasts, so a cleanup must not hold its queue for it.
		if joined, known := l.st.joinedRoom(room); !known || !joined {
			return cleanNot
		}
	}
	phase := l.writePhase(room)
	switch phase {
	case PhasePending, PhaseRecovering, PhaseFailed:
		return cleanLater
	}
	if !l.snapshotCurrent(m, phase == PhaseLive) {
		return cleanNot
	}
	return cleanNow
}

// snapshotCurrent reports whether no record after m, the snapshot held, can
// be missing from what its room holds (B8). In a room that is recovered the
// tip alone says so, since every record in it is loaded: a snapshot that
// came live may lie before a gap that a later recovery on the same
// connection left (I2c), and one that came only quoted, or as a move out of
// another room, may lie past the tip. In a room that is not recovered it
// came live since this connection began and since any room of it stopped
// being tracked, as all do when history goes (untrack), and no head lies
// past it. Such a head is not always a miss: a later room record, as of a
// rename, names one too, and the message then stays.
func (l *loop) snapshotCurrent(m store.Message, recovered bool) bool {
	if recovered {
		tip, tipped := l.tip(m.RoomID)
		return tipped && tip.Lo <= m.Log && m.Log <= tip.Hi
	}
	return m.Live == l.st.liveEra && l.heads[m.RoomID] <= m.Log
}

// cleaningWrite is a write that may be a cleanup, the client's own, which
// never fails (B10) and is looked at again at its turn (B7).
type cleaningWrite interface {
	cleans() bool
	// turn is what comes of it at its turn, outProceed to go on.
	turn(l *loop, e *entry) outcome
}

func (w saveWrite) cleans() bool { return w.cleanup != nil }

// turn looks at a cleanup at its turn (B7, B9, B10): one that can't be
// written then goes for good.
func (w saveWrite) turn(l *loop, e *entry) outcome {
	if !w.cleans() {
		return outcome{}
	}
	m, held := l.st.store.Message(w.id)
	switch {
	case !held, l.s.ob.kept[w.id], l.behindDrop(e):
		return outcome{kind: outDone}
	case m.Deleted:
		return outcome{} // the check finds it done
	}
	switch l.cleanable(m) {
	case cleanLater:
		return outcome{kind: outSkip}
	case cleanNot:
		return outcome{kind: outDone}
	}
	return outcome{}
}

// stepCleanup is a cleanup's look at its turn.
func (l *loop) stepCleanup(e *entry, _ time.Time) outcome {
	if w, ok := opt[cleaningWrite](e.w); ok {
		return w.turn(l, e)
	}
	return outcome{}
}

// cleanup reports the deletion of a message left empty.
func (e *entry) cleanup() bool {
	w, ok := opt[cleaningWrite](e.w)
	return ok && w.cleans()
}

// dropCleanups removes the cleanups that failed, however they did: none
// shows as failed (B10). ob.mu held.
func (ob *outbox) dropCleanups() {
	ob.entries = slices.DeleteFunc(ob.entries, func(e *entry) bool {
		if !e.cleanup() || e.state != Failed {
			return false
		}
		ob.dirty = true
		return true
	})
}

// DeleteEmptied asks for the deletion of the message that the writes of the
// entry key left empty, which OutboxChanged.Due offered: once, and only
// while the user who sent the file is signed in and has neither saved an
// edit of it nor asked to delete it. It returns the outbox entry, with the
// bare reply_to of an ordinary deletion. The message is looked at again when
// the entry's turn comes (B7). It may be called from any goroutine.
func (s *Session) DeleteEmptied(key uint64) (OutboxEntry, bool) {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	i := slices.IndexFunc(ob.followed, func(g *followed) bool { return g.key == key })
	if i < 0 {
		return OutboxEntry{}, false
	}
	f := ob.followed[i]
	if !f.due || f.asked || ob.kept[f.msg] || f.user != ob.user {
		return OutboxEntry{}, false
	}
	f.asked, f.due = true, false
	ob.due = slices.DeleteFunc(slices.Clone(ob.due), func(d Due) bool { return d.Key == key })
	w := saveWrite{kind: SaveDelete, id: f.msg, baseLog: f.read, room: f.room,
		cleanup: &cleanup{of: f}}
	ob.seq++
	e := &entry{key: ob.seq, w: w, reqID: proto.NewRequestID(), user: ob.user}
	ob.entries = append(ob.entries, e)
	ob.dirty = true
	s.pokeOutbox()
	return e.view(false), true
}
