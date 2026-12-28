package proto

import (
	"crypto/rand"
	"errors"
	"strconv"
	"unicode"
	"unicode/utf8"
)

// NewRequestID returns a random request id, new for each operation, also
// after a restart (§1.2; §2.4 allows a random one): 128 bits from
// crypto/rand, base32 (docs/DESIGN.md §5.3).
func NewRequestID() string { return rand.Text() }

// LogID is a parsed log_id (§2.1): positive and below 2^53. Compare log_ids
// and message_ids as LogIDs, never as strings ("9" < "10").
type LogID int64

// MaxLogID is the greatest valid log_id (§2.1: below 2^53).
const MaxLogID LogID = 1<<53 - 1

var errLogID = errors.New("proto: log_id is not a decimal integer in [1, 2^53)")

// ParseLogID parses a log_id, message_id, or other value in log_id format
// (§2.1, §2.2). It accepts only ASCII digits: no sign, space, or exponent,
// and no leading zero (N28), so ParseLogID(s).String() == s and a string
// and its number are one key.
func ParseLogID(s string) (LogID, error) {
	if s == "" || len(s) > 16 || s[0] == '0' { // 2^53-1 has 16 digits
		return 0, errLogID
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errLogID
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 || n > uint64(MaxLogID) {
		return 0, errLogID
	}
	return LogID(n), nil
}

// String formats l as a log_id.
func (l LogID) String() string { return strconv.FormatInt(int64(l), 10) }

// ValidOpaqueID reports whether s may be a room_id or user_id (§2.4): not
// empty, valid UTF-8, and free of whitespace and control characters.
func ValidOpaqueID(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
