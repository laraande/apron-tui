package notify

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestCopy(t *testing.T) {
	var b bytes.Buffer
	text := "https://chat.example/passkey?x=\x07\x1b\\\u009c"
	if err := Copy(&b, text); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	if !strings.HasPrefix(s, "\x1b]52;c;") || !strings.HasSuffix(s, "\x07") {
		t.Fatalf("sequence %q", s)
	}
	payload := strings.TrimSuffix(strings.TrimPrefix(s, "\x1b]52;c;"), "\x07")
	if strings.ContainsAny(payload, "\x07\x1b\u009c") {
		t.Errorf("payload can end the sequence: %q", payload)
	}
	got, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || string(got) != text {
		t.Errorf("payload %q decodes to %q, %v", payload, got, err)
	}
}

func TestCopyTooLarge(t *testing.T) {
	var b bytes.Buffer
	if err := Copy(&b, strings.Repeat("a", MaxCopy+1)); !errors.Is(err, ErrTooLarge) || b.Len() != 0 {
		t.Errorf("Copy: %v, wrote %d bytes", err, b.Len())
	}
	if err := Copy(&b, strings.Repeat("a", MaxCopy)); err != nil {
		t.Errorf("exactly MaxCopy: %v", err)
	}
}
