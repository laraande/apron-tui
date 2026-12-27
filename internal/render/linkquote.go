package render

import "github.com/laraande/apron-tui/internal/sanitize"

// The two rows of the quote of a linked message (slice M3.10m, brief
// docs/briefs/M3.10m.md; design §8.5, §9.2). They are no part of Body:
// the pane lays them out after it.

// QuoteHead is the first row: the quote's mark in the gutter column, which
// content cannot reach (S-M3), then head (the room, the author and the
// time), cut to o.Width, in the reply quote's style.
func QuoteHead(head sanitize.Safe, o Options) Line {
	g := o.glyphs()
	return cut(Line{spans: []span{{g.linked, attrGutter | attrReply}, {head.String(), attrReply}}}, o.width(), g.ellipsis)
}

// quoteIndent starts the second row: two blank cells, which no text can
// reach.
const quoteIndent = "  "

// QuoteText is the second row: the first line of r's text that has text, as
// the reply quote draws it (Reply.Text, Markdown and Link), ending in an
// ellipsis when the message has more, cut to o.Width; the ellipsis alone when
// what is read of it (replySourceLimit) is blank. A message without text shows
// labels, its embeds', one after the other. It reports false for one with
// neither.
func QuoteText(r Reply, labels []sanitize.Safe, o Options) (Line, bool) {
	g := o.glyphs()
	o.Addresses = nil // a quote's addresses are no links (M3.10l)
	o.labels = newLabels(r.Link)
	spans := []span{{quoteIndent, attrReply}}
	first, more := firstLine(r, o)
	for _, s := range first.spans {
		spans = append(spans, span{s.text, attrReply})
	}
	if len(first.spans) == 0 && !more {
		if len(labels) == 0 {
			return Line{}, false
		}
		for i, l := range labels {
			if i > 0 {
				spans = append(spans, span{" ", attrReply})
			}
			spans = append(spans, span{"[" + l.String() + "]", attrReply})
		}
	}
	if more {
		spans = append(spans, span{g.ellipsis, attrReply})
	}
	return cut(Line{spans: spans}, o.width(), g.ellipsis), true
}
