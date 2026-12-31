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

// Parts is what a message snapshot holds beside its place: whether its body
// has text, and its embeds (§3.5.1, §4.8), as far as they can be read
// (slice M4.2a8, docs/briefs/M4.2a8.md).
type Parts struct {
	// Text: the body has text, white space alone too, or holds something
	// that can't be read as text.
	Text bool
	// Embeds are the elements of body.embeds that could be read.
	Embeds []EmbedRef
	// Unread: the body, its embeds or one of them can't be read, so that the
	// list may lack one.
	Unread bool
}

// EmbedRef is one embed of a message as Parts reads it. ID and Kind are
// server text.
type EmbedRef struct {
	ID, Kind string
	// URL is the embed's url, and HasURL says that the member is there and
	// not null, whatever it holds.
	URL    string
	HasURL bool
}

// ReadParts reads the parts of the message snapshot raw, best effort: a
// repeated member takes its last value (N29), and what is of the wrong type
// is never read as absent: it sets Unread, and Text where it may be text.
func ReadParts(raw jsontext.Value) Parts {
	unread := Parts{Text: true, Unread: true}
	var m struct {
		Body jsontext.Value `json:"body"`
	}
	if Unmarshal(raw, &m) != nil {
		return unread
	}
	if absent(m.Body) {
		return Parts{}
	}
	var b struct {
		Text   jsontext.Value `json:"text"`
		Embeds jsontext.Value `json:"embeds"`
	}
	if m.Body.Kind() != '{' || Unmarshal(m.Body, &b) != nil {
		return unread
	}
	var p Parts
	if !absent(b.Text) {
		var text string
		if b.Text.Kind() != '"' || Unmarshal(b.Text, &text) != nil {
			p.Text, p.Unread = true, true
		}
		p.Text = p.Text || text != ""
	}
	if absent(b.Embeds) {
		return p
	}
	var list []jsontext.Value
	if b.Embeds.Kind() != '[' || Unmarshal(b.Embeds, &list) != nil {
		p.Unread = true
		return p
	}
	for _, raw := range list {
		var e struct {
			ID   jsontext.Value `json:"embed_id"`
			Kind jsontext.Value `json:"kind"`
			URL  jsontext.Value `json:"url"`
		}
		if raw.Kind() != '{' || Unmarshal(raw, &e) != nil ||
			!absent(e.ID) && e.ID.Kind() != '"' || !absent(e.Kind) && e.Kind.Kind() != '"' {
			p.Unread = true
			continue
		}
		p.Embeds = append(p.Embeds, EmbedRef{ID: StringOf(e.ID), Kind: StringOf(e.Kind), URL: StringOf(e.URL), HasURL: !absent(e.URL)})
	}
	return p
}

// absent reports a member that is not there, or null.
func absent(v jsontext.Value) bool { return len(v) == 0 || v.Kind() == 'n' }
