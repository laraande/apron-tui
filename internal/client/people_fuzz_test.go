package client

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// FuzzPeopleFind builds the people index from server names (up to 8,
// split at "|", the user_ids u0, u1, ...) and looks an argument up
// (slice M3.2a5, B1). Neither may panic; Find agrees with a scan of the
// people by user_id and by shown name, returns at most MaxMatches sorted
// by user_id, and each person's own shown name finds them unless Ident
// cleared it.
func FuzzPeopleFind(f *testing.F) {
	f.Add("Bob|Bob|Carol", "bob")
	f.Add("Bob Smith|bob  smith|\u202eBob", "Bob Smith")
	f.Add("u1|Dana|\u200b", "u1")
	f.Add(strings.Repeat("x", 70)+"|"+strings.Repeat("x", 63)+"\u2026", strings.Repeat("x", 70))
	f.Add(strings.Repeat(strings.Repeat("\u1100", 60)+"\u1161 ", 21)+"|Eve", strings.Repeat(strings.Repeat("\u1100", 60)+"\u1161 ", 21))
	f.Add("@admin|~bot|#chan", "@admin")
	f.Fuzz(func(t *testing.T, names, arg string) {
		parts := strings.SplitN(names, "|", 8)
		ms := make([]store.Member, len(parts))
		byID := map[string]string{}
		for i, n := range parts {
			ms[i] = store.Member{UserID: "u" + strconv.Itoa(i)}
			byID[ms[i].UserID] = n
		}
		slices.SortFunc(ms, func(a, b store.Member) int { return strings.Compare(a.UserID, b.UserID) })
		x := buildPeople([]string{"r"}, func(string) []store.Member { return ms },
			func(m store.Member) string { return byID[m.UserID] }, MaxPeople, MaxPeopleVisits)

		// The scan Find must agree with.
		var want []string
		if _, ok := byID[arg]; ok {
			want = []string{arg}
		} else if arg != "" && !sanitize.IdentCut(arg) {
			if id := sanitize.Ident(arg).String(); id != "" {
				for _, m := range ms {
					if n := sanitize.Ident(byID[m.UserID]).String(); n != "" && strings.EqualFold(n, id) {
						want = append(want, m.UserID)
					}
				}
			}
		}
		got := x.Find(arg)
		if got.N != len(want) {
			t.Fatalf("Find(%q) = %d people, the scan %v", arg, got.N, want)
		}
		if len(got.People) > MaxMatches || len(got.People) != min(got.N, MaxMatches) {
			t.Fatalf("Find(%q) returned %d of %d", arg, len(got.People), got.N)
		}
		for i, p := range got.People {
			if p.UserID != want[i] {
				t.Fatalf("Find(%q) = %+v, want %v", arg, got.People, want)
			}
		}
		for _, m := range ms {
			p, ok := x.ByID(m.UserID)
			if !ok {
				t.Fatalf("%s not in the index", m.UserID)
			}
			if id := sanitize.Ident(p.Name).String(); id != "" {
				if f := x.Find(id); f.N == 0 {
					t.Fatalf("%s not found by its shown name %q", m.UserID, id)
				}
			}
		}
	})
}
