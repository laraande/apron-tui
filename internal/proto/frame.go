package proto

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"
)

// MaxFrameSize is the largest frame the client sends (§1: implementations
// SHOULD accept frames up to 256 KiB). Larger frames are not sent
// (docs/DESIGN.md §5.3). Reading allows more; the transport sets that limit.
const MaxFrameSize = 256 << 10

// Kind is the shape of a received frame (§1.1).
type Kind int

const (
	// KindNotification is a frame with a method. A server sends no
	// requests (§1.1 table), so a frame with a method and an id is
	// handled as a notification too (N27).
	KindNotification Kind = iota + 1
	// KindResponse is a reply to a request: an id and a result or an error.
	KindResponse
	// KindConnError is an error without an id: not a reply to a request
	// (§1.1). The server may close the connection after it.
	KindConnError
)

func (k Kind) String() string {
	switch k {
	case KindNotification:
		return "notification"
	case KindResponse:
		return "response"
	case KindConnError:
		return "conn-error"
	}
	return "invalid"
}

// Frame is one decoded frame. Params and Result are kept raw; decode them
// with the types of this package once the method is known.
type Frame struct {
	Kind   Kind
	Method string         // KindNotification
	ID     string         // KindResponse; also a notification's ignored id (N27)
	HasID  bool           // ID was present
	Params jsontext.Value // KindNotification; nil when absent
	Result jsontext.Value // KindResponse without error: always an object
	Error  *Error         // KindResponse with error, and KindConnError
}

// InvalidFrameError reports a frame that fits no shape of §1.1. ID is set
// when the frame carried a string id, so the request it answers can fail
// instead of waiting for a reply that will not come.
type InvalidFrameError struct {
	ID     string
	HasID  bool
	Reason string
}

func (e *InvalidFrameError) Error() string { return "proto: invalid frame: " + e.Reason }

type wireFrame struct {
	Method Opt[string]    `json:"method"`
	ID     Opt[string]    `json:"id"`
	Params jsontext.Value `json:"params,omitzero"`
	Result jsontext.Value `json:"result,omitzero"`
	Error  jsontext.Value `json:"error,omitzero"`
	// Every other member, "jsonrpc" included, is ignored (§1).
}

// decodeOpts is how every server value is decoded (N29): invalid UTF-8 and
// lone surrogate escapes become U+FFFD, and a duplicated member name below
// the envelope takes its last value. One odd string, which a JavaScript
// server emits for a lone surrogate in user text, must not lose a record or
// a history page. Raw values (params, ext) keep the original bytes.
var decodeOpts = json.JoinOptions(jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))

// envelope are the members that decide what a frame is (§1.1). A frame
// that repeats one is invalid (N29), so no two readers can disagree on
// whether it is a reply, or to which request.
var envelope = map[string]bool{"method": true, "id": true, "params": true, "result": true, "error": true}

