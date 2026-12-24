package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Mentions.Written (slice M3.10e, docs/briefs/M3.10e.md, B1, B2): the IDs of
// the `#room_id` tokens the text draws, rooms or not.
func TestRoomIDsWritten(t *testing.T) {
	cases := []struct {
		name, text string
		md         bool
		want       []string
	}{
		{"known and unknown, once each, in order", "#b #a then #b and #7", true, []string{"b", "a", "7"}},
		{"plain text", "see #x", false, []string{"x"}},
		{"code and a URL", "`#c` https://a.example/#u <https://a.example/#v> #d\n\n```\n#e\n```", true, []string{"d"}},
		{"a label that is not drawn", "[https://a.example/#f](https://a.example/g) [#h](https://a.example/i)", true, []string{"h"}},
		{"with a mention in it", "#s.@bob #z", true, []string{"z"}},
		{"after a letter, or with more after it", "tag#t #s.x", true, []string{"s.x"}},
		{"the first 8 different", "#1 #2 #1 #3 #4 #5 #6 #7 #8 #9 #10", true, strings.Fields("1 2 3 4 5 6 7 8")},
		{"a table", "| #p | #q |\n|---|---|\n| #r | #p |", true, []string{"p", "q", "r"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			m := Message{Text: tc.text, Markdown: tc.md, Mentions: &Mentions{
				IDs:     []string{"bob"},
				Room:    func(id string) (sanitize.Safe, bool) { return sanitize.Safe{}, id == "a" },
				Written: &got,
			}}
			with := Body(m, Options{Width: 60})
			if !slices.Equal(got, tc.want) {
				t.Errorf("written %q, want %q", got, tc.want)
			}
			// Taking the IDs changes nothing that is drawn.
			m.Mentions.Written = nil
			without := Body(m, Options{Width: 60})
			if len(with) != len(without) {
				t.Fatalf("%d lines, %d without", len(with), len(without))
			}
			for i := range with {
				if with[i].Styled(Options{}) != without[i].Styled(Options{}) {
					t.Errorf("line %d: %q, without %q", i, with[i].Text(), without[i].Text())
				}
			}
		})
	}
	// The reply quote's are not the text's.
	var got []string
	Body(Message{Text: "yes", Reply: &Reply{Author: sanitize.Ident("bob"), Text: "see #q"}, Mentions: &Mentions{
		Room:    func(string) (sanitize.Safe, bool) { return sanitize.Safe{}, false },
		Written: &got,
	}}, Options{Width: 60})
	if len(got) != 0 {
		t.Errorf("written from the quote: %q", got)
	}
}
