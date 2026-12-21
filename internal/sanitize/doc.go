// Package sanitize is the only producer of screen-safe text
// (docs/DESIGN.md §9.1). Every string that came from a server is hostile:
// before it is drawn, copied, or put into an input it goes through one of
//
//   - [Line]: single-line text (errors, status values, labels, file titles);
//   - [Ident]: identity fields (names, titles, user_id, room_id);
//   - [Block]: multi-line text (message text, descriptions, welcome);
//   - [BlockShown]: message text as [Block] makes it, with what Block
//     removes shown as placeholders (the view overlay, §8.6);
//   - [URL]: every URL that is shown, opened, or copied (§9.3);
//   - [Load]: message text that the EDIT mode puts into the input (N177).
//
// Line, Ident and Block return [Safe], a type that only this package can
// construct, so an unsanitized string does not compile into a draw call;
// BlockShown returns a []Piece, and URL returns a
// [Link]. Load returns a plain string, because its text goes into the
// input, not to the screen: the input draws it through [Line]. [Outgoing] cleans text
// that the user sends, and [Key] gives the collision key that look-alike names
// and IDs are compared under (§9.2).
//
// The spec asks clients to ignore bidirectional overrides and to isolate the
// direction of user-written strings (§3.5.2, §5.4). A terminal cannot
// isolate, so every bidirectional control is removed (N1).
//
// This package imports no Charm package. Its width table ([StringWidth]) is
// the client's own, the one Bubble Tea's renderer uses in grapheme mode,
// and the layout pads and cuts with [Fit] so that a cluster whose width the
// terminal disagrees about cannot shift a border.
package sanitize
