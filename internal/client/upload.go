package client

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// A message with files (§4.8.3; docs/DESIGN.md §8.7, "Sending a file",
// steps 3 to 6; slice M4.2a2, docs/briefs/M4.2a2.md). The post goes through
// the outbox as any post does, with the file kept open. Its result gives the
// address, and the file is written there apart from the connection: a drop,
// a new sign-in and a change of the user's ID leave the write running, and
// the outbox does not wait for it. The user's cancel (CancelUpload; slice
// M4.2a3, docs/briefs/M4.2a3.md), the end of the session and that of the
// program stop it. A message carries up to MaxFiles files, written one after
// another and each with its own end (slice M4.2b2, docs/briefs/M4.2b2.md).

// File is the open file that a post carries: what the write reads, and a
// Close. An *os.File is one.
type File interface {
	safeget.File
	io.Closer
}

// PostFile is one file of a post. The caller has made the checks of
// docs/DESIGN.md §8.7, steps 1 and 2 (internal/sendfile).
type PostFile struct {
	// File is the open file. Once Send has taken the post the session owns
	// it and closes it; in an OutboxEntry or a Confirmed it is nil.
	File File
	// Name is the file's name; only its last part is sent. It is NOT SAFE TO
	// DRAW: a local name may hold control characters. Sanitize it before
	// display.
	Name string
	Size int64
	// Type is its media type, "" when not known (N105).
	Type string
}

// ErrNoFile: a post names a file and holds none, as the copy of one in an
// OutboxEntry does.
var ErrNoFile = errors.New("client: a post with a file needs the open file")

// ErrOutboxGone: a post with a file for a session whose outbox was dropped or
// adopted, where nothing would close the file. It stays the caller's. Only a
// file is refused so: any other write still gets its key there (Send).
var ErrOutboxGone = errors.New("client: the outbox of the session is gone")

// UploadRef names the write of one file of a post: the post's outbox entry
// and the file's place in it, from 0 (M4.2b2, B7).
type UploadRef struct {
	Key   uint64
	Place int
}

// Upload is the write of one of a post's files. The writes of a message's
// files follow the post's result one after another (M4.2b2, B5).
type Upload struct {
	// Key is the key of the post's outbox entry, and Place the file's place
	// in the post, from 0.
	Key    uint64
	Place  int
	RoomID string
	// Waiting says that the write has not started (B6).
	Waiting bool
	// MessageID is the result's message_id, "" when it had none, and EmbedID
	// the embed's embed_id, server text: sanitize it before display. In a
	// message with several files it is "" also where it is shared, the
	// result's count of uploads differs or two of them share a write_url
	// (M4.2b2, B11).
	MessageID, EmbedID string
	// Name is the title sent: the last part of the file's name. It is NOT
	// SAFE TO DRAW: control characters are left in it (title). Sanitize it
	// before display.
	Name string
	Size int64
}

// UploadEnd is a write that ended.
type UploadEnd struct {
	Upload
	// Err is nil for a 2xx, else one of safeget.Put's errors; none holds the
	// write_url (§9.6, S-M7). The Reason of a *safeget.RefusedError is the
	// server's own text and is NOT SAFE TO DRAW: sanitize it before
	// display. Error does not hold it.
	Err error
	// Cancelled says that CancelUpload reached the write while it ran or
	// waited, however it ended (M4.2a3, B7, B8): Err is nil where the 2xx
	// came first. It is also set for a file that waited as its message was
	// deleted (M4.2b2, B10).
	Cancelled bool
	// Taken says that the request was sent and the connection had taken the
	// whole file (B7): without an answer the server may have it.
	Taken bool
	// Came says that the message's snapshot already showed the file as the
	// write's end was told (M4.2a8, B4): there is nothing to report of a
	// failure. False for a 2xx, whose write is not followed.
	Came bool
	// User is the user_id whose entry the post was as its result came:
	// the user the file was sent as, also where the post was retried as
	// another one before (M4.2a9, B2). Server text: sanitize it before
	// display.
	User string
}

