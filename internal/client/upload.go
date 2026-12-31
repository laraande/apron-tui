package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// A message with a file (§4.8.3; docs/DESIGN.md §8.7, "Sending a file",
// steps 3 to 6; slice M4.2a2, docs/briefs/M4.2a2.md). The post goes through
// the outbox as any post does, with the file kept open. Its result gives the
// address, and the file is written there apart from the connection: a drop,
// a new sign-in and a change of the user's ID leave the write running, and
// the outbox does not wait for it. The user's cancel (CancelUpload; slice
// M4.2a3, docs/briefs/M4.2a3.md), the end of the session and that of the
// program stop it.

// File is the open file that a post carries: what the write reads, and a
// Close. An *os.File is one.
type File interface {
	safeget.File
	io.Closer
}

// PostFile is the one file of a post. The caller has made the checks of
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

// Upload is the write of a post's file, which starts with the post's result.
type Upload struct {
	// Key is the key of the post's outbox entry.
	Key    uint64
	RoomID string
	// MessageID is the result's message_id, "" when it had none, and EmbedID
	// the embed's embed_id, server text: sanitize it before display.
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
	// Cancelled says that CancelUpload reached the write while it ran,
	// however it ended (M4.2a3, B7, B8): Err is nil where the 2xx came
	// first.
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

// upload is a write that runs.
type upload struct {
	Upload
	progress safeget.Progress
	cancel   context.CancelFunc // stops this write alone
	// cancelled is set by CancelUpload, under the outbox's lock.
	cancelled bool
	// user is whose entry the post was as its result came (followed.user).
	user string
}

// end is u as it ended with err. The outbox's lock is held.
func (u *upload) end(err error) UploadEnd {
	return UploadEnd{Upload: u.Upload, Err: err, Cancelled: u.cancelled, User: u.user,
		Taken: u.progress.Began() && u.progress.Sent() >= u.Size}
}

// CancelUpload stops the running write of the entry key, and reports whether
// one runs (M4.2a3, B4, B10): false for a key that has none, or whose write
// has ended. The write ends as any does, its UploadEnd saying that it was
// cancelled. The cancel itself sends nothing (§4.8.3, N109): the request
// ends. The write is then followed as a failed one is (followed.go): the
// deletion of a message it left empty may come in OutboxChanged.Due. It may
// be called from any goroutine.
func (s *Session) CancelUpload(key uint64) bool {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	for _, u := range ob.uploads {
		if u.Key == key {
			u.cancelled = true
			u.cancel()
			return true
		}
	}
	return false
}

// UploadSent is how many bytes of the file of the running write of the entry
// key the connection has taken; false when none runs. It may be called from
// any goroutine, and sends no event.
func (s *Session) UploadSent(key uint64) (int64, bool) {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	for _, u := range ob.uploads {
		if u.Key == key {
			return u.progress.Sent(), true
		}
	}
	return 0, false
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
		if e.file != nil {
			closeApart(e.file)
		}
	}
	ob.entries, ob.dirty, ob.gone = nil, true, true
	ob.followed, ob.kept, ob.due, ob.came = nil, nil, nil, nil // M4.2a8, B11
	return true
}

// closeApart closes f on a goroutine of its own: a close can block on a hung
// mount, so it runs neither under the outbox's lock nor on a caller's.
func closeApart(f File) {
	go func() { _ = f.Close() }()
}

// title is the upload's title for a file named name: its last part, without
// the bidirectional controls; "" when nothing is left, and then it is left
// out. Bytes that are no UTF-8 can't be written in JSON.
func title(name string) string {
	name = name[strings.LastIndexByte(name, '/')+1:]
	return sanitize.Outgoing(strings.ToValidUTF8(name, "\uFFFD"))
}

// startUpload takes the file of e, whose result res gives the message_id
// messageID, and writes it to the address of the result's first upload embed
// (§4.8.3). With none it ends at once, nothing dialed (N18). ob.mu held.
func (l *loop) startUpload(e *entry, messageID string, res jsontext.Value) {
	s, f, meta := l.s, e.file, *e.post.File
	e.file = nil
	var r struct {
		Embeds proto.WriteEmbeds `json:"embeds"`
	}
	_ = proto.Unmarshal(res, &r) // best effort: no embeds read is no address
	var w proto.WriteEmbed
	if i := slices.IndexFunc(r.Embeds, func(w proto.WriteEmbed) bool { return w.Kind == "upload" }); i >= 0 {
		w = r.Embeds[i]
	}
	u := &upload{Upload: Upload{Key: e.key, RoomID: e.post.RoomID, MessageID: messageID, EmbedID: w.ID, Name: title(meta.Name), Size: meta.Size}, user: e.user}
	ob := &s.ob
	if w.WriteURL == "" {
		ob.finish(u, safeget.ErrNoWriteURL)
		closeApart(f)
		return
	}
	ctx, cancel := context.WithCancel(s.uploadCtx)
	u.cancel = cancel
	ob.uploads = append(ob.uploads, u)
	address := s.cfg.Address
	opts := safeget.PutOptions{ContentType: meta.Type, RootCAs: s.cfg.RootCAs, DialContext: s.cfg.DialContext}
	go func() {
		defer cancel()
		err := safeget.Put(ctx, address, w.WriteURL, f, meta.Size, opts, &u.progress)
		s.uploadEnded(u, err)
		_ = f.Close()
	}()
}

// uploadEnded notes that u ended with err, once: not when the end of the
// session has told it already.
func (s *Session) uploadEnded(u *upload, err error) {
	ob := &s.ob
	ob.mu.Lock()
	i := slices.Index(ob.uploads, u)
	if i >= 0 {
		ob.uploads = slices.Delete(ob.uploads, i, i+1)
		ob.finish(u, err)
		ob.dirty = true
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
// that says nothing in time ends with the context's error (B10). When ctx,
// the program's, ends, nothing is waited for.
func (s *Session) stopUploads(ctx context.Context) {
	s.uploadStop()
	t := time.NewTimer(uploadStopWait)
	defer t.Stop()
	ob := &s.ob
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
