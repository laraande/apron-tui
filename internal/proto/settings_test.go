package proto

import (
	"encoding/json/jsontext"
	"testing"
)

// FuzzServerSettings: server.ext is server bytes (§4.13): reading
// read_cursors from it never panics, is false only with ext:settings, and
// only for a false (§4.6).
func FuzzServerSettings(f *testing.F) {
	for _, s := range []string{
		``, `null`, `false`, `[]`, `{}`, `{"settings":null}`, `{"settings":false}`,
		`{"settings":{"read_cursors":false}}`, `{"settings":{"read_cursors":true}}`,
		`{"settings":{"read_cursors":"false"}}`, `{"settings":{"read_cursors":0}}`,
		`{"settings":{"read_cursors":false,"read_cursors":true}}`, `{"settings":[`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, ext []byte) {
		s := &Server{Capabilities: []string{"ext:settings"}, Ext: jsontext.Value(ext)}
		var o struct {
			Settings struct {
				ReadCursors jsontext.Value `json:"read_cursors"`
			} `json:"settings"`
		}
		if !s.ReadCursors() {
			if Unmarshal(ext, &o) != nil || string(o.Settings.ReadCursors) != "false" {
				t.Errorf("off for %q", ext)
			}
		}
		s.Capabilities = nil
		if !s.ReadCursors() {
			t.Errorf("off without ext:settings for %q", ext)
		}
	})
}

// §4.6, §4.13: false only for a false read_cursors.
func TestServerReadCursors(t *testing.T) {
	for ext, want := range map[string]bool{
		`{"settings":{"read_cursors":false}}`:                    false,
		`{"settings":{"read_cursors":false,"other":1},"x":true}`: false,
		`{"settings":{"read_cursors":true}}`:                     true,
		`{"settings":{}}`:                                        true,
		``:                                                       true,
	} {
		s := &Server{Capabilities: []string{"ext:settings"}, Ext: jsontext.Value(ext)}
		if got := s.ReadCursors(); got != want {
			t.Errorf("%s: %v, want %v", ext, got, want)
		}
	}
}
