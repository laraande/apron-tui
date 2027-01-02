package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// actor is one signed-in connection to the test server: a user the
// scenario posts as, or the sign-in of the client's account.
type actor struct {
	name   string
	host   string // the server's host:port
	ws     *wsConn
	userID string
	secret func(string) // told each token it is given, to keep it off published pages (nil: none)
	prefix string       // request ids: unique per run, since a server may dedupe ids per user
	n      int
	msgs   chan []byte                       // from read, which runs all the time so pings are answered
	err    error                             // why msgs closed; read once msgs is closed
	pause  func(d time.Duration, why string) // waits out a server's retry_after (nil: time.Sleep, silently)

	curMu   sync.Mutex
	cursors map[cursorKey]string // the last read position received, from read
}

// cursorKey is whose read position it is, and in which room.
type cursorKey struct{ user, room string }

// apronError is an error reply (spec 1.1).
type apronError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *apronError) Error() string { return fmt.Sprintf("error %d: %s", e.Code, e.Message) }

const callTimeout = 10 * time.Second

// connect dials the server and reads its first frame.
func connect(name, addr string) (*actor, error) {
	u, err := url.Parse(addr)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	ws, err := wsDial(addr, callTimeout)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var p [4]byte
	rand.Read(p[:])
	a := &actor{name: name, host: u.Host, ws: ws, prefix: "hc" + hex.EncodeToString(p[:]) + "-", msgs: make(chan []byte, 1024)}
	if _, err := ws.Read(time.Now().Add(callTimeout)); err != nil {
		ws.Close()
		return nil, fmt.Errorf("%s: no server frame: %w", name, err)
	}
	go a.read()
	return a, nil
}

// read reads the connection for as long as it is open. A server pings an
// idle connection and closes it without a pong (aprond: after 30 s and
// 10 more), and a scenario can wait longer than that between two calls
// (-step, pause). Of the notifications only read positions are kept.
func (a *actor) read() {
	for {
		m, err := a.ws.Read(time.Time{})
		if err != nil {
			a.err = err
			close(a.msgs)
			return
		}
		// Only replies are wanted: notifications never fill the buffer.
		var f struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(m, &f) != nil || f.ID == "" {
			a.noteCursor(m)
			continue
		}
		select {
		case a.msgs <- m:
		default: // a reply to a call that gave up long ago
		}
	}
}

// noteCursor keeps the read position of an activity notification (spec
// 4.6): the last one received for its user and room.
func (a *actor) noteCursor(m []byte) {
	var f struct {
		Method string `json:"method"`
		Params struct {
			RoomID string `json:"room_id"`
			From   struct {
				UserID string `json:"user_id"`
			} `json:"from"`
			ReadMessageID string `json:"read_message_id"`
		} `json:"params"`
	}
	if json.Unmarshal(m, &f) != nil || f.Method != "activity" || f.Params.ReadMessageID == "" {
		return
	}
	a.curMu.Lock()
	defer a.curMu.Unlock()
	if a.cursors == nil {
		a.cursors = map[cursorKey]string{}
	}
	a.cursors[cursorKey{f.Params.From.UserID, f.Params.RoomID}] = f.Params.ReadMessageID
}

// cursor is the user's own read position in a room, as this connection
// last received it; "" for none.
func (a *actor) cursor(room string) string {
	a.curMu.Lock()
	defer a.curMu.Unlock()
	return a.cursors[cursorKey{a.userID, room}]
}