// uploadStopWait is the longest the end of a session waits for its stopped
// writes to say how they ended (B10).
const uploadStopWait = 2 * time.Second

// uploadStartAllAfter is how long after its message's result a file waits
// at most for those before it (M4.2b2, B5). N109: the spec gives no bound for
// a write to start "in time".
const uploadStartAllAfter = time.Minute

// upload is a write that runs or waits.
type upload struct {
	Upload
	progress safeget.Progress
	cancel   context.CancelFunc // stops this write alone, once it runs
	// cancelled is set under the outbox's lock: by CancelUpload, and for a
	// waiting file of a deleted message.
	cancelled bool
	// user is whose entry the post was as its result came (followed.user).
	user string
	// of is what the writes of the post's files have in common; nil once
	// another session adopted it (adoptFollowed).
	of *followed
	// file, url (the write_url) and ctype are what the write needs.
	file       File
	url, ctype string
}

// end is u as it ended with err. The outbox's lock is held.
func (u *upload) end(err error) UploadEnd {
	return UploadEnd{Upload: u.Upload, Err: err, Cancelled: u.cancelled, User: u.user,
		Taken: u.progress.Began() && u.progress.Sent() >= u.Size}
}

// uploadAt is the index of the running or waiting write of the file at place of
// the post key, -1 for none. ob.mu held.
func (ob *outbox) uploadAt(key uint64, place int) int {
	return slices.IndexFunc(ob.uploads, func(u *upload) bool { return u.Key == key && u.Place == place })
}

// CancelUpload stops the write of the file at place of the entry key, and
// reports whether one runs or waits (M4.2a3, B4, B10; M4.2b2, B8): false for
// a key that has none, or whose write has ended. A running write ends as any
// does, its UploadEnd saying that it was cancelled; a waiting one ends at
// once, so, and never starts. The other files of the message go on. The
// cancel itself sends nothing (§4.8.3, N109): the request ends. The write is
// then followed as a failed one is (followed.go): the deletion of a message
// it left empty may come in OutboxChanged.Due. It may be called from any
// goroutine.
func (s *Session) CancelUpload(key uint64, place int) bool {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	i := ob.uploadAt(key, place)
	if i < 0 {
		return false
	}
	u := ob.uploads[i]
	if !u.Waiting {
		u.cancelled = true
		u.cancel()
		return true
	}
	ob.uploads = slices.Delete(ob.uploads, i, i+1)
	u.cancelled = true
	ob.endWaiting(u, context.Canceled)
	s.pokeOutbox()
	return true
}

// UploadSent is how many bytes of the file at place of the entry key the
// connection has taken; false when its write does not run, as while it
// waits. It may be called from any goroutine, and sends no event.
func (s *Session) UploadSent(key uint64, place int) (int64, bool) {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	if i := ob.uploadAt(key, place); i >= 0 && !ob.uploads[i].Waiting {
		return ob.uploads[i].progress.Sent(), true
	}
	return 0, false
}

// endWaiting ends u, which waited and is out of ob.uploads, with err, and
// closes its file. ob.mu held.
func (ob *outbox) endWaiting(u *upload, err error) {
	u.Waiting = false
	ob.finish(u, err)
	closeApart(u.file)
	ob.dirty = true
}

// endAllWaiting ends the waiting files, as the session ends: none starts
// after it (M4.2b2, B9). ob.mu held.
func (ob *outbox) endAllWaiting() {
	ob.stopping = true
	ob.uploads = slices.DeleteFunc(ob.uploads, func(u *upload) bool {
		if !u.Waiting {
			return false
		}
		ob.endWaiting(u, context.Canceled)
		return true
	})
}

