package proto

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestParseLogID(t *testing.T) {
	ok := map[string]LogID{
		"1":                1,
		"1724803200042":    1724803200042,
		"9007199254740991": MaxLogID,
	}
	for s, want := range ok {
		got, err := ParseLogID(s)
		if err != nil || got != want {
			t.Errorf("ParseLogID(%q) = %d, %v; want %d", s, got, err, want)
		}
	}
	for _, s := range []string{
		"", "0", "00", "-1", "+1", " 1", "1 ", "1.0", "1e3", "0x10", "١", // Arabic-Indic one
		"9007199254740992", "18446744073709551616", "99999999999999999999999",
		"0100", "01", "00000000000000000001",
	} {
		if got, err := ParseLogID(s); err == nil {
			t.Errorf("ParseLogID(%q) = %d, want error", s, got)
		}
	}
	// Numeric, not string, order (wire README: "9" < "10").
	a, _ := ParseLogID("9")
	b, _ := ParseLogID("10")
	if !(a < b) {
		t.Error(`"9" must order before "10"`)
	}
	if MaxLogID.String() != "9007199254740991" {
		t.Error(MaxLogID.String())
	}
}

// N28: a log_id with a leading zero is invalid, so a string and its number
// are one key and String() gives back what the server sent.
func TestN28_LeadingZeroRejected(t *testing.T) {
	for _, s := range []string{"0100", "0", "01724803200042"} {
		if _, err := ParseLogID(s); err == nil {
			t.Errorf("ParseLogID(%q) accepted", s)
		}
	}
	for _, s := range []string{"100", "1724803200042", "9007199254740991"} {
		if l, err := ParseLogID(s); err != nil || l.String() != s {
			t.Errorf("ParseLogID(%q) = %v, %v", s, l, err)
		}
	}
}

func TestValidOpaqueID(t *testing.T) {
	for _, s := range []string{"general", "guest_1234", "ada@example.com", "@alice:matrix.org", "__proto__", "1724803399000", "ünï"} {
		if !ValidOpaqueID(s) {
			t.Errorf("ValidOpaqueID(%q) = false", s)
		}
	}
	for _, s := range []string{"", " ", "a b", "a\tb", "a\nb", "a\x1bb", "a\x7fb", "a\u0085b", "a\u00a0b", "a\u2028b", "\xff"} {
		if ValidOpaqueID(s) {
			t.Errorf("ValidOpaqueID(%q) = true", s)
		}
	}
}

func TestNewRequestID(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := NewRequestID()
		if len(id) != 26 || strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
			t.Fatalf("id %q is not 26 base32 characters", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func FuzzParseLogID(f *testing.F) {
	for _, s := range []string{"1", "0", "1724803200042", "9007199254740991", "9007199254740992", "-1", "0100", "1e3", " 1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		l, err := ParseLogID(s)
		if err != nil {
			return
		}
		if l < 1 || l > MaxLogID {
			t.Fatalf("ParseLogID(%q) = %d, out of range", s, l)
		}
		if l.String() != s {
			t.Fatalf("ParseLogID(%q).String() = %q", s, l.String())
		}
		if again, err := ParseLogID(l.String()); err != nil || again != l {
			t.Fatalf("round trip of %d: %d, %v", l, again, err)
		}
	})
}

func FuzzValidOpaqueID(f *testing.F) {
	for _, s := range []string{"general", "", "a b", "a\x1bb", "\xff", "ada@example.com", "a\u0085b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !ValidOpaqueID(s) {
			return
		}
		if s == "" || !utf8.ValidString(s) {
			t.Fatalf("accepted %q", s)
		}
		for _, r := range s {
			if unicode.IsSpace(r) || unicode.IsControl(r) {
				t.Fatalf("accepted %q with %U", s, r)
			}
		}
	})
}
