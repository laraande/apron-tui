package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"
)

// Core methods (§1.1). Capabilities add others; they are defined with the
// code that uses them.
const (
	MethodServer  = "server"
	MethodAuth    = "auth"
	MethodMe      = "me"
	MethodUser    = "user"
	MethodMessage = "message"
	MethodPing    = "ping"
	MethodPong    = "pong"
	MethodStatus  = "status" // §4.5.3: mutes
	// MethodActivity is the typing and read markers notification (§4.6).
	MethodActivity = "activity"
	// MethodCommand is §4.1's request (capability command).
	MethodCommand = "command"
)

// Server is the params of a server frame (§3.1). Each one fully replaces
// the previous one on its connection.
type Server struct {
	Apron        int                       `json:"apron"`
	Auth         []string                  `json:"auth"`
	Agent        string                    `json:"agent,omitzero"`
	Capabilities []string                  `json:"capabilities,omitzero"`
	Welcome      string                    `json:"welcome,omitzero"`
	Signup       Opt[[]string]             `json:"signup,omitzero"` // absent: same as Auth
	Labels       map[string]jsontext.Value `json:"labels,omitzero"` // read with Label
	Ping         float64                   `json:"ping,omitzero"`   // seconds; the client clamps it
	Title        string                    `json:"title,omitzero"`
	Description  string                    `json:"description,omitzero"`
	Avatar       string                    `json:"avatar,omitzero"`
	Status       []string                  `json:"status,omitzero"` // capability status (§4.5.1)
	Push         jsontext.Value            `json:"push,omitzero"`   // §4.9; not used
	Ext          jsontext.Value            `json:"ext,omitzero"`    // §4.13; read only with its ext: capability
}

// HasCapability reports whether s lists capability c (§4). Use only the
// latest server frame.
func (s *Server) HasCapability(c string) bool {
	for _, x := range s.Capabilities {
		if x == c {
			return true
		}
	}
	return false
}

// Label returns the label of a scheme (§3.2), if it is a string. §3.1 types
// labels only as an object, so other values are ignored, not an error that
// would reject the whole server frame (§1).
func (s *Server) Label(scheme string) (string, bool) {
	v, ok := s.Labels[scheme]
	if !ok || v.Kind() != '"' {
		return "", false
	}
	var l string
	if json.Unmarshal(v, &l, decodeOpts) != nil {
		return "", false
	}
	return l, true
}

// SignupSchemes returns server.signup, or server.auth when signup is absent
// (§3.1, §3.2).
func (s *Server) SignupSchemes() []string {
	if v, ok := s.Signup.Get(); ok {
		return v
	}
	return s.Auth
}

// Auth is the params of an auth request (§3.2). The page sign-in fields
// are those of a webauthn begin and a finish with a code (§4.10, §4.10.1)
// and of external (§4.12); the email fields and ext arrive with the code
// that uses them.
type Auth struct {
	Scheme string `json:"scheme"`
	Name   string `json:"name,omitzero"`
	UserID string `json:"user_id,omitzero"`
	Agent  string `json:"agent,omitzero"`
	Token  string `json:"token,omitzero"` // never logged (CLAUDE.md security rules)

	Action       string `json:"action,omitzero"` // webauthn: login or register
	Step         string `json:"step,omitzero"`   // webauthn: begin or finish
	Code         string `json:"code,omitzero"`
	CodeVerifier string `json:"code_verifier,omitzero"` // never logged
	RedirectURI  string `json:"redirect_uri,omitzero"`
	ClientID     string `json:"client_id,omitzero"`
}

// AuthResult is the result of auth (§3.2). You is absent when nothing was
// authenticated, such as a webauthn or external begin step.
type AuthResult struct {
	You         *User          `json:"you,omitzero"`
	Token       string         `json:"token,omitzero"` // save the latest (§3.2.1); never logged
	ChallengeID string         `json:"challenge_id,omitzero"`
	PublicKey   jsontext.Value `json:"public_key,omitzero"`
	External    jsontext.Value `json:"external,omitzero"` // §4.12.1
}

// User is a user object (§3.3). Presence matters: a current object that is
// not complete merges field by field, an empty value clears, and null is an
// ordinary value (§3.3.1).
type User struct {
	UserID string         `json:"user_id,omitzero"` // empty only in "new": {} (§3.3.3)
	Name   Opt[string]    `json:"name,omitzero"`
	Avatar Opt[string]    `json:"avatar,omitzero"`
	Roles  Opt[[]string]  `json:"roles,omitzero"`
	Status Opt[string]    `json:"status,omitzero"` // capability status (§4.5.2)
	Seen   Opt[string]    `json:"seen,omitzero"`   // log_id format
	Ext    jsontext.Value `json:"ext,omitzero"`
}

