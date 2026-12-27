package render

import "testing"

// Reading the text beside an address stops at the next drawn address on either
// side, whatever that one's text, so that markJoined's work is linear in a line
// (M3.10l): with a scan past them, addresses drawn as punctuation alone
// (`<:><:>`) would each be read from every other one.
func TestJoinedStopsAtAddress(t *testing.T) {
	const first, second = attr(1) << addrShift, attr(2) << addrShift
	for _, between := range []string{"", ")", ":"} {
		runs := []span{{"https://a.example/", first}, {between, 0}, {":", second}, {" end", 0}}
		s := "https://a.example/" + between + ": end"
		cl := clusters(s, runs)
		markJoined(s, cl)
		if cl[0].attr&attrJoined == 0 {
			t.Errorf("%q: read past the address after it", s)
		}
	}
}
