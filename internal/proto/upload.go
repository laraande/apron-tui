package proto

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"encoding/json/jsontext"
)

// The refusals of a file that the server's limits do not take (ext:media).
var (
	ErrUploadType     = errors.New("the server does not take this type of file")
	ErrUploadTooLarge = errors.New("the file is larger than the server takes")
)

// UploadTooLargeError is the refusal of a size over the limit that decides;
// it matches ErrUploadTooLarge.
type UploadTooLargeError struct{ Max int64 }

func (e *UploadTooLargeError) Error() string        { return ErrUploadTooLarge.Error() }
func (e *UploadTooLargeError) Is(target error) bool { return target == ErrUploadTooLarge }

// noLimit is the limit of a pattern that sets none.
const noLimit = math.MaxInt64

// UploadLimits are server.ext.media.upload (ext:media), read once. The zero
// value limits nothing.
type UploadLimits struct {
	closed   bool             // upload is an empty object: nothing is taken
	patterns map[string]int64 // lower-case pattern to its max_bytes; noLimit: none
}

// UploadLimits reads the server's limits on uploads: none where s lacks
// ext:media, or upload is missing or no object. A pattern that is no type,
// type/* or */* is passed over, limits that are no object or a max_bytes
// that is no number of 0 or more set none for their pattern, and of two
// patterns that differ only in case the smaller limit counts (N106). max_side
// is not read: the server scales.
func (s *Server) UploadLimits() UploadLimits {
	var l UploadLimits
	if !s.HasCapability("ext:media") {
		return l
	}
	v := s.Ext
	for _, name := range []string{"media", "upload"} {
		var o map[string]jsontext.Value
		if v.Kind() != '{' || Unmarshal(v, &o) != nil {
			return l
		}
		v = o[name]
	}
	var patterns map[string]jsontext.Value
	if v.Kind() != '{' || Unmarshal(v, &patterns) != nil {
		return l
	}
	if len(patterns) == 0 {
		l.closed = true
		return l
	}
	for pattern, limits := range patterns {
		p := strings.ToLower(pattern)
		if !isPattern(p) {
			continue
		}
		max := maxBytes(limits)
		if l.patterns == nil {
			l.patterns = map[string]int64{}
		}
		if old, ok := l.patterns[p]; !ok || max < old {
			l.patterns[p] = max
		}
	}
	return l
}

// maxBytes is the max_bytes of a pattern's limits, noLimit when they set none.
func maxBytes(limits jsontext.Value) int64 {
	var o map[string]jsontext.Value
	if limits.Kind() != '{' || Unmarshal(limits, &o) != nil {
		return noLimit
	}
	v := o["max_bytes"]
	if v.Kind() != '0' {
		return noLimit
	}
	// An error is a number too large for a float, which ParseFloat reads as
	// an infinity: no limit, or, negative, none either.
	n, err := strconv.ParseFloat(string(v), 64)
	if err != nil || n < 0 || n >= math.MaxInt64 {
		return noLimit
	}
	return int64(n)
}

// isPattern reports a lower-case type/subtype, type/* or */*.
func isPattern(p string) bool {
	t, sub, ok := strings.Cut(p, "/")
	switch {
	case !ok:
		return false
	case t == "*":
		return sub == "*"
	case !isToken(t):
		return false
	}
	return sub == "*" || isToken(sub)
}

// isToken reports a name of a media type or subtype (RFC 6838).
func isToken(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || strings.IndexByte("!#$&-^_.+", c) >= 0) {
			return false
		}
	}
	return s != ""
}

// Check says whether a file of that type and size fits the limits: nil, or
// ErrUploadType, or an error that matches ErrUploadTooLarge. The most
// specific pattern that matches the type decides, alone: the type, then
// type/*, then */*. contentType "" is a type not known (N105): only */*'s
// max_bytes, or an empty upload, refuses it.
func (l UploadLimits) Check(contentType string, size int64) error {
	switch {
	case l.closed:
		return ErrUploadType
	case l.patterns == nil:
		return nil
	}
	ct := strings.ToLower(contentType)
	keys := []string{"*/*"}
	if ct != "" {
		major, _, _ := strings.Cut(ct, "/")
		keys = []string{ct, major + "/*", "*/*"}
	}
	for _, k := range keys {
		if max, ok := l.patterns[k]; ok {
			if size > max {
				return &UploadTooLargeError{max}
			}
			return nil
		}
	}
	if ct == "" {
		return nil
	}
	return ErrUploadType
}
