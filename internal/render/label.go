package render

import (
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Short labels for links (slice M3.10f, docs/briefs/M3.10f.md; design
// §9.3): the pane draws a label in place of the address of a link it
// follows itself. A label is only drawing: what a message's links are, what
// is compared and measured, and what is copied use the address.

// LinkLabel is the lookup render asks about a link it draws: the label
// that takes the address's place, or none. l.Text() is the address as
// drawn. It is asked at most once for each different address in a render
// (B13).
type LinkLabel func(l sanitize.Link) (label sanitize.Safe, ok bool)

// linkAddress is a link as labels tell links apart: its address as drawn,
// and whether its host was changed to ASCII, which gets no label.
type linkAddress struct {
	text    string
	changed bool
}

// labels is a LinkLabel made ready for one render. A nil one labels
// nothing.
type labels struct {
	look  LinkLabel
	asked map[linkAddress]bool // the answer for each address asked
	text  map[string]string    // the label of each address that has one
}

func newLabels(look LinkLabel) *labels {
	if look == nil {
		return nil
	}
	return &labels{look: look, asked: map[linkAddress]bool{}, text: map[string]string{}}
}

// has reports a link that is drawn as a label.
func (c *labels) has(l sanitize.Link) bool {
	if c == nil {
		return false
	}
	k := linkAddress{l.Text().String(), sanitize.HostChanged(l)}
	if ok, done := c.asked[k]; done {
		return ok
	}
	label, ok := c.look(l)
	c.asked[k] = ok
	if ok {
		c.text[k.text] = label.String()
	}
	return ok
}

// relabel puts each label in place of its address in spans, which it
// changes and returns. It runs where spans are measured and wrapped, after
// everything that reads a link's drawing.
func (o Options) relabel(spans []span) []span {
	if o.labels == nil {
		return spans
	}
	for i := range spans {
		if spans[i].attr&attrLabel != 0 {
			spans[i].text = o.labels.text[spans[i].text]
		}
	}
	return spans
}
