package proto

import (
	"slices"
	"testing"

	"encoding/json/jsontext"
)

// M3.12d, B4: the list is read only with ext:media; a missing or misshapen
// ext, media or origins is an empty list, and an entry that is no string
// leaves the others.
func TestServerMediaOrigins(t *testing.T) {
	const listed = `{"media":{"origins":["https://a.example","https://b.example"]}}`
	both := []string{"https://a.example", "https://b.example"}
	for _, tc := range []struct {
		caps []string
		ext  string
		want []string
	}{
		{[]string{"ext:media"}, listed, both},
		{nil, listed, nil},
		{[]string{"ext:settings"}, listed, nil},
		{[]string{"ext:media"}, ``, nil},
		{[]string{"ext:media"}, `null`, nil},
		{[]string{"ext:media"}, `[]`, nil},
		{[]string{"ext:media"}, `"media"`, nil},
		{[]string{"ext:media"}, `{}`, nil},
		{[]string{"ext:media"}, `{"media":null}`, nil},
		{[]string{"ext:media"}, `{"media":["https://a.example"]}`, nil},
		{[]string{"ext:media"}, `{"media":{}}`, nil},
		{[]string{"ext:media"}, `{"media":{"origins":null}}`, nil},
		{[]string{"ext:media"}, `{"media":{"origins":"https://a.example"}}`, nil},
		{[]string{"ext:media"}, `{"media":{"origins":{"0":"https://a.example"}}}`, nil},
		{[]string{"ext:media"}, `{"media":{"origins":[1,"https://a.example",null,{},[],true,"https://b.example"]}}`, both},
	} {
		s := Server{Capabilities: tc.caps, Ext: jsontext.Value(tc.ext)}
		if got := s.MediaOrigins(); !slices.Equal(got, tc.want) {
			t.Errorf("%v %s: %q, want %q", tc.caps, tc.ext, got, tc.want)
		}
	}
}

func FuzzServerMediaOrigins(f *testing.F) {
	for _, s := range []string{
		`{"media":{"origins":["https://a.example",1]}}`, `{"media":{"origins":{}}}`,
		`{"media":[]}`, `null`, ``, `{`, `{"media":{"origins":["\ud800"]}}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, ext []byte) {
		s := Server{Capabilities: []string{"ext:media"}, Ext: jsontext.Value(ext)}
		if len(s.MediaOrigins()) > len(ext) {
			t.Fatalf("more entries than bytes in %q", ext)
		}
	})
}
