package ui

import (
	"encoding/json/jsontext"
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// maxFileDesc bounds a file's description, in cells (M3.12a, B10).
const maxFileDesc = 1024

// embed is what the client reads of an embed (§4.8.1, §4.8.4), as sent.
// A member that is missing or of the wrong type is its zero value, and
// loses none of the others (M3.12a, B14).
type embed struct {
	kind, title, url string
	// ogTitle and desc are og.title and og.description; media is the type
	// of og.video, else og.audio, or that word where it names none (B3).
	ogTitle, desc, media string
	// image is og.image.url, the server's preview, and id embed_id
	// (M3.12c2). N205: the image's alt and type are not read.
	image, id string
	// size is og.image's width and height, zero unless both are whole
	// numbers from 1 up: it keeps a picture's rows free (M4.3b, B6).
	size image.Point
}

// readEmbed reads raw, best effort: what is not an object is an embed with
// nothing in it.
func readEmbed(raw jsontext.Value) embed {
	p := proto.ReadEmbed(raw)
	var og struct {
		Title jsontext.Value `json:"title"`
		Desc  jsontext.Value `json:"description"`
		Video jsontext.Value `json:"video"`
		Audio jsontext.Value `json:"audio"`
		Image jsontext.Value `json:"image"`
	}
	_ = proto.Unmarshal(p.OG, &og) // absent or no object: nothing in it
	var img struct {
		URL    jsontext.Value `json:"url"`
		Width  jsontext.Value `json:"width"`
		Height jsontext.Value `json:"height"`
	}
	_ = proto.Unmarshal(og.Image, &img)
	var own struct {
		ID jsontext.Value `json:"embed_id"`
	}
	_ = proto.Unmarshal(raw, &own)
	return embed{
		image: proto.StringOf(img.URL), id: proto.StringOf(own.ID),
		size: statedSize(img.Width, img.Height),
		kind: p.Kind, title: p.Title, url: p.URL,
		ogTitle: proto.StringOf(og.Title), desc: proto.StringOf(og.Desc),
		media: mediaType(og.Video, og.Audio),
	}
}

// statedSize is the size w and h state, zero unless both are whole numbers
// from 1 up that fit an int (N205); one written with a point or an exponent
// counts up to 2^53, where a float64 tells the whole numbers apart.
func statedSize(w, h jsontext.Value) image.Point {
	whole := func(v jsontext.Value) int {
		if v.Kind() != '0' {
			return 0
		}
		if n, err := strconv.Atoi(string(v)); err == nil {
			return max(n, 0)
		}
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil || f < 1 || f > 1<<53 || f != math.Trunc(f) {
			return 0
		}
		return int(f)
	}
	if size := image.Pt(whole(w), whole(h)); size.X > 0 && size.Y > 0 {
		return size
	}
	return image.Point{}
}

// mediaType is the type of video, else of audio, the first that is an
// object, or its word where it names none (B3). N200: it is shown as the
// file's own.
func mediaType(video, audio jsontext.Value) string {
	word, raw := "video", video
	if raw.Kind() != '{' {
		word, raw = "audio", audio
	}
	if raw.Kind() != '{' {
		return ""
	}
	var m struct {
		Type jsontext.Value `json:"type"`
	}
	_ = proto.Unmarshal(raw, &m)
	if t := proto.StringOf(m.Type); sanitize.Visible(sanitize.Ident(t).String()) {
		return t
	}
	return word
}

// embeds are a body's embeds, in order.
func embeds(b *proto.Body) []embed {
	if b == nil {
		return nil
	}
	raws, _ := b.Embeds.Get()
	out := make([]embed, len(raws))
	for i, raw := range raws {
		out[i] = readEmbed(raw)
	}
	return out
}

// label names an embed that is not drawn: `kind: title` (§3.5.2: a
// labelled fallback; the other embeds are M4).
func (e embed) label() sanitize.Safe {
	label := sanitize.Ident(e.kind).String()
	if label == "" {
		label = "embed"
	}
	if t := sanitize.Ident(e.title).String(); t != "" {
		label += ": " + t
	}
	return sanitize.Line(label)
}

// embedLabels name all of a body's embeds, files too, for the places that
// are one line (M3.12a, B11).
func embedLabels(b *proto.Body) []sanitize.Safe {
	var out []sanitize.Safe
	for _, e := range embeds(b) {
		out = append(out, e.label())
	}
	return out
}

// embedRows is a body's embeds as the message pane draws them: a card for
// each shared file, a label for each other (M3.12a, B7).
func embedRows(b *proto.Body) (labels []sanitize.Safe, cards []render.Card) {
	for _, e := range embeds(b) {
		if e.kind != "upload" {
			labels = append(labels, e.label())
			continue
		}
		c := e.card()
		c.After = len(labels)
		cards = append(cards, c)
	}
	return labels, cards
}

// rawName is the string sent that names a shared file: title, else
// og.title, the first that shows something (M3.12a, B2); "" for neither.
// N200: title wins where the two differ.
func (e embed) rawName() string {
	for _, s := range []string{e.title, e.ogTitle} {
		if sanitize.Visible(sanitize.Ident(s).String()) {
			return s
		}
	}
	return ""
}

// name is rawName as it is shown; the zero Safe for none (B13).
func (e embed) name() sanitize.Safe { return sanitize.Ident(e.rawName()) }

// link is a shared file's address as `o` lists it, and whether there is
// one. N194: an address of white space only is none, as a pending
// upload's (§4.8.4). The card's hint and the `o` view both ask here (B4).
func (e embed) link() (sanitize.Link, bool) {
	if e.url == "" {
		return sanitize.Link{}, false
	}
	l := sanitize.URL(e.url)
	return l, strings.TrimSpace(l.Text().String()) != ""
}

// card is e, an `upload`, as a file card.
func (e embed) card() render.Card {
	title := e.rawName()
	if title == "" {
		title = "file"
	}
	c := render.Card{Title: sanitize.Ident(title), Type: sanitize.Ident(e.media)}
	// B6: no description that shows nothing or says what the title says.
	d := sanitize.LineCells(e.desc, maxFileDesc)
	if d.String() != "" && sanitize.IdentCells(e.desc, maxFileDesc) != sanitize.IdentCells(title, maxFileDesc) {
		c.Desc = d
	}
	_, finished := e.link()
	c.Pending = !finished // N200: og may be there already
	return c
}
