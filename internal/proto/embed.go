package proto

import "encoding/json/jsontext"

// Embed is what the client reads of any embed (§4.8), as sent.
type Embed struct {
	Kind, Title, URL string
	OG               jsontext.Value // §4.8.1, nil when absent
}

// ReadEmbed reads an embed's kind, title and url, best effort: a member
// that is missing or of the wrong type is empty and loses none of the
// others, a repeated one takes its last value (N29), and what is no object
// is an embed with nothing in it. Every place that needs only their values
// asks it; ui's streams (edit.go) decodes an embed itself, since it needs
// to know whether url and output are there at all.
func ReadEmbed(raw jsontext.Value) Embed {
	var m struct {
		Kind  jsontext.Value `json:"kind"`
		Title jsontext.Value `json:"title"`
		URL   jsontext.Value `json:"url"`
		OG    jsontext.Value `json:"og"`
	}
	if Unmarshal(raw, &m) != nil {
		return Embed{}
	}
	return Embed{Kind: StringOf(m.Kind), Title: StringOf(m.Title), URL: StringOf(m.URL), OG: m.OG}
}

// StringOf is raw's string, "" when raw is absent or not a string.
func StringOf(raw jsontext.Value) string {
	var s string
	if len(raw) == 0 || Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}