// DecodeFrame decodes one received frame (§1, §1.1). Unknown members are
// ignored, "jsonrpc" among them (§1).
func DecodeFrame(b []byte) (Frame, error) {
	top := scanTop(b)
	if top.dup {
		return Frame{}, &InvalidFrameError{Reason: "duplicate envelope member"}
	}
	var w wireFrame
	if err := json.Unmarshal(b, &w, decodeOpts); err != nil {
		// A reply that is malformed anywhere still names its request, so
		// the request fails at once (N27). A frame with a method is never
		// a reply.
		inv := &InvalidFrameError{Reason: errReason(err)}
		if top.ids == 1 && !top.method {
			inv.ID, inv.HasID = top.id, true
		}
		return Frame{}, inv
	}
	f := Frame{}
	// N27: an id of null is read as no id, as in JSON-RPC 2.0, where a
	// reply that cannot name its request carries "id": null.
	if id, ok := w.ID.Get(); ok {
		f.ID, f.HasID = id, true
	}
	bad := func(reason string) (Frame, error) {
		return Frame{}, &InvalidFrameError{ID: f.ID, HasID: f.HasID, Reason: reason}
	}

	// N27: a method of null or "" reads as absent, like a null id.
	if m, ok := w.Method.Get(); ok && m != "" {
		params, ok := object(w.Params)
		if !ok {
			// The id of a frame with a method is ignored (N27), so this
			// fails no request.
			return Frame{}, &InvalidFrameError{Reason: "params is not an object"}
		}
		f.Kind, f.Method, f.Params = KindNotification, m, params
		return f, nil
	}

	var e *Error
	if len(w.Error) > 0 && w.Error.Kind() != 'n' {
		var we struct {
			Code    Opt[int64]     `json:"code"`
			Message jsontext.Value `json:"message"`
			Data    jsontext.Value `json:"data,omitzero"`
		}
		if err := json.Unmarshal(w.Error, &we, decodeOpts); err != nil {
			return bad("error object: " + errReason(err))
		}
		code, ok := we.Code.Get()
		if !ok {
			return bad("error without an integer code")
		}
		e = &Error{Code: code, Data: we.Data}
		// §1.1: clients identify an error by its code only, so a message
		// that is not a string is dropped, not the error.
		if we.Message.Kind() == '"' {
			_ = json.Unmarshal(we.Message, &e.Message, decodeOpts)
		}
	}
	result, resultOK := object(w.Result)
	switch {
	case f.HasID && e != nil:
		// N27: with both, the error wins: the request did not succeed
		// for sure, and its code is kept.
		f.Kind, f.Error = KindResponse, e
	case f.HasID:
		if !resultOK || result == nil {
			return bad("reply without a result object or error")
		}
		f.Kind, f.Result = KindResponse, result
	case e != nil:
		f.Kind, f.Error = KindConnError, e
	default:
		return bad("no method, id, or error")
	}
	return f, nil
}

type topLevel struct {
	id     string
	ids    int  // string ids seen
	method bool // a non-empty string method was seen
	dup    bool // an envelope member was repeated
}

// scanTop reads the top-level members of a frame, tolerating any problem
// below them. It stops at the first syntax error; what it saw before stands.
func scanTop(b []byte) topLevel {
	var t topLevel
	d := jsontext.NewDecoder(bytes.NewReader(b), decodeOpts)
	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '{' {
		return t
	}
	seen := map[string]bool{}
	for d.PeekKind() == '"' {
		name, err := d.ReadToken()
		if err != nil {
			return t
		}
		n := name.String()
		v, err := d.ReadValue()
		if err != nil {
			return t
		}
		if envelope[n] {
			t.dup = t.dup || seen[n]
			seen[n] = true
		}
		var str string
		if (n == "id" || n == "method") && v.Kind() == '"' && json.Unmarshal(v, &str, decodeOpts) == nil {
			if n == "id" {
				t.id, t.ids = str, t.ids+1
			} else if str != "" {
				t.method = true
			}
		}
	}
	return t
}

// object returns v when it is absent (nil) or an object; null reads as
// absent. ok is false for any other kind.
func object(v jsontext.Value) (jsontext.Value, bool) {
	switch {
	case len(v) == 0:
		return nil, true
	case v.Kind() == '{':
		return v, true
	case v.Kind() == 'n':
		return nil, true
	}
	return nil, false
}

// errReason shortens a decode error to a kind and an offset, never frame
// content.
func errReason(err error) string {
	// Not the JSON pointer: it can hold member names chosen by the server.
	var se *json.SemanticError
	if errors.As(err, &se) {
		return fmt.Sprintf("type mismatch at offset %d", se.ByteOffset)
	}
	var ue *jsontext.SyntacticError
	if errors.As(err, &ue) {
		return fmt.Sprintf("syntax error at offset %d", ue.ByteOffset)
	}
	return "malformed"
}

type outFrame struct {
	Method string `json:"method"`
	ID     string `json:"id,omitzero"`
	Params any    `json:"params,omitzero"`
}

