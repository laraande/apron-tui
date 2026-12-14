// Package render turns message text into styled lines that fit a width
// (docs/DESIGN.md §8.5, §10.1).
//
// Markdown is parsed with goldmark, without its raw HTML parsers, and drawn
// by this package's own renderer: a soft line break is a hard break (§3.5.2),
// links are `text <url>`, and every leaf that is written goes through
// [sanitize.Block] after goldmark has resolved entities and escapes, so that
// `&#27;` cannot become a live ESC (design §9.1); with
// [Options.Placeholders], through [sanitize.BlockShown], which shows what
// Block removes. Plain text, and markdown
// over [MaxMarkdownBytes], is shown as written. In both, every URL is drawn
// as [sanitize.URL] gives it (design §9.3); with [Options.Placeholders],
// with the placeholders of what the sanitizer removed from it added, a
// host in punycode.
//
// Every line of a message starts in a gutter that content cannot reach. The
// reply quote puts its ↪ in that column, so a reply line written in text
// cannot pass for one, and a block quote is drawn with │ behind the gutter
// (design §9.2, S-M3). [Markdown] renders text that is not a message, such
// as the server's description, by the same rules without the gutter, and
// [View] a message without it, for the view overlay.
//
// A [Line] is built only here, from [sanitize.Safe] text and this package's
// own glyphs, so the only escape sequences in [Line.Styled] are our own SGR.
package render
