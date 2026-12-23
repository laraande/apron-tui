package render

import "unicode"

// The A.3 token scan (spec A.3, 3.5.5), here so that the input
// (internal/ui, slice M3.3a1) and the message text (slice M3.3a3,
// docs/briefs/M3.3a3.md) read a token by one function: what is highlighted
// in the input is what is sent, and what is styled in a message is what
// the rule finds.

// IsIDRune is a rune of an ID (A.3, 3.5.5). N148: an ID with any other
// rune is never a token.
func IsIDRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '+' || r == '@' || r == ':' || r == '-'
}

// IsIDEdge is a rune an ID starts and ends with: a letter, a digit or _
// (A.3).
func IsIDEdge(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_'
}

// IsASCIIAlnum reports whether r is an ASCII letter or digit: the `@` of a
// token does not follow one (A.3; N147).
func IsASCIIAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// urlEnd is where a URL that starts at i ends, or -1 when none starts
// there: http:// or https:// with its ASCII case ignored, up to the next
// whitespace or '>' (M3.3a1 B5).
func urlEnd(rs []rune, i int) int {
	n := 0
	for _, p := range []string{"https://", "http://"} {
		if hasPrefixFold(rs[i:], p) {
			n = len(p)
			break
		}
	}
	if n == 0 {
		return -1
	}
	j := i + n
	for j < len(rs) && !unicode.IsSpace(rs[j]) && rs[j] != '>' {
		j++
	}
	return j
}

func hasPrefixFold(rs []rune, p string) bool {
	if len(rs) < len(p) {
		return false
	}
	for k := range len(p) {
		r := rs[k]
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if r != rune(p[k]) {
			return false
		}
	}
	return true
}

// URLRanges are the URLs of rs, as [from, to) rune offsets: each starts
// where http:// or https:// does, after any character, and a later one
// inside an earlier is not another (M3.3a1 B5). It is linear in rs.
func URLRanges(rs []rune) [][2]int {
	var out [][2]int
	for i := 0; i < len(rs); {
		if e := urlEnd(rs, i); e > i {
			out = append(out, [2]int{i, e})
			i = e
			continue
		}
		i++
	}
	return out
}

// ScanTokens finds the @<id> tokens of text by the rule of A.3 (3.5.5;
// M3.3a1 B3, B4, B5): an @ not preceded by an ASCII letter or digit, not
// followed by &, not inside a URL; its ID is the longest run of
// [A-Za-z0-9_.+@:-] after it that ends where a URL starts, shortened from
// its end until it ends with a letter, a digit or _, and none when it does
// not start with one. visit gets each token's ID and its [from, to) rune
// offsets (the @ included). It is linear in the text. N166: a code span or
// block is not skipped. It adds to *steps (when not nil) one for each rune
// it moves over, for the tests that bound its work.
func ScanTokens(rs []rune, visit func(id string, from, to int), steps *int) {
	scanSigil(rs, '@', visit, steps)
}

// scanSigil is ScanTokens for the tokens that start with sigil: '@', or '#'
// for a `#room_id` (A.3; slice M3.10b, B12), by the same rule. A # is no ID
// rune, so no run of one holds another.
func scanSigil(rs []rune, sigil rune, visit func(id string, from, to int), steps *int) {
	step := func() {
		if steps != nil {
			*steps++
		}
	}
	urls := URLRanges(rs)
	k := 0
	// The run of ID runes after an @ ends where the next URL starts (limit)
	// and is shortened to its last edge rune: both are the same for every
	// @ inside the run, so they are found once (runEnd, trimmed) and the
	// run is not walked again for each of them.
	runEnd, trimmed := -1, 0
	for i := 0; i < len(rs); {
		step()
		for k < len(urls) && urls[k][1] <= i {
			k++
		}
		limit := len(rs)
		if k < len(urls) {
			if urls[k][0] == i {
				i = urls[k][1]
				continue
			}
			limit = urls[k][0]
		}
		// N147: an @ after a non-ASCII letter is a mention (only an ASCII
		// letter or digit before it is not). N21: an @ followed by & starts
		// no token (a role is sent as text, never a mention).
		if rs[i] != sigil || i > 0 && IsASCIIAlnum(rs[i-1]) || i+1 < len(rs) && rs[i+1] == '&' {
			i++
			continue
		}
		if i >= runEnd {
			j := i + 1
			for j < limit && IsIDRune(rs[j]) {
				j++
				step()
			}
			runEnd, trimmed = j, j
			for trimmed > i+1 && !IsIDEdge(rs[trimmed-1]) {
				trimmed--
				step()
			}
		}
		// N148: an inner @ is part of the run (`alice+@bob` is one run, and
		// its inner @bob is no token), and an ID with a rune outside A.3's
		// set is never a token. An @ that starts no token (no edge follows
		// it, or none ends the run) is passed over one rune at a time, so a
		// later @ in the run may start one (`@.@bob`, `@-@bob`, `x_@bob`).
		if trimmed <= i+1 || !IsIDEdge(rs[i+1]) {
			i++
			continue
		}
		visit(string(rs[i+1:trimmed]), i, trimmed)
		i = trimmed
	}
}