// TooLargeError reports a frame that would exceed MaxFrameSize encoded.
type TooLargeError struct{ Size int }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("proto: frame of %d bytes exceeds %d", e.Size, MaxFrameSize)
}

// EncodeRequest encodes a request. The client never sends "jsonrpc" (§1).
// id must be non-empty (§1.1); params may be nil.
func EncodeRequest(id, method string, params any) ([]byte, error) {
	if id == "" {
		return nil, errors.New("proto: request without id")
	}
	return encode(outFrame{Method: method, ID: id, Params: params})
}

// EncodeNotification encodes a notification. With nil params, a ping is
// exactly {"method":"ping"} (§1).
func EncodeNotification(method string, params any) ([]byte, error) {
	return encode(outFrame{Method: method, Params: params})
}

func encode(f outFrame) ([]byte, error) {
	if f.Method == "" {
		return nil, errors.New("proto: frame without method")
	}
	if isNilParams(f.Params) {
		f.Params = nil // a typed nil is absent, so ping stays exact (§1)
	}
	// Deterministic: a retry of the same params encodes to the same bytes,
	// which Conn compares (§1.2).
	b, err := json.Marshal(f, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFrameSize {
		return nil, &TooLargeError{Size: len(b)}
	}
	return b, nil
}

func isNilParams(p any) bool {
	if p == nil {
		return true
	}
	switch v := reflect.ValueOf(p); v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
		return v.IsNil()
	}
	return false
}

// Error codes of §1.1. Clients identify an error by its code only.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeUnsupported    = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeDenied         = -32001
	CodeRetryAfter     = -32002
	CodeTooLarge       = -32003
)

var codeNames = map[int64]string{
	CodeParseError:     "parse_error",
	CodeInvalidRequest: "invalid_request",
	CodeUnsupported:    "unsupported",
	CodeInvalidParams:  "invalid_params",
	CodeInternalError:  "internal_error",
	CodeDenied:         "denied",
	CodeRetryAfter:     "retry_after",
	CodeTooLarge:       "too_large",
}

// Error is an error object (§1.1). Message and Data are server text:
// sanitize Message before showing it. Error() never includes them, so an
// error that reaches a log or the terminal by accident carries no
// server-controlled bytes.
type Error struct {
	Code    int64          `json:"code"`
	Message string         `json:"message"`
	Data    jsontext.Value `json:"data,omitzero"`
}

// Name returns the §1.1 name of the code, or "" for other codes.
func (e *Error) Name() string { return codeNames[e.Code] }

func (e *Error) Error() string {
	if n := e.Name(); n != "" {
		return fmt.Sprintf("apron: error/%s (%d)", n, e.Code)
	}
	return "apron: error " + strconv.FormatInt(e.Code, 10)
}

// DataInto decodes data into v when it is an object, and reports whether
// it did. Data is server text: what it holds is checked by the caller.
func (e *Error) DataInto(v any) bool {
	return len(e.Data) > 0 && e.Data.Kind() == '{' && json.Unmarshal(e.Data, v, decodeOpts) == nil
}

// RetryAfter returns data.retry_after (§1.1) when it is a finite,
// non-negative number of seconds. The caller clamps it (docs/DESIGN.md §9.8).
// The value is capped at the largest Duration.
func (e *Error) RetryAfter() (time.Duration, bool) {
	var d struct {
		RetryAfter Opt[float64] `json:"retry_after"`
	}
	if len(e.Data) == 0 || e.Data.Kind() != '{' || json.Unmarshal(e.Data, &d, decodeOpts) != nil {
		return 0, false
	}
	s, ok := d.RetryAfter.Get()
	if !ok || math.IsNaN(s) || s < 0 {
		return 0, false
	}
	if s >= float64(math.MaxInt64)/float64(time.Second) {
		return math.MaxInt64, true
	}
	return time.Duration(s * float64(time.Second)), true
}