// DropOutbox drops what is left in the outbox of a session that has ended, or
// that never ran, and closes the files its posts hold: for an outbox that no
// new session adopts, as at a sign-in as another user or an adoption that
// fails. A post with a file is refused from then on (ErrOutboxGone), unless
// the session then adopts an outbox itself. Any other write still gets a key,
// and on a session that has ended it stays in an outbox that nothing sends,
// unless a later Adopt of that session takes it over. On a session
// that runs, also one whose context ended and whose Run has not returned, it
// does nothing and reports false: call it again after the last StateChanged
// or Run's return.
func (s *Session) DropOutbox() bool {
	if s.ran.Load() && !s.ended.Load() {
		return false
	}
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	for _, e := range ob.entries {
		closeApart(e.files...)
	}
	ob.entries, ob.dirty, ob.gone = nil, true, true
	ob.followed, ob.kept, ob.due, ob.came = nil, nil, nil, nil // M4.2a8, B11
	return true
}

// closeApart closes each of files on a goroutine of its own: a close can
// block on a hung mount, so it runs neither under the outbox's lock nor on a
// caller's.
func closeApart(files ...File) {
	for _, f := range files {
		go func() { _ = f.Close() }()
	}
}

// title is the upload's title for a file named name: its last part, without
// the bidirectional controls; "" when nothing is left, and then it is left
// out. Bytes that are no UTF-8 can't be written in JSON.
func title(name string) string {
	name = name[strings.LastIndexByte(name, '/')+1:]
	return sanitize.Outgoing(strings.ToValidUTF8(name, "\uFFFD"))
}

// startUpload takes the files of e, whose result res gives the message_id
// messageID, and writes each to the address of its upload embed: the result's
// are in the request's order (§4.8.3). One with no address ends at once,
// nothing dialed (N18). With several files and another count of addresses, or
// one address for two of them, every one ends so, that none lands under
// another's name (N18; M4.2b2, B4). The first starts now, the rest in their
// turn (B5). ob.mu held.
func (l *loop) startUpload(e *entry, messageID string, res jsontext.Value) {
	s, files, metas := l.s, e.files, e.post.Files
	e.files = nil
	var r struct {
		Embeds proto.WriteEmbeds `json:"embeds"`
	}
	_ = proto.Unmarshal(res, &r) // best effort: no embeds read is no address
	uploads := slices.DeleteFunc(r.Embeds, func(w proto.WriteEmbed) bool { return w.Kind != "upload" })
	several := len(files) > 1
	counted := !several || len(uploads) == len(files) && !sharedAddress(uploads)
	msg, _ := proto.ParseLogID(messageID) // 0 is no message: never followed
	of := &followed{key: e.key, msg: msg, user: e.user, several: several, open: len(files)}
	shared := map[string]int{}
	for _, w := range uploads {
		shared[w.ID]++
	}
	ob := &s.ob
	for i, f := range files {
		var w proto.WriteEmbed
		if counted && i < len(uploads) {
			w = uploads[i]
		}
		if several && shared[w.ID] > 1 {
			w.ID = "" // B11: whose it is can't be told
		}
		u := &upload{Upload: Upload{Key: e.key, Place: i, RoomID: e.post.RoomID, Waiting: true, MessageID: messageID, EmbedID: w.ID, Name: title(metas[i].Name), Size: metas[i].Size},
			user: e.user, of: of, file: f, url: w.WriteURL, ctype: metas[i].Type}
		if u.url == "" {
			ob.endWaiting(u, safeget.ErrNoWriteURL)
			continue
		}
		ob.uploads = append(ob.uploads, u)
	}
	s.startNext(e.key)
	if slices.ContainsFunc(ob.uploads, func(u *upload) bool { return u.Key == e.key && u.Waiting }) {
		key := e.key
		time.AfterFunc(s.uploadWait, func() { s.startWaiting(key) })
	}
}

