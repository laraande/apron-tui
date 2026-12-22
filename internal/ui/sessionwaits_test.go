package ui

import (
	"slices"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
)

// TestSessionWaitsWalk walks the shell's list of waits
// (docs/briefs/fix-session-state-ends.md, F1): each says what every cause
// does to it, "kept" included, and has its cases in
// TestSessionEndsWaits, so a new wait can miss neither. Each cause has
// events there too, so no cause goes untried.
func TestSessionWaitsWalk(t *testing.T) {
	cases := map[string]bool{}
	for _, w := range endsWaits() {
		cases[w.wait] = true
	}
	listed := map[string]bool{}
	for _, w := range sessionWaits() {
		if listed[w.name] {
			t.Errorf("%s is listed twice", w.name)
		}
		listed[w.name] = true
		if !cases[w.name] {
			t.Errorf("%s has no case in endsWaits", w.name)
		}
		for c := endCause(0); c < endCauses; c++ {
			if w.end[c] == nil {
				t.Errorf("%s says nothing for %s", w.name, c)
			}
		}
	}
	for name := range cases {
		if !listed[name] {
			t.Errorf("%s is not listed", name)
		}
	}
	events := [endCauses][]string{
		causeLost:           {"idle", "connecting", "backoff"},
		causeSignedOut:      {"signed out"},
		causeClosed:         {"closed"},
		causeAnotherAccount: {"another sign-in", "another identity"},
		causeRenamed:        {"renamed"},
		causeReplaced:       {"replaced"},
	}
	var tried []string
	for _, e := range endsEvents {
		tried = append(tried, e.name)
	}
	for c, names := range events {
		if len(names) == 0 {
			t.Errorf("%s has no event", endCause(c))
		}
		for _, n := range names {
			if !slices.Contains(tried, n) {
				t.Errorf("%s: %q is not in endsEvents", endCause(c), n)
			}
		}
	}
}

// Signed out, closed and replaced forget the listing of the rooms not
// joined, with no line waiting too; the other causes keep it.
func TestSessionEndsForgetListing(t *testing.T) {
	for _, e := range endsEvents {
		t.Run(e.name, func(t *testing.T) {
			m, _, _ := joinShell(Options{}, 100, 30)
			s := &m.servers[0]
			s.nj, s.njHad = client.NotJoined{Rooms: []client.NotJoinedRoom{{ID: "old"}}}, true
			e.run(m, 0)
			want := !slices.Contains([]string{"signed out", "closed", "replaced"}, e.name)
			if s := &m.servers[0]; s.njHad != want || (len(s.nj.Rooms) == 1) != want {
				t.Errorf("listing kept: %v, rooms %v; want kept %v", s.njHad, s.nj.Rooms, want)
			}
		})
	}
}
