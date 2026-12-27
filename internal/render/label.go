package render

import (
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Short labels for links (slice M3.10f, docs/briefs/M3.10f.md; design
// §9.3): the pane draws a label in place of the address of an Apron link
// to a joined room. A label is only drawing: what a message's links are, what
// is compared and measured, and what is copied use the address.

// LinkLabel is the lookup render asks about a link it draws: the label
// that takes the address's place, or none. l.Text() is the address as
// drawn. Each is asked at most once for each different address in a render
// (B13): a message's for its text, its reply's (Reply.Link) for the quote.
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

// relabel puts each label in place of its address in spans, and each room's
// title in place of its `#room_id` (M3.10g, B1), which it changes and
// returns. It runs where spans are measured and wrapped, after everything
// that reads a link's or a token's drawing.
func (o Options) relabel(spans []span) []span {
	for i := range spans {
		switch a := spans[i].attr; {
		case a&attrLabel != 0 && o.labels != nil:
			spans[i].text = o.labels.text[spans[i].text]
		case a&attrTitle != 0 && o.men != nil:
			if t, ok := o.men.titled[spans[i].text]; ok {
				spans[i].text = t
			}
		}
	}
	return spans
}