// sharedAddress reports whether two of uploads have the same write_url, by
// where a write would go: only to the server's own origin (N23), so the path,
// decoded, and the query tell, not the fragment nor how the scheme, host and
// port are written. One that can't be parsed is compared as text, and one
// without any shares none (N18; M4.2b2, B4).
func sharedAddress(uploads []proto.WriteEmbed) bool {
	type address struct{ path, query, text string }
	seen := map[address]bool{}
	for _, w := range uploads {
		if w.WriteURL == "" {
			continue
		}
		a := address{text: w.WriteURL}
		if u, err := url.Parse(w.WriteURL); err == nil {
			a = address{path: cmp.Or(u.Path, "/"), query: u.RawQuery}
		}
		if seen[a] {
			return true
		}
		seen[a] = true
	}
	return false
}

// startNext starts the first waiting file of the post key, where none of its
// files is being written (M4.2b2, B5). ob.mu held.
func (s *Session) startNext(key uint64) {
	var first *upload
	for _, u := range s.ob.uploads {
		switch {
		case u.Key != key:
		case !u.Waiting:
			return
		case first == nil:
			first = u
		}
	}
	if first != nil {
		s.startWrite(first)
	}
}

// startWaiting starts all files of the post key that still wait, in order: a
// minute after the result (N109; M4.2b2, B5). It runs on the timer's goroutine.
func (s *Session) startWaiting(key uint64) {
	ob := &s.ob
	ob.mu.Lock()
	for _, u := range ob.uploads {
		if u.Key == key && u.Waiting {
			s.startWrite(u)
		}
	}
	ob.mu.Unlock()
	s.pokeOutbox()
}

// startWrite starts the write of u, which waits, unless the session or the
// program ends. ob.mu held.
func (s *Session) startWrite(u *upload) {
	if s.ob.stopping || s.uploadCtx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(s.uploadCtx)
	u.cancel, u.Waiting, s.ob.dirty = cancel, false, true
	address := s.cfg.Address
	opts := safeget.PutOptions{ContentType: u.ctype, RootCAs: s.cfg.RootCAs, DialContext: s.cfg.DialContext}
	f, url, size := u.file, u.url, u.Size
	go func() {
		defer cancel()
		err := safeget.Put(ctx, address, url, f, size, opts, &u.progress)
		s.uploadEnded(u, err)
		_ = f.Close()
	}()
}

// uploadEnded notes that u ended with err, once: not when the end of the
// session has told it already. The next of its message's files starts (B5).
func (s *Session) uploadEnded(u *upload, err error) {
	ob := &s.ob
	ob.mu.Lock()
	i := slices.Index(ob.uploads, u)
	if i >= 0 {
		ob.uploads = slices.Delete(ob.uploads, i, i+1)
		ob.finish(u, err)
		ob.dirty = true
		s.startNext(u.Key)
	}
	ob.mu.Unlock()
	if i < 0 {
		return
	}
	s.pokeOutbox()
	select {
	case s.uploadDone <- struct{}{}:
	default:
	}
}

// stopUploads stops the writes that run, as the session ends for good, and
// waits for them to say how they ended, uploadStopWait at most in all: one
// that says nothing in time ends with the context's error (B10), as each
// waiting one does at once (M4.2b2, B9). When ctx, the program's, ends,
// nothing is waited for.
func (s *Session) stopUploads(ctx context.Context) {
	ob := &s.ob
	ob.mu.Lock()
	ob.endAllWaiting() // before the running ones end, so that none follows
	ob.mu.Unlock()
	s.uploadStop()
	t := time.NewTimer(uploadStopWait)
	defer t.Stop()
	for {
		ob.mu.Lock()
		n := len(ob.uploads)
		ob.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-s.uploadDone:
		case <-ctx.Done():
			return
		case <-t.C:
			ob.mu.Lock()
			defer ob.mu.Unlock()
			for _, u := range ob.uploads {
				ob.finish(u, context.Canceled)
				ob.dirty = true
			}
			ob.uploads = nil
			return
		}
	}
}