// UserNotice is the params of a user notification (§3.3.3). New with an
// empty UserID ("new": {}) and Old set means that the server removed the
// account of Old.UserID.
type UserNotice struct {
	You *User `json:"you,omitzero"`
	New *User `json:"new,omitzero"`
	Old *User `json:"old,omitzero"`
}

// Activity is the params of an activity notification from the server
// (§4.6). Of from only the user_id and the name are read. The values that
// may be of another shape are kept raw, so that none of them drops the
// cursor or the typing beside it: read them with Cursor, TypingSeconds
// and FromName.
type Activity struct {
	RoomID string `json:"room_id,omitzero"`
	From   *struct {
		UserID string         `json:"user_id,omitzero"`
		Name   jsontext.Value `json:"name,omitzero"`
	} `json:"from,omitzero"`
	ReadMessageID jsontext.Value `json:"read_message_id,omitzero"`
	Typing        jsontext.Value `json:"typing,omitzero"`
}

// Cursor is read_message_id, "" when it is absent or no string.
func (a *Activity) Cursor() string { return stringValue(a.ReadMessageID) }

// FromName is from's name, "" when it has none or it is no string.
func (a *Activity) FromName() string {
	if a.From == nil {
		return ""
	}
	return stringValue(a.From.Name)
}

// TypingSeconds is the seconds typing says, and whether it is a number of
// 0 or more: anything else is as no typing (§4.6, N190). A number past what a
// float64 holds is +Inf, which the reader clamps.
func (a *Activity) TypingSeconds() (float64, bool) {
	if a.Typing.Kind() != '0' {
		return 0, false
	}
	// Out of range, ParseFloat gives ±Inf or 0 with its error: each is
	// the number's value here.
	n, _ := strconv.ParseFloat(string(a.Typing), 64)
	return n, n >= 0
}

