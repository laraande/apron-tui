package client

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// FuzzReactionBuild builds a reaction from a set and an intent, each emoji
// list split at "|" (slice M3.6a1, B1): the params are valid JSON, the set
// has no two entries equal without U+FE0F, every add is in it, and no
// remove is (newReactWrite leaves out a remove of an emoji also added).
func FuzzReactionBuild(f *testing.F) {
	f.Add("", "👍", "")
	f.Add("👍|🎉", "👀", "👍")
	f.Add("\u2764\ufe0f|x", "\u2764", "x")
	f.Add("a|a|a\ufe0f", "a", "b")
	f.Add("\u202e|\x00|\xff", "\"|\\", "\n")
	f.Add("a|b|c", "", "a|b|c")
	f.Add("a", "a", "a")
	f.Fuzz(func(t *testing.T, set, adds, removes string) {
		w := newReactWrite(5, "r", strings.Split(adds, "|"), strings.Split(removes, "|"))
		cur := strings.Split(set, "|")
		got := w.apply(cur)
		seen := map[string]bool{}
		for _, e := range got {
			k := store.EmojiKey(e)
			if seen[k] {
				t.Fatalf("%q twice in %q", e, got)
			}
			seen[k] = true
		}
		for _, e := range w.adds {
			if !seen[emojiKey(e)] {
				t.Fatalf("add %q not in %q", e, got)
			}
		}
		for _, e := range w.removes {
			if seen[emojiKey(e)] {
				t.Fatalf("remove %q in %q", e, got)
			}
		}
		if !w.holdsIn(got) {
			t.Fatalf("the built set %q does not hold the intent", got)
		}
		b, err := proto.EncodeRequest("id", w.method(), reactParams{MessageID: "5", Emojis: got})
		if err != nil {
			return // invalid UTF-8 in an emoji: the write is not built (stepBuild's TooLarge path)
		}
		if !json.Valid(b) {
			t.Fatalf("not JSON: %s", b)
		}
	})
}