// call sends a request and waits for its reply, skipping notifications.
func (a *actor) call(method string, params any) (json.RawMessage, error) {
	a.n++
	id := fmt.Sprintf("%s%d", a.prefix, a.n)
	b, err := json.Marshal(map[string]any{"method": method, "id": id, "params": params})
	if err != nil {
		return nil, err
	}
	if err := a.ws.Write(b); err != nil {
		return nil, fmt.Errorf("%s: %s: %w", a.name, method, err)
	}
	timer := time.NewTimer(callTimeout)
	defer timer.Stop()
	for {
		var m []byte
		select {
		case msg, ok := <-a.msgs:
			if !ok {
				return nil, fmt.Errorf("%s: %s: %w", a.name, method, a.err)
			}
			m = msg
		case <-timer.C:
			return nil, fmt.Errorf("%s: %s: no reply within %s", a.name, method, callTimeout)
		}
		var f struct {
			ID     string          `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *apronError     `json:"error"`
		}
		if json.Unmarshal(m, &f) != nil || f.ID != id {
			continue
		}
		if f.Error != nil {
			return nil, fmt.Errorf("%s: %s: %w", a.name, method, f.Error)
		}
		return f.Result, nil
	}
}

// signedIn reads `you.user_id` and `token` from an auth result.
func (a *actor) signedIn(res json.RawMessage) (token string, err error) {
	var r struct {
		You struct {
			UserID string `json:"user_id"`
		} `json:"you"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return "", err
	}
	if r.You.UserID == "" {
		return "", fmt.Errorf("%s: auth result without you.user_id", a.name)
	}
	a.userID = r.You.UserID
	if r.Token != "" && a.secret != nil {
		a.secret(r.Token)
	}
	return r.Token, nil
}

// guest signs in as a new guest with a display name, asking for userID
// when it is not empty (spec 3.2); the server may give another.
func (a *actor) guest(display, userID string) error {
	res, err := a.call("auth", withUserID(map[string]any{"scheme": "guest", "name": display}, userID))
	if err != nil {
		return err
	}
	_, err = a.signedIn(res)
	return err
}

// email signs in by email: it asks for a code, waits for code(addr) to
// return it (the test server writes it to its log), and approves. It
// returns the session token. A userID that is not empty goes with both
// requests (spec 3.2); the server may give another.
//
// A server limits how often it emails one address (aprond: once in
// 30 s), so a second sign-in with one address is refused with
// rate-limited (-32002, spec 1.1). email then waits the error's
// data.retry_after (30 s when it gives none) and asks again, at most
// emailTries times in all; a wait longer than maxEmailWait (aprond's
// hourly limit) fails at once. Either way the error is the server's,
// with why the runner stopped.
func (a *actor) email(addr, userID string, code func(addr string) (string, error)) (string, error) {
	for try := 1; ; try++ {
		_, err := a.call("auth", withUserID(map[string]any{"scheme": "email", "email": addr}, userID))
		if err == nil {
			break
		}
		var ae *apronError
		if !errors.As(err, &ae) || ae.Code != codeRateLimited {
			return "", err
		}
		if try == emailTries {
			return "", fmt.Errorf("%w (gave up after %d tries)", err, try)
		}
		d := ae.retryAfter(defaultEmailWait)
		if d > maxEmailWait {
			return "", fmt.Errorf("%w (not waiting %s: over %s)", err, d, maxEmailWait)
		}
		a.wait(d, ae.Message)
	}
	c, err := code(addr)
	if err != nil {
		return "", err
	}
	res, err := a.call("auth", withUserID(map[string]any{"scheme": "email", "token": c}, userID))
	if err != nil {
		return "", err
	}
	tok, err := a.signedIn(res)
	if err == nil && tok == "" {
		err = fmt.Errorf("%s: email sign-in returned no token", a.name)
	}
	return tok, err
}

// withUserID adds a requested user_id to auth params, when there is one.
func withUserID(p map[string]any, userID string) map[string]any {
	if userID != "" {
		p["user_id"] = userID
	}
	return p
}

const (
	codeRateLimited  = -32002 // spec 1.1: data.retry_after is a delay in seconds
	emailTries       = 3
	defaultEmailWait = 30 * time.Second // aprond's resend interval
	maxEmailWait     = time.Minute
)

// retryAfter is data.retry_after as a duration, rounded up to whole
// seconds (spec 1.1 allows a fraction), or def when the error carries
// no positive number of seconds there. A huge one stays huge (clamped),
// so a caller's limit still refuses it.
func (e *apronError) retryAfter(def time.Duration) time.Duration {
	var d struct {
		RetryAfter json.Number `json:"retry_after"`
	}
	if json.Unmarshal(e.Data, &d) != nil {
		return def
	}
	f, err := d.RetryAfter.Float64()
	if (err != nil && !math.IsInf(f, 1)) || !(f > 0) { // too big to parse is +Inf, clamped below
		return def
	}
	return time.Duration(min(math.Ceil(f), 1<<31)) * time.Second // clamped: no overflow
}

// wait pauses a sign-in for d, saying why through a.pause when set.
func (a *actor) wait(d time.Duration, why string) {
	if a.pause != nil {
		a.pause(d, why)
		return
	}
	time.Sleep(d)
}

// makeRoom creates a room with a title and returns its id.
func (a *actor) makeRoom(title string) (string, error) {
	res, err := a.call("room_set", map[string]any{"title": title})
	if err != nil {
		return "", err
	}
	var r struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(res, &r); err != nil || r.RoomID == "" {
		return "", fmt.Errorf("%s: room_set returned no room_id", a.name)
	}
	return r.RoomID, nil
}

// join adds userID (or a itself, when empty) to a room.
func (a *actor) join(room, userID string) error {
	p := map[string]any{"room_id": room}
	if userID != "" {
		p["user_id"] = userID
	}
	_, err := a.call("room_join", p)
	return err
}

// post sends a plain-text message to a room, mentioning the user ids
// (body.mentions: a mention in the text alone is none).
func (a *actor) post(room, text string, mentions ...string) error {
	body := map[string]any{"text": text}
	if len(mentions) > 0 {
		body["mentions"] = mentions
	}
	_, err := a.call("message", map[string]any{"room_id": room, "body": body})
	return err
}

// embed posts a message with one embed and no text. The address the server
// gives for the embed's content, if any (spec 4.8.3), is writeURL, else
// nil. It is a credential: no error shows it, and the token of each one in
// the answer is kept off published pages.
func (a *actor) embed(room string, embed map[string]any) (writeURL *url.URL, err error) {
	res, err := a.call("message", map[string]any{"room_id": room, "body": map[string]any{"text": "", "embeds": []any{embed}}})
	if err != nil {
		return nil, err
	}
	var r struct {
		Embeds []struct {
			WriteURL string `json:"write_url"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, fmt.Errorf("%s: message: %w", a.name, err)
	}
	for _, e := range r.Embeds {
		if e.WriteURL == "" {
			continue
		}
		u, err := url.Parse(e.WriteURL)
		if err != nil {
			return nil, fmt.Errorf("%s: the embed's write_url is not a URL", a.name)
		}
		if a.secret != nil {
			a.secret(u.Path[strings.LastIndexByte(u.Path, '/')+1:])
		}
		writeURL = u
	}
	if len(r.Embeds) > 1 {
		return nil, fmt.Errorf("%s: the server answered one embed with %d", a.name, len(r.Embeds))
	}
	return writeURL, nil
}

// share posts a message with one file (an upload embed, spec 4.8.4) and no
// text, and writes content as the file; nil leaves it pending. The server
// answers the write once the file is finished and the message sent again.
// mediaType is the content's type; "" leaves it to the server.
func (a *actor) share(room, title, mediaType string, content []byte) error {
	embed := map[string]any{"kind": "upload"}
	if title != "" {
		embed["title"] = title
	}
	u, err := a.embed(room, embed)
	if err != nil {
		return err
	}
	if u == nil {
		return fmt.Errorf("%s: the server gave no write_url for the file", a.name)
	}
	if content == nil {
		return nil
	}
	if u.Scheme != "http" || u.Host != a.host {
		return fmt.Errorf("%s: the file's write_url is not on the test server", a.name)
	}
	return a.write(u, mediaType, content)
}

// writeClient writes a shared file: straight to the test server, never
// through a proxy or on to where a redirect points.
var writeClient = &http.Client{
	Timeout:       callTimeout,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// write sends a file's content to its write URL (spec 4.8.3).
func (a *actor) write(u *url.URL, mediaType string, content []byte) error {
	req, err := http.NewRequest(http.MethodPut, u.String(), bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("%s: writing the file: the request can't be made", a.name)
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", mediaType)
	resp, err := writeClient.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err // without the URL
		}
		return fmt.Errorf("%s: writing the file: %w", a.name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		why, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10)) // a plain-text reason, if any
		return fmt.Errorf("%s: writing the file: %s: %s", a.name, resp.Status, strings.TrimSpace(string(why)))
	}
	return nil
}

// readRoom tells the server the user read a room up to its newest message
// (spec 4.6), or to the newest one whose text is upTo. The id is a
// message's: the room's latest_log_id may be another record's, such as a
// leave, which the server refuses. activity is a notification, so a
// refusal is not seen here: the check after the step is what shows that
// the read arrived.
func (a *actor) readRoom(room string, upTo *string) error {
	id, err := a.messageID(room, upTo)
	if err != nil {
		return err
	}
	return a.activity(room, "read_message_id", id)
}

// typing tells the server the user is typing in a room for a number of
// seconds, or with 0 that they stopped (spec 4.6): once, so nothing
// refreshes it. As with readRoom, a refusal is not seen here.
func (a *actor) typing(room string, seconds int) error {
	return a.activity(room, "typing", seconds)
}

// activity sends an activity notification with one field for a room, then
// makes a call on the same connection, which returns once the server has
// taken the notification.
func (a *actor) activity(room, field string, value any) error {
	b, err := json.Marshal(map[string]any{"method": "activity", "params": map[string]any{"room_id": room, field: value}})
	if err != nil {
		return err
	}
	if err := a.ws.Write(b); err != nil {
		return fmt.Errorf("%s: activity: %w", a.name, err)
	}
	_, err = a.call("history", map[string]any{"room_id": room, "limit": 1})
	return err
}

// messageID is the id of the message the room's newest record is of, or of
// the newest one that says text, among the room's last 100 records. An edit
// or a move is a new record and the old one stays in the page, so only a
// message's newest one counts, and not when it moved to another room.
func (a *actor) messageID(room string, text *string) (string, error) {
	res, err := a.call("history", map[string]any{"room_id": room, "limit": 100})
	if err != nil {
		return "", err
	}
	var h struct {
		Messages []struct {
			MessageID string `json:"message_id"`
			RoomID    string `json:"room_id"`
			Body      struct {
				Text string `json:"text"`
			} `json:"body"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, m := range slices.Backward(h.Messages) {
		if seen[m.MessageID] {
			continue
		}
		seen[m.MessageID] = true
		if m.RoomID != "" && m.RoomID != room {
			continue
		}
		if text == nil || m.Body.Text == *text {
			return m.MessageID, nil
		}
	}
	if text != nil {
		return "", fmt.Errorf("%s: no message %q among the room's last 100 records (joins, reactions and edits count)", a.name, *text)
	}
	return "", fmt.Errorf("%s: the room has no message to read", a.name)
}

func (a *actor) close() { a.ws.Close() }