// stringValue is v's string, "" when v is no JSON string.
func stringValue(v jsontext.Value) string {
	var s string
	if v.Kind() != '"' || Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

// ReadCursor is the params of the activity notification a client sends for
// a read position (§4.6).
type ReadCursor struct {
	RoomID        string `json:"room_id"`
	ReadMessageID string `json:"read_message_id"`
}

// TypingNotice is the params of the activity notification a client sends
// while its user writes: Typing is in seconds, 0 to stop (§4.6).
type TypingNotice struct {
	RoomID string `json:"room_id"`
	Typing int    `json:"typing"`
}

// ReadCursors reports whether s takes read cursors: false only when it
// lists ext:settings and server.ext.settings.read_cursors is false (§4.6,
// §4.13). A missing or malformed value counts as true.
func (s *Server) ReadCursors() bool {
	if !s.HasCapability("ext:settings") {
		return true
	}
	v := s.Ext
	for _, name := range []string{"settings", "read_cursors"} {
		var o map[string]jsontext.Value
		if Unmarshal(v, &o) != nil {
			return true
		}
		v = o[name]
	}
	return string(v) != "false"
}

// MediaOrigins are the strings of server.ext.media.origins (ext:media), the
// other addresses that serve the server's media: none where s lacks the
// capability or a member is missing or has another shape. An entry that is no
// string is left out. Which entries count is internal/safeget's to say.
func (s *Server) MediaOrigins() []string {
	if !s.HasCapability("ext:media") {
		return nil
	}
	v := s.Ext
	for _, name := range []string{"media", "origins"} {
		var o map[string]jsontext.Value
		if Unmarshal(v, &o) != nil {
			return nil
		}
		v = o[name]
	}
	var list []jsontext.Value
	if Unmarshal(v, &list) != nil {
		return nil
	}
	var out []string
	for _, e := range list {
		var entry string
		if e.Kind() == '"' && Unmarshal(e, &entry) == nil {
			out = append(out, entry)
		}
	}
	return out
}

// Me is the params of a me request (§3.3.2). An empty value clears a field.
type Me struct {
	Name   Opt[string] `json:"name,omitzero"`
	Avatar Opt[string] `json:"avatar,omitzero"`
}

// MeResult is the result of me (§3.3.2).
type MeResult struct {
	You *User `json:"you,omitzero"`
}

// Message is a message (§3.5): a snapshot from the server, a request from
// the client, or an embedded reply_to. A snapshot is complete: every field
// that it lacks is absent from the message (§2.3).
//
// Known limit: null in from, body, room_id, or reply_to reads as absent,
// and unknown members of from are dropped. deleted and ext keep null. A
// store that must project a snapshot exactly keeps the raw record too.
type Message struct {
	MessageID  string         `json:"message_id,omitzero"` // absent on transient notices (§3.5.3)
	LogID      string         `json:"log_id,omitzero"`
	RoomID     string         `json:"room_id,omitzero"`
	From       *User          `json:"from,omitzero"`
	Body       *Body          `json:"body,omitzero"` // absent on tombstones
	ReplyTo    *Message       `json:"reply_to,omitzero"`
	PrevLogID  string         `json:"prev_log_id,omitzero"`
	PrevRoomID string         `json:"prev_room_id,omitzero"`
	Deleted    Opt[bool]      `json:"deleted,omitzero"`
	Ext        jsontext.Value `json:"ext,omitzero"`
}

// Transient reports whether m is a transient notice: shown, never
// installed (§3.5.3). An empty or null message_id counts as absent.
func (m *Message) Transient() bool { return m.MessageID == "" }

// Body is a message body (§3.5). Members this client does not know are kept
// in Unknown and written back with their values, so a save keeps them (wire
// fixtures, "What a conforming client sends"). Unknown and Embeds keep the
// bytes as received, and decoding allows what no request may hold (N29): a
// lone surrogate escape, invalid UTF-8, a repeated member name. With one of
// these in Unknown or Embeds, json.Marshal fails rather than change or drop
// the member, so no edit or move is built from the body (readSnap in
// internal/client). In the other members decoding has replaced them already
// (N29), and the body encodes.
type Body struct {
	Text     Opt[string]           `json:"text,omitzero"`
	Format   Opt[string]           `json:"format,omitzero"`
	Mentions Opt[[]string]         `json:"mentions,omitzero"`
	Embeds   Opt[[]jsontext.Value] `json:"embeds,omitzero"` // §4.8, decoded where used
	Unknown  jsontext.Value        `json:",embed"`
}

// MessageResult is the result of message (§3.5.1).
type MessageResult struct {
	MessageID string `json:"message_id"`
	// Embeds are the new embeds that take a write, in the request's order
	// (§4.8.3).
	Embeds WriteEmbeds `json:"embeds,omitzero"`
}

// WriteEmbed is one entry of a result's embeds. WriteURL is a credential:
// never logged, printed or put in an error.
type WriteEmbed struct {
	ID, Kind, WriteURL string
}

// WriteEmbeds reads a result's embeds as far as they can be read: an entry
// that is no object, or a member of another shape, is empty, and a list that
// is no array has no entry. So the result still gives its message_id.
type WriteEmbeds []WriteEmbed

// UnmarshalJSON reads the list; it fails for no value.
func (w *WriteEmbeds) UnmarshalJSON(b []byte) error {
	*w = nil
	var list []jsontext.Value
	if Unmarshal(b, &list) != nil {
		return nil
	}
	for _, e := range list {
		var m struct {
			ID       jsontext.Value `json:"embed_id"`
			Kind     jsontext.Value `json:"kind"`
			WriteURL jsontext.Value `json:"write_url"`
		}
		if Unmarshal(e, &m) != nil {
			m.ID, m.Kind, m.WriteURL = nil, nil, nil
		}
		*w = append(*w, WriteEmbed{ID: StringOf(m.ID), Kind: StringOf(m.Kind), WriteURL: StringOf(m.WriteURL)})
	}
	return nil
}

// DecodeParams decodes a notification's params into T. Absent params decode
// as an empty object.
func DecodeParams[T any](f Frame) (T, error) {
	return decodeObject[T](f.Params, "params") // not f.Method: server text
}

// DecodeResult decodes a reply's result into T.
func DecodeResult[T any](result jsontext.Value) (T, error) {
	return decodeObject[T](result, "result")
}

func decodeObject[T any](v jsontext.Value, what string) (T, error) {
	var t T
	if len(v) == 0 {
		v = jsontext.Value("{}")
	}
	if err := json.Unmarshal(v, &t, decodeOpts); err != nil {
		return t, fmt.Errorf("proto: %s: %s", what, errReason(err))
	}
	return t, nil
}
