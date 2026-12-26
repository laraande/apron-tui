package proto

import (
	"encoding/json/jsontext"
	"testing"
)

// §4.8.1, §4.8.4, N29: a member of the wrong type, before or after the
// others, loses none of them, and a repeated one takes its last value.
func TestReadEmbed(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want Embed
	}{
		{`{"kind":"upload","title":"a","url":"u","og":{"title":"t"},"embed_id":"e"}`, Embed{"upload", "a", "u", jsontext.Value(`{"title":"t"}`)}},
		{`{"title":5,"url":[],"kind":"upload","og":7}`, Embed{Kind: "upload", OG: jsontext.Value(`7`)}},
		{`{"kind":1,"kind":"upload"}`, Embed{Kind: "upload"}},
		{`{"kind":"upload","kind":1}`, Embed{}},
		{`{"kind":null,"title":"a"}`, Embed{Title: "a"}},
		{`{"KIND":"upload"}`, Embed{}},
		{`[1]`, Embed{}}, {`"upload"`, Embed{}}, {`null`, Embed{}}, {`{"kind":"upload"`, Embed{}}, {``, Embed{}},
	} {
		got := ReadEmbed(jsontext.Value(c.raw))
		if got.Kind != c.want.Kind || got.Title != c.want.Title || got.URL != c.want.URL || string(got.OG) != string(c.want.OG) {
			t.Errorf("%s: got %+v, want %+v", c.raw, got, c.want)
		}
	}
}
