package client

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The member list of slice M4.4a4 (docs/briefs/M4.4a4.md, B1-B10;
// docs/DESIGN.md §4.3, §8.9).

const (
	memberServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"],"status":["dnd","invisible"]}`
	noRoomServer = `{"apron":11,"auth":["guest"],"capabilities":["history","status"]}`
	noRooms      = `{"joined":[]}`
	// memberPlain has no history, so that a joined room asks for none and
	// its messages apply as they come.
	memberPlain = `{"apron":11,"auth":["guest"],"capabilities":["rooms","status"],"status":["dnd","invisible"]}`
)

// memberRig is a live session whose list events are taken one by one.
type memberRig struct {
	t *testing.T
	h *harness
	c *fakeserver.Conn
	s *fakeserver.Server
}

// rig signs in on server as guest_1 ("Me") with the rooms of listing.
func rig(t *testing.T, server, listing string, mut func(*Config)) *memberRig {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, mut)
	r := &memberRig{t: t, h: h, c: srv.Accept(), s: srv}
	r.signIn(server, listing)
	return r
}

func (r *memberRig) signIn(server, listing string) {
	r.t.Helper()
	r.c.SendServer(server)
	a := r.c.Expect("auth")
	r.c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Me","status":"online"}}`)
	if strings.Contains(server, `"rooms"`) {
		rl := r.c.Take("room_list", "")
		r.c.Reply(rl.ID, listing)
	}
	r.h.waitState(Live)
}

// drop closes the connection: the session then waits between connections.
func (r *memberRig) drop() {
	r.c.Close()
	synctest.Wait()
}

// next drops the connection, if it is not dropped yet, and takes the next,
// which is then being made.
func (r *memberRig) next() {
	r.t.Helper()
	r.c.Close()
	r.c = r.s.Accept()
	synctest.Wait()
	collect(r.h)
}

// lists are the member lists told since the last call.
func (r *memberRig) lists() []MemberList {
	synctest.Wait()
	return eventsOf[MemberList](collect(r.h))
}

// last waits out the second and returns the latest list told since the last
// call.
func (r *memberRig) last() MemberList {
	r.t.Helper()
	synctest.Wait()
	time.Sleep(3 * MembersEvery)
	got := r.lists()
	if len(got) == 0 {
		r.t.Fatal("no list was told")
	}
	return got[len(got)-1]
}

// none waits out the second and checks that no list was told.
func (r *memberRig) none(step string) {
	r.t.Helper()
	synctest.Wait()
	time.Sleep(3 * MembersEvery)
	if got := r.lists(); len(got) != 0 {
		r.t.Errorf("%s: told %s", step, describe(got[len(got)-1]))
	}
}

// ends reads the events until the session has ended, by a sign-out or by the
// program, and checks that no list was told.
func (r *memberRig) ends(step string, signedOut bool) {
	r.t.Helper()
	for e := range r.h.events {
		if l, ok := e.(MemberList); ok {
			r.t.Errorf("%s: told %s", step, describe(l))
		}
	}
	err := <-r.h.done
	var ee *EndError
	if out := errors.As(err, &ee) && ee.State == SignedOut; out != signedOut {
		r.t.Errorf("%s: ended with %v", step, err)
	}
}

func (r *memberRig) show(room string) MemberList {
	r.t.Helper()
	r.h.s.ShowMembers(room)
	return r.last()
}

// told is the list as last told, once the second is over.
func (r *memberRig) told() MemberList {
	r.t.Helper()
	synctest.Wait()
	time.Sleep(3 * MembersEvery)
	collect(r.h)
	var l MemberList
	onLoop(r.h, func(lp *loop) {
		if lp.st.members.told == nil {
			r.t.Fatal("no list was told")
		}
		l = *lp.st.members.told
	})
	return l
}

func (r *memberRig) frames(frames ...[2]string) {
	r.t.Helper()
	for _, f := range frames {
		r.c.Notify(f[0], f[1])
		synctest.Wait()
	}
}

// describe is a list as one line.
func describe(l MemberList) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %d/%d", []string{"list", "wrote", "asked"}[l.Source], l.Held, l.Total)
	if l.Asking {
		b.WriteString(" asking")
	}
	if l.Failed != MembersOK {
		fmt.Fprintf(&b, " failed %d", l.Failed)
	}
	b.WriteString(":")
	for _, p := range l.People {
		fmt.Fprintf(&b, " %s", p.UserID)
		if p.Name != "" {
			fmt.Fprintf(&b, "(%s)", p.Name)
		}
		if p.StatusKnown {
			fmt.Fprintf(&b, "=%s", p.Status)
		}
		if len(p.Roles) > 0 {
			fmt.Fprintf(&b, "%v", p.Roles)
		}
		if p.NameShared {
			b.WriteString("+shared")
		}
		if p.LookAlike {
			b.WriteString("+alike")
		}
		if p.You {
			b.WriteString("+you")
		}
	}
	return b.String()
}

func wantList(t *testing.T, step string, l MemberList, want string) {
	t.Helper()
	if got := describe(l); got != want {
		t.Errorf("%s:\n got %q\nwant %q", step, got, want)
	}
}

// bare is the record of a joined room with no list, whose people are those
// who wrote.
func bare(room string) string { return `{"room_id":"` + room + `","log_id":"1"}` }

func messageFrame(room string, id int, from, name string) [2]string {
	n := ""
	if name != "" {
		n = `,"name":"` + name + `"`
	}
	return [2]string{"message", fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"from":{"user_id":%q%s},"body":{"text":"x"}}`, id, id, room, from, n)}
}

func joinFrame(room string, log int, ids ...string) [2]string {
	return [2]string{"room_update", membershipUpdate(room, log, true, ids...)}
}

func leaveFrame(room string, log int, ids ...string) [2]string {
	return [2]string{"room_update", membershipUpdate(room, log, false, ids...)}
}

func renameFrame(old, nu string) [2]string {
	return [2]string{"user", `{"new":{"user_id":"` + nu + `"},"old":{"user_id":"` + old + `"}}`}
}

func removeFrame(id string) [2]string {
	return [2]string{"user", `{"new":{},"old":{"user_id":"` + id + `"}}`}
}

func userFrame(obj string) [2]string { return [2]string{"user", `{"new":` + obj + `}`} }

// C1 (B1): the two sources, each changing to the other, and no request sent
// for any of them.
func TestMemberSources(t *testing.T) {
	noAsk := func(t *testing.T, r *memberRig) {
		t.Helper()
		synctest.Wait()
		if f, ok := r.c.TryTake("room_list", ""); ok {
			t.Errorf("sent %s", f.Raw)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[{"room_id":"r","log_id":"1","title":"r"}]}`, nil)
		r.frames(messageFrame("r", 5, "amy", "Amy"), messageFrame("r", 6, "~system", ""), messageFrame("far", 7, "bo", "Bo"))
		wantList(t, "no list", r.show("r"), "wrote 1/1: amy(Amy)")
		noAsk(t, r)
		// M4.4a5 B1: a room not joined is asked for; a refusal leaves those
		// who wrote.
		wantList(t, "not joined", r.show("far"), "asked 0/0 asking:")
		r.c.ReplyError(r.c.Take("room_list", `{"room_id":"far","members":true}`).ID, -32001, "no")
		wantList(t, "refused", r.last(), fmt.Sprintf("wrote 1/1 failed %d: bo(Bo)", MembersRefused))
		noAsk(t, r)
		r.show("r")
		r.frames([2]string{"room_update", joinedUpdate(listRec("r", "10", 0, "bob", "cy"))})
		wantList(t, "a list", r.last(), "list 2/2: bob cy")
		r.frames([2]string{"room_update", joinedUpdate(`{"room_id":"r","log_id":"1","latest_log_id":"11"}`)})
		r.none("a later frame without members")
		r.frames([2]string{"room_update", `{"left":[{"room_id":"r"}]}`})
		// Not joined now, so asked for (M4.4a5 B9).
		wantList(t, "left", r.last(), "asked 0/0 asking:")
		// The room's messages went with it.
		r.c.ReplyError(r.c.Take("room_list", `{"room_id":"r","members":true}`).ID, -32001, "no")
		wantList(t, "left, refused", r.last(), fmt.Sprintf("wrote 0/0 failed %d:", MembersRefused))
		r.frames([2]string{"room_update", joinedUpdate(listRec("r", "20", 0, "cy"))})
		wantList(t, "joined again", r.last(), "list 1/1: cy")
		r.frames(messageFrame("r", 30, "amy", "Amy"))
		r.none("a message of one not a member")
		r.c.SendServer(noRoomServer)
		wantList(t, "rooms gone", r.last(), "wrote 1/1: amy(Amy)")
		noAsk(t, r)
	})
	synctest.Test(t, func(t *testing.T) {
		// The room list refused: also a list that comes all the same is not
		// one.
		r := rig(t, noRoomServer, "", nil)
		r.show("r")
		r.c.SendServer(memberServer)
		rl := r.c.Take("room_list", "")
		r.c.ReplyError(rl.ID, -32601, "no")
		synctest.Wait()
		r.frames([2]string{"room_update", joinedUpdate(listRec("r", "10", 0, "cy"))}, messageFrame("r", 11, "amy", "Amy"))
		wantList(t, "refused", r.told(), "wrote 1/1: amy(Amy)")
		noAsk(t, r)
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("r", 5, "amy", "Amy"))
		wantList(t, "no rooms", r.show("r"), "wrote 1/1: amy(Amy)")
		r.frames(messageFrame("r", 7, "bo", ""))
		wantList(t, "a new writer", r.last(), "wrote 2/2: amy(Amy) bo")
		noAsk(t, r)
	})
}

// C2 (B1-B4): each row of the brief's table of IDs, for both sources, with
// the room named before the frames and after them.
func TestMemberListIDChanges(t *testing.T) {
	const (
		ann  = "a(Ann)=idle[mod]"
		bob  = "b(Bob)=online"
		me   = "guest_1(Me)=online+you"
		nAnn = "n(Ann)=idle[mod]"
	)
	type frames = func(room string) [][2]string
	seq := func(fs ...func(room string) [2]string) frames {
		return func(room string) [][2]string {
			var out [][2]string
			for _, f := range fs {
				out = append(out, f(room))
			}
			return out
		}
	}
	ren := func(old, nu string) func(string) [2]string {
		return func(string) [2]string { return renameFrame(old, nu) }
	}
	rem := func(id string) func(string) [2]string { return func(string) [2]string { return removeFrame(id) } }
	join := func(log int, id string) func(string) [2]string {
		return func(room string) [2]string { return joinFrame(room, log, id) }
	}
	leave := func(log int, id string) func(string) [2]string {
		return func(room string) [2]string { return leaveFrame(room, log, id) }
	}
	wrote := func(id int, from string) func(string) [2]string {
		return func(room string) [2]string { return messageFrame(room, id, from, "") }
	}
	user := func(obj string) func(string) [2]string { return func(string) [2]string { return userFrame(obj) } }
	var past []func(string) [2]string
	for i := range maxOldIDs {
		past = append(past, ren("o"+strconv.Itoa(i), "n"))
	}
	past = append(past, ren("a", "n"))
	for _, tc := range []struct {
		name    string
		frames  frames
		members string
		wrote   string
	}{
		{"a to n", seq(ren("a", "n")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"then a new status and name", seq(ren("a", "n"), user(`{"user_id":"n","status":"dnd","name":"Nan"}`)), "3/50: " + bob + " " + me + " n(Nan)=dnd[mod]", "2/2: b(Bob) n(Nan)"},
		{"n leaves", seq(ren("a", "n"), leave(110, "n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"n leaves first", seq(leave(110, "n"), ren("a", "n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"a leaves", seq(ren("a", "n"), leave(110, "a")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"a leaves first", seq(leave(110, "a"), ren("a", "n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"n leaves and joins", seq(ren("a", "n"), leave(110, "n"), join(120, "n")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"a leaves, then n joins", seq(leave(110, "a"), ren("a", "n"), join(120, "n")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"the join before the change", seq(leave(110, "a"), join(120, "n"), ren("a", "n")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"n joins and a leaves", seq(join(110, "n"), leave(120, "a"), ren("a", "n")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"a leaves and n joins", seq(leave(110, "a"), join(120, "n"), ren("a", "n")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"twice changed, then leaves", seq(ren("a", "n"), ren("n", "m")), "3/50: m(Ann)=idle[mod] " + bob + " " + me, "2/2: m(Ann) b(Bob)"},
		{"twice changed, m leaves", seq(ren("a", "n"), ren("n", "m"), leave(110, "m")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"n leaves, then to m", seq(ren("a", "n"), leave(110, "n"), ren("n", "m")), "3/50: m(Ann)=idle[mod] " + bob + " " + me, "1/1: b(Bob)"},
		{"n leaves, then back to a", seq(ren("a", "n"), leave(110, "n"), ren("n", "a")), "3/50: " + ann + " " + bob + " " + me, "1/1: b(Bob)"},
		{"n joins, a leaves, changed twice", seq(join(110, "n"), leave(120, "a"), ren("a", "n"), ren("n", "m")), "3/50: m(Ann)=idle[mod] " + bob + " " + me, "2/2: m(Ann) b(Bob)"},
		{"to n and back", seq(ren("a", "n"), ren("n", "a")), "3/50: " + ann + " " + bob + " " + me, "2/2: a(Ann) b(Bob)"},
		{"a to b", seq(ren("a", "b")), "2/49: b(Bob)=online[mod] " + me, "1/1: b(Bob)"},
		{"a to b, b leaves", seq(ren("a", "b"), leave(110, "b")), "1/48: " + me, "0/0:"},
		{"n is removed", seq(ren("a", "n"), rem("n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"n leaves and is removed", seq(ren("a", "n"), leave(110, "n"), rem("n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"n is removed, then a joins", seq(ren("a", "n"), rem("n"), join(110, "a")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"n is removed, then n joins", seq(ren("a", "n"), rem("n"), join(110, "n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"a removal that names a", seq(ren("a", "n"), rem("a")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"a removal that names a, n a member", seq(ren("a", "n"), join(110, "n"), rem("a")), "3/50: " + nAnn + " " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"a removal that names a, n wrote", seq(ren("a", "n"), wrote(7, "n"), rem("a")), "2/49: " + bob + " " + me, "2/2: n(Ann) b(Bob)"},
		{"a is removed, then changed", seq(rem("a"), ren("a", "n")), "2/49: " + bob + " " + me, "1/1: b(Bob)"},
		{"someone new joins as a", seq(ren("a", "n"), join(110, "a")), "3/50: " + bob + " " + me + " a(Ann)", "2/2: a(Ann) b(Bob)"},
		{"b takes a", seq(ren("a", "n"), ren("b", "a")), "2/49: a(Bob)=online " + me, "1/1: a(Bob)"},
		{"b takes a, a is removed", seq(ren("a", "n"), ren("b", "a"), rem("a")), "1/48: " + me, "0/0:"},
		{"b takes a, n is removed", seq(ren("a", "n"), ren("b", "a"), rem("n")), "2/49: a(Bob)=online " + me, "1/1: a(Bob)"},
		{"past the linked IDs", seq(past...), "", ""},
	} {
		for _, source := range []string{"members", "wrote"} {
			want := "list " + tc.members
			if source == "wrote" {
				want = "wrote " + tc.wrote
			}
			for _, named := range []string{"before", "after"} {
				t.Run(tc.name+"/"+source+"/"+named, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						listing := `{"joined":[` + listRec("big", "", 50, "a", "b", "guest_1") + `,` + bare("w") + `],"users":[{"user_id":"a","name":"Ann","status":"idle","roles":["mod"]},{"user_id":"b","name":"Bob","status":"online"}]}`
						r := rig(t, memberPlain, listing, nil)
						room := "big"
						if source == "wrote" {
							room = "w"
							r.frames(messageFrame("w", 5, "a", "Ann"), messageFrame("w", 6, "b", "Bob"))
						}
						if named == "before" {
							r.show(room)
						}
						r.frames(tc.frames(room)...)
						if named == "after" {
							r.h.s.ShowMembers(room)
						}
						got := r.told()
						if tc.members == "" {
							// Past maxOldIDs, a stays a person of its own.
							ids := []string{}
							for _, p := range got.People {
								ids = append(ids, p.UserID)
							}
							if !slices.Contains(ids, "a") {
								t.Errorf("%s", describe(got))
							}
							return
						}
						wantList(t, tc.name, got, want)
					})
				})
			}
		}
	}
	// Your own ID changes: told once listed, and without rooms at once.
	you := [2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`}
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, `{"joined":[`+listRec("big", "", 50, "a", "b", "guest_1")+`]}`, nil)
		wantList(t, "before", r.show("big"), "list 3/50: guest_1(Me)=online+you a b")
		r.frames(you)
		rl := r.c.Take("room_list", "")
		r.none("listing anew")
		r.c.Reply(rl.ID, `{"joined":[{"room_id":"big","log_id":"1"}]}`)
		wantList(t, "listed", r.last(), "list 3/50: me2(Me)=online+you a b")
		wantList(t, "named after", r.show("big"), "list 3/50: me2(Me)=online+you a b")
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("w", 5, "a", "Ann"), messageFrame("w", 6, "guest_1", "Me"))
		wantList(t, "before", r.show("w"), "wrote 2/2: a(Ann) guest_1(Me)+you")
		r.frames(you)
		wantList(t, "at once", r.last(), "wrote 2/2: a(Ann) me2(Me)+you")
	})
}

// C3 (B1, B2, B6): random changes of IDs and memberships in random order.
func TestMemberListAnyOrder(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e"}
	for seed := range uint64(60) {
		source := []string{"big", "w"}[seed%2]
		synctest.Test(t, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 7))
			r := rig(t, memberPlain, `{"joined":[`+listRec("big", "100", 9, "a", "b", "c", "guest_1")+`,`+bare("w")+`]}`, nil)
			r.show(source)
			pick := func() string { return ids[rng.IntN(len(ids))] }
			var done []string
			logs := rng.Perm(100) // no two records have one log_id (§2.1)
			for step := range 40 {
				log := 200 + logs[step]
				var f [2]string
				switch rng.IntN(8) {
				case 0:
					old, nu := pick(), pick()
					if old == nu {
						continue
					}
					f = renameFrame(old, nu)
				case 1:
					f = joinFrame(source, log, pick())
				case 2:
					f = leaveFrame(source, log, pick())
				case 3:
					if rng.IntN(3) != 0 {
						continue
					}
					f = removeFrame(pick())
				case 4:
					f = userFrame(`{"user_id":"` + pick() + `","name":"` + pick() + `"}`)
				case 5:
					f = userFrame(`{"user_id":"` + pick() + `","status":"online"}`)
				default:
					f = messageFrame(source, 1000+step, pick(), pick())
				}
				done = append(done, f[0]+" "+f[1])
				r.frames(f)
				got := r.told()
				var fresh MemberList
				var bad []string
				onLoop(r.h, func(l *loop) {
					// From nothing kept, and leaving what is kept as it was:
					// this build must repair nothing of the list's own.
					m, u := &l.st.members, &l.st.users
					keys, watched := m.keys, u.watched
					m.keys = nil
					v := &loop{s: l.s, st: l.st, store: l.st.store}
					fresh = v.buildMembers(l.s.People())
					m.keys, u.watched = keys, watched
					seen := map[string]bool{}
					for _, p := range got.People {
						uid := l.st.users.newest(p.UserID)
						if seen[uid] {
							bad = append(bad, "twice: "+p.UserID)
						}
						seen[uid] = true
						if joined, held := l.st.store.Membership(source, uid); held && !joined {
							bad = append(bad, "has left: "+p.UserID)
						}
					}
				})
				if got.Total < got.Held || got.Held != len(got.People) {
					bad = append(bad, "held and total")
				}
				if !got.same(&fresh) {
					bad = append(bad, "not as built anew: "+describe(fresh))
				}
				if len(bad) > 0 {
					t.Fatalf("seed %d: %v\n%s\n%s", seed, bad, describe(got), strings.Join(done, "\n"))
				}
			}
		})
	}
}

// B6, N35: an older membership that moves the total of an account of two IDs,
// though that of neither ID alone, is a change too.
func TestMemberListTotalOlderMembership(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, `{"joined":[`+listRec("big", "100", 9, "a", "b", "c", "guest_1")+`]}`, nil)
		r.show("big")
		r.frames(removeFrame("a"), userFrame(`{"user_id":"a","name":"a"}`), leaveFrame("big", 208, "d"), joinFrame("big", 205, "a"), renameFrame("a", "d"))
		wantList(t, "before", r.last(), "list 3/8: guest_1(Me)=online+you b c")
		r.frames(leaveFrame("big", 202, "d"))
		const want = "list 3/7: guest_1(Me)=online+you b c"
		wantList(t, "an older leave", r.told(), want)
		wantList(t, "built anew", r.show("big"), want)
	})
}

// C4 (B2, B3): those who wrote.
func TestMemberListWrote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A page of older history brings its senders.
		r := rig(t, memberServer, `{"joined":[{"room_id":"r","log_id":"1","title":"r","latest_log_id":"90","history_log_id":"1"}]}`, nil)
		h := r.c.Expect("history")
		wantList(t, "before the page", r.show("r"), "wrote 0/0:")
		r.c.Reply(h.ID, `{"messages":[`+messageFrame("r", 80, "amy", "Amy")[1]+`,`+messageFrame("r", 85, "guest_1", "Me")[1]+`],"first_log_id":"80","last_log_id":"90","latest_log_id":"90","history_log_id":"1","more":true}`)
		l := r.last()
		wantList(t, "the page", l, "wrote 2/2: amy(Amy) guest_1(Me)+you")
		for _, p := range l.People {
			if p.StatusKnown || !p.Seen.IsZero() || len(p.Roles) > 0 || p.Group != MembersOther {
				t.Errorf("%+v", p)
			}
		}
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[`+bare("far")+`]}`, nil)
		// Memberships alone name members, and no ~.
		r.frames(joinFrame("far", 95, "bo", "~sys"), messageFrame("far", 96, "~x", ""))
		wantList(t, "memberships", r.show("far"), "wrote 1/1: bo")
		// A list held from before rooms went names none.
		r.frames([2]string{"room_update", joinedUpdate(listRec("old", "10", 7, "cy", "dee"))})
		wantList(t, "a list", r.show("old"), "list 2/7: cy dee")
		r.c.SendServer(noRoomServer)
		wantList(t, "rooms gone", r.last(), "wrote 0/0:")
	})
}

// N74 (M4.4a4 B2, C5): after a removal no earlier ID of the account is among
// those who wrote, until the server names it as an account that exists (N94)
// or a new connection.
func TestN74_RemovedNotAmongWrote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("w", 5, "a", "Ann"), messageFrame("w", 6, "b", "Bob"))
		r.show("w")
		r.frames(renameFrame("a", "n"), removeFrame("n"))
		wantList(t, "removed", r.last(), "wrote 1/1: b(Bob)")
		r.frames(messageFrame("w", 7, "a", "Ann"))
		r.none("a message under the earlier ID")
		r.frames(userFrame(`{"user_id":"a","status":"online"}`))
		wantList(t, "named again", r.last(), "wrote 2/2: a(Ann) b(Bob)")
		r.frames(removeFrame("a"))
		r.last()
		r.frames(messageFrame("w", 8, "c", "Cy"), renameFrame("c", "d"), removeFrame("d"))
		wantList(t, "another removed", r.told(), "wrote 1/1: b(Bob)")
		r.next()
		r.signIn(noRoomServer, "")
		wantList(t, "a new connection", r.last(), "wrote 2/2: b(Bob) c(Cy)")
	})
}

// N168 (M4.4a4 B3): among those who wrote a user kept with no name field has
// the recorded name, as in the people index; you do not.
func TestN168_MemberListRecordedName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[`+bare("w")+`,`+bare("v")+`],"users":[{"user_id":"carol"},{"user_id":"guest_1"},{"user_id":"dan","name":"Carol"}]}`, nil)
		r.frames(messageFrame("w", 5, "carol", "Carol"), messageFrame("w", 6, "dan", "Dan"), messageFrame("w", 7, "guest_1", "Old"))
		const want = "wrote 3/3: carol(Carol)+shared dan(Carol)+shared guest_1+you"
		wantList(t, "named after", r.show("w"), want)
		// Named before the index holds them.
		r.show("v")
		r.frames(messageFrame("v", 8, "carol", "Carol"), messageFrame("v", 9, "dan", "Dan"), messageFrame("v", 10, "guest_1", "Old"))
		wantList(t, "named before", r.last(), want)
	})
}

// N87 (M4.4a4 B2, C5): an account under two IDs is one entry, under the
// newest, in both sources.
func TestN87_MemberListOneEntry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[`+listRec("r", "10", 0, "old", "new")+`,`+bare("w")+`]}`, nil)
		r.frames(messageFrame("w", 5, "old", "Ann"), messageFrame("w", 6, "new", "Ann"))
		wantList(t, "two", r.show("r"), "list 2/2: new old")
		r.frames(renameFrame("old", "new"))
		wantList(t, "one member", r.last(), "list 1/1: new")
		wantList(t, "one writer", r.show("w"), "wrote 1/1: new")
	})
}

// C6 (B3, B4): names, roles, seen only with offline, you with invisible, the
// ID for a shared name and the look-alike mark, also against users of the
// index who are not in the room.
func TestMemberEntries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, `{"joined":[`+listRec("r", "10", 0, "guest_1", "nu", "s1", "alice", "zed", "t1")+`,`+listRec("other", "10", 0, "aIice", "s9", "Max", "q")+`],"users":[`+
			`{"user_id":"nu","name":"Nu","roles":["bot","mod"],"status":"idle","seen":"5000"},{"user_id":"s1","name":"Sam"},{"user_id":"s9","name":"sam"},`+
			`{"user_id":"zed","name":"Max","status":"offline","seen":"7000"},{"user_id":"t1","name":"q"}]}`, nil)
		r.frames([2]string{"user", `{"you":{"user_id":"guest_1","status":"invisible"}}`})
		l := r.show("r")
		wantList(t, "list", l, "list 6/6: guest_1(Me)=invisible+you nu(Nu)=idle[bot mod] alice+shared+alike t1(q)+shared s1(Sam)+shared zed(Max)=offline+shared")
		if l.People[0].Group != MembersHere || !l.People[1].Seen.IsZero() || !l.People[5].Seen.Equal(time.UnixMilli(7000)) {
			t.Errorf("%+v", l.People)
		}
	})
}

// C7 (B4): right after a change of ID, before the index is built anew, an
// account is neither shared nor a look-alike by its own earlier ID.
func TestMemberListOwnEarlierID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, `{"joined":[`+listRec("r", "10", 0, "alice", "x")+`],"users":[{"user_id":"alice","name":"Ann"}]}`, nil)
		r.frames(messageFrame("w", 5, "alice", "Ann"))
		for _, room := range []string{"r", "w"} {
			r.show(room)
		}
		// A rebuild just now: the next waits a second.
		r.frames(userFrame(`{"user_id":"x","name":"Ex"}`))
		r.frames(renameFrame("alice", "aIice"))
		for _, room := range []string{"r", "w"} {
			r.lists()
			r.h.s.ShowMembers(room)
			got := r.lists()
			if !r.h.s.People().Holds("alice") || len(got) == 0 {
				t.Fatalf("%s: the index was built anew, or no list", room)
			}
			for _, p := range got[len(got)-1].People {
				if p.UserID == "aIice" && (p.NameShared || p.LookAlike || p.Name != "Ann") {
					t.Errorf("%s: %+v", room, p)
				}
			}
		}
	})
}

// C8 (B5): by group, then by the name as shown, else the ID, in any case,
// then by ID.
func TestMemberOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := []string{"u-online", "u-idle", "u-dnd", "u-odd", "u-none", "u-unset", "u-off", "Zed", "abe", "b3", "b2", "b1", "u-inv"}
		users := `[{"user_id":"u-online","status":"online","name":"m"},{"user_id":"u-idle","status":"idle","name":"K"},{"user_id":"u-dnd","status":"dnd","name":"l"},` +
			`{"user_id":"u-odd","status":"away","name":"c"},{"user_id":"u-none","status":"","name":"d"},{"user_id":"u-off","status":"offline","name":"a","seen":"9000"},` +
			`{"user_id":"b1","name":"Bo"},{"user_id":"b2","name":"bo"},{"user_id":"b3","name":"Bo"},{"user_id":"u-inv","status":"invisible","name":"e"}]`
		r := rig(t, memberServer, `{"joined":[`+listRec("r", "10", 0, ids...)+`],"users":`+users+`}`, nil)
		l := r.show("r")
		wantList(t, "order", l, "list 13/13: u-idle(K)=idle u-dnd(l)=dnd u-online(m)=online abe b1(Bo)+shared b2(bo)+shared b3(Bo)+shared u-odd(c)=away u-none(d)= u-inv(e)=invisible u-unset Zed u-off(a)=offline")
		var groups []MemberGroup
		for _, p := range l.People {
			groups = append(groups, p.Group)
		}
		want := []MemberGroup{0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2}
		if !slices.Equal(groups, want) {
			t.Errorf("groups %v", groups)
		}
	})
}

// C9 (B6): the first change at once, 100 within a second as one, one that
// shows nothing new not at all, one that waits at a drop then; a name that
// only a later index brings; only the latest waits for a slow reader.
func TestMemberListPace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, `{"joined":[`+listRec("r", "10", 0, "bob")+`]}`, nil)
		r.show("r")
		status := func(s string) { r.c.Notify("user", `{"new":{"user_id":"bob","status":"`+s+`"}}`) }
		status("s0")
		if got := r.lists(); len(got) != 1 {
			t.Fatalf("the first change: %d lists", len(got))
		}
		for i := 1; i <= 100; i++ {
			status("s" + strconv.Itoa(i))
		}
		if got := r.lists(); len(got) != 0 {
			t.Fatalf("within the second: %d lists", len(got))
		}
		time.Sleep(MembersEvery)
		if got := r.lists(); len(got) != 1 || got[0].People[0].Status != "s100" {
			t.Fatalf("at the second's end: %+v", got)
		}
		time.Sleep(2 * MembersEvery)
		status("s100")
		r.c.Notify("user", `{"new":{"user_id":"stranger","status":"online"}}`)
		r.none("nothing new")
		status("a")
		r.lists()
		status("b")
		if got := r.lists(); len(got) != 0 {
			t.Fatalf("told early: %d lists", len(got))
		}
		r.c.Close()
		if got := r.lists(); len(got) != 1 || got[0].People[0].Status != "b" {
			t.Fatalf("at the drop: %+v", got)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		// A sender's recorded name comes with a later index only.
		r := rig(t, memberPlain, `{"joined":[`+bare("r")+`]}`, nil)
		r.show("r")
		r.frames(messageFrame("r", 5, "amy", "Amy"))
		wantList(t, "first", r.last(), "wrote 1/1: amy(Amy)")
		r.frames(messageFrame("r", 6, "amy", "Amelia"))
		wantList(t, "renamed", r.last(), "wrote 1/1: amy(Amelia)")
		// A mark that only a later index brings.
		r.frames([2]string{"room_update", joinedUpdate(listRec("o", "10", 0, "aIice"))})
		r.frames(messageFrame("r", 7, "alice", ""))
		wantList(t, "a look-alike", r.last(), "wrote 2/2: alice+shared+alike amy(Amelia)")
	})
	in := make(chan Event)
	var got []Event
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		Relay(t.Context(), in, func(e Event) {
			<-release
			got = append(got, e)
		})
	}()
	for i := range 5 {
		in <- MemberList{Total: i}
	}
	close(in)
	close(release)
	<-done
	// One may be in send already; of those held, only the latest.
	if len(got) > 2 || got[len(got)-1].(MemberList).Total != 4 {
		t.Errorf("a slow reader got %+v", got)
	}
}

// C10 (B7): without status in the frame no status or seen is told, and a
// frame that lists it brings those kept.
func TestMemberListStatusUnlisted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const plain = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`
		r := rig(t, plain, `{"joined":[`+listRec("r", "10", 0, "bob", "guest_1")+`],"users":[{"user_id":"bob","status":"offline","seen":"7000"}]}`, nil)
		l := r.show("r")
		wantList(t, "unlisted", l, "list 2/2: bob guest_1(Me)+you")
		if !l.People[0].Seen.IsZero() {
			t.Errorf("seen %v", l.People[0].Seen)
		}
		r.c.SendServer(memberServer)
		l = r.last()
		wantList(t, "listed", l, "list 2/2: guest_1(Me)=online+you bob=offline")
		if !l.People[1].Seen.Equal(time.UnixMilli(7000)) {
			t.Errorf("seen %v", l.People[1].Seen)
		}
		r.c.SendServer(plain)
		wantList(t, "gone", r.last(), "list 2/2: bob guest_1(Me)+you")
	})
}

// B7, B8: a frame of a connection that never signed in takes no status away:
// between connections they stay as last known.
func TestMemberListStatusNotSignedIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const plain = `{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`
		list := `{"joined":[` + listRec("r", "", 0, "bob", "guest_1") + `],"users":[{"user_id":"bob","status":"online"}]}`
		const want = "list 2/2: bob=online guest_1(Me)=online+you"
		r := rig(t, memberPlain, list, nil)
		wantList(t, "live", r.show("r"), want)
		r.next()
		r.c.SendServer(plain)
		r.c.Expect("auth")
		r.drop()
		if got := r.lists(); len(got) != 0 {
			t.Errorf("ended before its sign-in: told %s", describe(got[0]))
		}
		r.h.s.ShowMembers("r")
		if got := r.lists(); len(got) != 1 {
			t.Errorf("named then: %d lists", len(got))
		} else {
			wantList(t, "named then", got[0], want)
		}
		// The next ends the same way.
		r.c = r.s.Accept()
		r.c.SendServer(plain)
		r.c.Expect("auth")
		r.drop()
		wantList(t, "a second", r.show("r"), want)
		// Signed in, the frame counts.
		r.c = r.s.Accept()
		r.signIn(plain, list)
		wantList(t, "signed in", r.last(), "list 2/2: bob guest_1(Me)+you")
		r.drop()
		wantList(t, "between again", r.show("r"), "list 2/2: bob guest_1(Me)+you")
	})
}

// B3, B6, B10: a new name of one who wrote, whom the people index does not
// hold, is a change; a message under the same name is none.
func TestMemberListNewNameNotIndexed(t *testing.T) {
	for _, tc := range []struct {
		name string
		to   func(r *memberRig)
	}{
		{"rooms gone", func(r *memberRig) {
			r.c.SendServer(noRoomServer)
			r.last()
		}},
		{"the room list refused", func(r *memberRig) {
			r.c.SendServer(noRoomServer)
			r.last()
			r.c.SendServer(memberPlain)
			r.c.ReplyError(r.c.Take("room_list", "").ID, -32601, "no")
			r.told()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, `{"joined":[`+listRec("r", "10", 0, "cy")+`]}`, nil)
				r.show("r")
				tc.to(r)
				r.frames(messageFrame("r", 30, "amy", "Amy"))
				wantList(t, "a writer", r.last(), "wrote 1/1: amy(Amy)")
				if r.h.s.People().Holds("amy") {
					t.Fatal("the index holds amy")
				}
				visits := func() (n int) {
					onLoop(r.h, func(l *loop) { n = l.st.members.visits })
					return
				}
				v := visits()
				r.frames(messageFrame("r", 31, "amy", "Amy"))
				r.none("the same name")
				if n := visits(); n != v {
					t.Errorf("the same name: built, %d visits", n-v)
				}
				r.frames(messageFrame("r", 32, "amy", "Amelia"))
				wantList(t, "a new name", r.last(), "wrote 1/1: amy(Amelia)")
				// Under two IDs, the newer message names the account.
				r.frames(messageFrame("r", 33, "ann", "Ann"), renameFrame("amy", "ann"))
				wantList(t, "one account", r.last(), "wrote 1/1: ann(Ann)")
				r.frames(messageFrame("r", 34, "amy", "Amelia"))
				wantList(t, "the earlier ID's name again", r.last(), "wrote 1/1: ann(Amelia)")
				// By a message in a reply too.
				r.frames([2]string{"message", `{"message_id":"40","log_id":"40","room_id":"o","from":{"user_id":"zoe"},"body":{"text":"x"},"reply_to":{"message_id":"34","log_id":"39","room_id":"r","from":{"user_id":"amy","name":"Nan"},"body":{"text":"x"}}}`})
				wantList(t, "in a reply", r.last(), "wrote 1/1: ann(Nan)")
			})
		})
	}
}

// B6, N35: a count or a list repeated as it was moves the total all the same,
// as its base is where the memberships stand then.
func TestMemberListRepeatedCount(t *testing.T) {
	rec := listRec("r", "", 50, "a", "b", "guest_1")
	const before, after = "list 4/51: guest_1(Me)=online+you a b c", "list 4/50: guest_1(Me)=online+you a b c"
	for _, tc := range []struct {
		name   string
		repeat func(r *memberRig)
	}{
		{"a count", func(r *memberRig) {
			r.frames([2]string{"room_update", `{"updated":[{"room_id":"r","log_id":"1","member_count":50}]}`})
		}},
		{"a list", func(r *memberRig) { r.frames([2]string{"room_update", joinedUpdate(rec)}) }},
		{"a listing anew", func(r *memberRig) {
			// Within one second, so that nothing else is told between.
			r.c.SendServer(noRoomServer)
			r.c.SendServer(memberPlain)
			r.c.Reply(r.c.Take("room_list", "").ID, `{"joined":[`+rec+`]}`)
			r.h.waitState(Live)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, `{"joined":[`+rec+`]}`, nil)
				r.show("r")
				r.frames(joinFrame("r", 60, "c"))
				// Told at once, so the next is a second away.
				if got := r.lists(); len(got) != 1 {
					t.Fatalf("%d lists", len(got))
				} else {
					wantList(t, "a join", got[0], before)
				}
				tc.repeat(r)
				wantList(t, "repeated", r.told(), after)
				wantList(t, "built anew", r.show("r"), after)
			})
		})
	}
}

// B4 (docs/DESIGN.md §4.3): an ID that holds invisible characters is marked
// as a look-alike, also when no other ID is like it.
func TestMemberListInvisibleID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := "bo" + string(rune(0x200b)) + "b"
		r := rig(t, memberPlain, `{"joined":[`+listRec("r", "10", 0, id, "cy")+`,`+bare("w")+`]}`, nil)
		wantList(t, "members", r.show("r"), "list 2/2: "+id+"+alike cy")
		r.frames(messageFrame("w", 20, id, ""))
		wantList(t, "who wrote", r.show("w"), "wrote 1/1: "+id+"+alike")
	})
}

// C11 (B8): no list between a sign-in and live, then one with the new
// statuses; what a connection left is told between connections.
func TestMemberListHeld(t *testing.T) {
	list := func(status string) string {
		return `{"joined":[` + listRec("r", "", 0, "bob") + `],"users":[{"user_id":"bob","status":"` + status + `"}]}`
	}
	signedIn := func(r *memberRig) string {
		r.c.SendServer(memberPlain)
		a := r.c.Expect("auth")
		r.none("signing in")
		r.c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Me"}}`)
		return r.c.Take("room_list", "").ID
	}
	for _, tc := range []struct {
		name  string
		reply func(r *memberRig, id string)
		want  string
	}{
		{"listed", func(r *memberRig, id string) { r.c.Reply(id, list("dnd")) }, "list 1/1: bob=dnd"},
		{"refused", func(r *memberRig, id string) { r.c.ReplyError(id, -32601, "no") }, "wrote 0/0:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, list("online"), nil)
				wantList(t, "first", r.show("r"), "list 1/1: bob=online")
				r.drop()
				r.h.s.ShowMembers("r")
				wantList(t, "between", r.last(), "list 1/1: bob=online")
				r.c = r.s.Accept()
				id := signedIn(r)
				r.h.s.ShowMembers("r")
				r.none("listing")
				tc.reply(r, id)
				wantList(t, "live", r.last(), tc.want)
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.show("r")
		r.next()
		r.c.SendServer(noRoomServer)
		a := r.c.Expect("auth")
		r.h.s.ShowMembers("q")
		r.none("signing in without rooms")
		r.c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Me"}}`)
		wantList(t, "live", r.last(), "wrote 0/0:")
	})
	synctest.Test(t, func(t *testing.T) {
		// A listing anew on a live connection.
		r := rig(t, memberPlain, list("online"), nil)
		r.show("r")
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["status"]}`)
		r.last()
		r.c.SendServer(memberPlain)
		rl := r.c.Take("room_list", "")
		r.h.s.ShowMembers("r")
		r.none("listing anew")
		r.c.Reply(rl.ID, list("dnd"))
		wantList(t, "listed", r.last(), "list 1/1: bob=dnd")
	})
	synctest.Test(t, func(t *testing.T) {
		// No connection was live yet.
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		r := &memberRig{t: t, h: h, c: srv.Accept(), s: srv}
		r.h.s.ShowMembers("r")
		r.none("connecting")
		r.next()
		r.none("after the first drop")
		// The next signs in and ends before it is live.
		signedIn(r)
		r.next()
		r.h.s.ShowMembers("r")
		r.none("after a sign-in that got no further")
		r.signIn(memberPlain, list("online"))
		wantList(t, "live", r.last(), "list 1/1: bob=online")
		// A live one, then one that ends before it is live: waits again.
		r.drop()
		wantList(t, "between", r.show("r"), "list 1/1: bob=online")
		r.c = r.s.Accept()
		signedIn(r)
		r.next()
		r.h.s.ShowMembers("r")
		r.none("held does not count")
	})
	synctest.Test(t, func(t *testing.T) {
		// Another account came and was not listed.
		r := rig(t, memberPlain, list("online"), nil)
		r.show("r")
		r.frames([2]string{"user", `{"you":{"user_id":"other"}}`})
		r.c.Take("room_list", "")
		r.next()
		r.h.s.ShowMembers("r")
		r.none("another account, not listed")
		r.signIn(memberPlain, list("dnd"))
		wantList(t, "live", r.last(), "list 1/1: bob=dnd")
	})
}

// C12 (B1, B6-B9): the cells of the brief's table that the other tests do not
// set, and the lines under it.
func TestMemberListStates(t *testing.T) {
	listing := `{"joined":[` + listRec("r", "", 0, "bob") + `,` + bare("two") + `],"users":[{"user_id":"bob","status":"dnd"}]}`
	// No connection live yet: none named tells nothing.
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		r := &memberRig{t: t, h: h, c: srv.Accept(), s: srv}
		r.h.s.ShowMembers("far")
		r.h.s.ShowMembers("")
		r.h.s.ShowMembers("r")
		r.signIn(memberPlain, listing)
		wantList(t, "the latest", r.last(), "list 1/1: bob=dnd")
		r.h.s.ShowMembers("")
		r.frames(userFrame(`{"user_id":"bob","status":"idle"}`))
		r.none("none named")
		wantList(t, "named again", r.show("r"), "list 1/1: bob=idle")
		wantList(t, "the same room again", r.show("r"), "list 1/1: bob=idle")
	})
	// A connection being made: told at its drop; another room waits.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, listing, nil)
		r.show("r")
		r.next()
		r.lists()
		r.c.SendServer(memberPlain)
		r.c.Expect("auth")
		r.c.Close()
		r.none("nothing waited")
		r.c = r.s.Accept()
		r.h.s.ShowMembers("two")
		r.none("connecting")
		r.c.Close()
		wantList(t, "at the drop", r.last(), "wrote 0/0:")
		r.h.s.ShowMembers("")
		r.none("none")
		r.c = r.s.Accept()
		r.h.s.ShowMembers("r")
		r.signIn(memberPlain, listing)
		wantList(t, "live again, changed", r.last(), "list 1/1: bob=dnd")
		r.next()
		r.signIn(memberPlain, listing)
		r.none("live again, the same")
		r.next()
		r.signIn(memberPlain, `{"joined":[]}`)
		// Not joined now, so asked for (M4.4a5 B1).
		wantList(t, "the source changed", r.last(), "asked 0/0 asking:")
	})
	// A live connection: rooms gone and come, the room list refused, left,
	// another account, a sign-out.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, listing, nil)
		r.show("r")
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["status"]}`)
		wantList(t, "rooms gone", r.last(), "wrote 0/0:")
		r.c.SendServer(memberPlain)
		rl := r.c.Take("room_list", "")
		r.frames(userFrame(`{"user_id":"bob","status":"idle"}`))
		r.none("rooms come")
		r.c.Reply(rl.ID, listing)
		wantList(t, "listed", r.last(), "list 1/1: bob=dnd")
		r.frames([2]string{"user", `{"you":{"user_id":"other","name":"Ot"}}`})
		rl = r.c.Take("room_list", "")
		r.none("another account")
		r.c.Reply(rl.ID, `{"joined":[`+listRec("r", "", 0, "cy")+`]}`)
		wantList(t, "its list", r.last(), "list 1/1: cy")
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status"]}`)
		r.c.SendServer(noRoomServer)
		r.last()
		r.c.SendServer(memberPlain)
		rl = r.c.Take("room_list", "")
		r.c.ReplyError(rl.ID, -32601, "no")
		synctest.Wait()
		wantList(t, "refused", r.told(), "wrote 0/0:")
		r.frames([2]string{"room_update", joinedUpdate(listRec("r", "", 0, "dee"))})
		r.none("a list all the same")
		wantList(t, "another room", r.show("two"), "wrote 0/0:")
		r.frames(messageFrame("two", 40, "amy", ""))
		r.lists()
		r.frames(messageFrame("two", 41, "bo", ""))
		r.c.Send(`{"error":{"code":-32001,"message":"bye"}}`)
		r.ends("at the sign-out", true)
	})
	// Without rooms another account is a change told as any other.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("w", 5, "guest_1", "Me"))
		wantList(t, "first", r.show("w"), "wrote 1/1: guest_1(Me)+you")
		r.frames([2]string{"user", `{"you":{"user_id":"other"}}`})
		wantList(t, "another account", r.last(), "wrote 1/1: guest_1(Me)")
		r.h.cancel()
		r.ends("at the session's end", false)
	})
	// A drop while a live connection lists anew for the same account: what
	// waits is told then, and a room named meanwhile.
	for _, tc := range []struct{ name, room, want string }{
		{"a change", "", "list 1/1: bob=idle"},
		{"a room named", "two", "wrote 1/1: amy"},
	} {
		t.Run("listing anew, dropped/"+tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, listing, nil)
				r.show("r")
				r.frames(messageFrame("two", 40, "amy", ""))
				r.frames([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`})
				r.c.Take("room_list", "")
				if tc.room == "" {
					r.frames(userFrame(`{"user_id":"bob","status":"idle"}`))
				} else {
					r.h.s.ShowMembers(tc.room)
				}
				r.none("listing anew")
				r.drop()
				wantList(t, "at the drop", r.last(), tc.want)
			})
		})
	}
	// A sign-out and the session's end tell nothing, in each state, also of
	// a change or a room that waits.
	signingIn := func(r *memberRig) {
		r.next()
		r.c.SendServer(memberPlain)
	}
	signedIn := func(r *memberRig) {
		signingIn(r)
		r.c.Reply(r.c.Expect("auth").ID, `{"you":{"user_id":"guest_1"}}`)
		r.c.Take("room_list", "")
	}
	for _, tc := range []struct {
		name string
		to   func(r *memberRig)
		out  bool // the server can end it here
	}{
		{"between", func(r *memberRig) { r.drop() }, false},
		{"connecting", (*memberRig).next, true},
		{"signing in", signingIn, true},
		{"signed in", signedIn, true},
		{"listing anew", func(r *memberRig) {
			r.frames([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`})
			r.c.Take("room_list", "")
			r.frames(userFrame(`{"user_id":"bob","status":"idle"}`))
		}, true},
	} {
		for _, signOut := range []bool{false, true} {
			if signOut && !tc.out {
				continue
			}
			t.Run(fmt.Sprintf("ends/%s/sign-out %v", tc.name, signOut), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := rig(t, memberPlain, listing, nil)
					r.show("r")
					tc.to(r)
					r.lists()
					if tc.out {
						r.h.s.ShowMembers("two")
						r.none("waits")
					}
					if signOut {
						r.c.Send(`{"error":{"code":-32001,"message":"bye"}}`)
					} else {
						r.h.cancel()
					}
					r.ends(tc.name, signOut)
				})
			})
		}
	}
	// The store lets the list go at its limits: a joined room with no row
	// past the limit of rooms. Those who wrote are left.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[`+listRec("first", "", 0, "x")+`]}`, func(c *Config) { c.Limits = store.Limits{Rooms: 1} })
		r.frames([2]string{"room_update", joinedUpdate(listRec("r", "", 0, "bob"))})
		wantList(t, "a list", r.show("r"), "list 1/1: bob")
		for i := range 20 {
			r.frames([2]string{"room_update", joinedUpdate(listRec("r"+strconv.Itoa(i), "", 0, "x"))})
		}
		wantList(t, "let go", r.last(), "wrote 0/0:")
	})
	// Messages let go between connections take their writers with the next
	// list told, and not before.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("w", 5, "amy", ""), messageFrame("w", 6, "bo", ""))
		wantList(t, "first", r.show("w"), "wrote 2/2: amy bo")
		r.drop()
		r.h.s.cmds <- func(*loop) { r.h.s.st.store.Trim("w", 6) }
		if got := r.lists(); len(got) != 0 {
			t.Errorf("let go: told %s", describe(got[0]))
		}
		r.h.s.ShowMembers("w")
		if got := r.lists(); len(got) != 1 {
			t.Errorf("the next list: %d lists", len(got))
		} else {
			wantList(t, "the next list", got[0], "wrote 1/1: bo")
		}
	})
	// A snapshot in a reply that moves a message takes its writer too.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		// The index counts bo already: the reply itself is no change.
		r.frames(messageFrame("w", 5, "amy", ""), messageFrame("o", 6, "bo", ""))
		wantList(t, "first", r.show("w"), "wrote 1/1: amy")
		r.frames([2]string{"message", `{"message_id":"20","log_id":"20","room_id":"o","from":{"user_id":"bo"},"body":{"text":"x"},"reply_to":{"message_id":"5","log_id":"9","room_id":"o","prev_room_id":"w","from":{"user_id":"amy"},"body":{"text":"x"}}}`})
		wantList(t, "moved in a reply", r.last(), "wrote 0/0:")
	})
	// A message that moves to another room takes its writer.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("w", 5, "amy", ""))
		wantList(t, "first", r.show("w"), "wrote 1/1: amy")
		r.frames([2]string{"message", `{"message_id":"5","log_id":"9","room_id":"o","prev_room_id":"w","from":{"user_id":"amy"},"body":{"text":"x"}}`})
		wantList(t, "moved", r.last(), "wrote 0/0:")
	})
}

// C13 (B10): the work of a build, and what is kept between builds.
func TestMemberListWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := make([]string, 10_000)
		for i := range ids {
			ids[i] = "u" + strconv.Itoa(i)
		}
		r := rig(t, memberServer, `{"joined":[`+listRec("r", "10", 0, ids...)+`,`+listRec("two", "10", 0, "u1", "u2")+`]}`, nil)
		if l := r.show("r"); l.Held != len(ids) {
			t.Fatalf("held %d", l.Held)
		}
		work := func() (visits, cleans int) {
			onLoop(r.h, func(l *loop) { visits, cleans = l.st.members.visits, l.st.members.cleans })
			return
		}
		v, c := work()
		r.frames(userFrame(`{"user_id":"u5","status":"dnd"}`))
		r.last()
		v2, c2 := work()
		if v2-v != len(ids) || c2 != c {
			t.Errorf("%d visits, %d cleaned", v2-v, c2-c)
		}
		r.frames(userFrame(`{"user_id":"stranger","status":"dnd"}`))
		r.none("a user not in the list")
		if v3, _ := work(); v3 != v2 {
			t.Errorf("built: %d visits", v3-v2)
		}
		r.show("two")
		onLoop(r.h, func(l *loop) {
			if n, w := len(l.st.members.keys), len(l.st.users.watched); n != 2 || w != 2 {
				t.Errorf("kept %d keys, %d watched", n, w)
			}
		})
		r.h.s.ShowMembers("")
		synctest.Wait()
		onLoop(r.h, func(l *loop) {
			if n, w := len(l.st.members.keys), len(l.st.users.watched); n != 0 || w != 0 {
				t.Errorf("none named: kept %d keys, %d watched", n, w)
			}
		})
	})
	// M4.4a5 B6: a build of an answer of 10,000 people after one new people
	// index visits each once and cleans no name.
	synctest.Test(t, func(t *testing.T) {
		ids := make([]string, MaxAskedPeople)
		for i := range ids {
			ids[i] = "u" + strconv.Itoa(i)
		}
		r := rig(t, memberPlain, noRooms, nil)
		r.c.Reply(r.open("far"), answerFar(0, ids...))
		if l := r.last(); l.Held != len(ids) {
			t.Fatalf("held %d", l.Held)
		}
		work := func() (visits, cleans, builds int) {
			onLoop(r.h, func(l *loop) {
				visits, cleans, builds = l.st.members.visits, l.st.members.cleans, l.st.people.builds
			})
			return
		}
		v, c, b := work()
		r.frames([2]string{"room_update", joinedUpdate(listRec("o", "", 0, "stranger"))})
		time.Sleep(time.Minute)
		r.lists()
		v2, c2, b2 := work()
		if b2-b != 1 || v2-v != len(ids) || c2 != c {
			t.Errorf("%d index builds, %d visits, %d cleaned", b2-b, v2-v, c2-c)
		}
	})
}

// C14 (B3): hostile text in names, roles, statuses and IDs does no harm, is
// told raw and reaches no log line.
func TestMemberListHostile(t *testing.T) {
	const mark = "EVILTEXT"
	quoted, err := json.Marshal(mark+hostile.Escapes+hostile.Bidi, noticeOpts)
	if err != nil {
		t.Fatal(err)
	}
	bad := string(quoted)
	// An ID with escapes is no valid one, and no member; one with bidi
	// controls is. The store takes any as a message's from.
	quotedID, err := json.Marshal(mark + hostile.Bidi)
	if err != nil {
		t.Fatal(err)
	}
	badID := string(quotedID)
	var log bytes.Buffer
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[`+bare("w")+`,{"room_id":"r","log_id":"1","members":[{"user_id":`+bad+`},{"user_id":`+badID+`},{"user_id":""},7,{"user_id":"b"}],"member_count":-5}],"users":[{"user_id":"b","name":`+bad+`,"status":`+bad+`,"roles":[`+bad+`],"seen":`+bad+`}]}`,
			func(c *Config) {
				c.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
			})
		l := r.show("r")
		has := func(l MemberList, ok func(ListedMember) bool) bool { return slices.ContainsFunc(l.People, ok) }
		if l.Held != 2 || l.Total != 2 || !has(l, func(p ListedMember) bool { return strings.Contains(p.Name, mark) }) ||
			!has(l, func(p ListedMember) bool { return p.UserID == mark+hostile.Bidi }) {
			t.Errorf("%q", describe(l))
		}
		r.frames(renameFrame("b", "c"), messageFrame("w", 5, "c", ""),
			[2]string{"message", `{"message_id":"6","log_id":"6","room_id":"w","from":{"user_id":` + bad + `,"name":` + bad + `},"body":{"text":"x"}}`})
		if l := r.show("w"); l.Held != 2 || !has(l, func(p ListedMember) bool {
			return strings.HasPrefix(p.UserID, mark) && strings.Contains(p.UserID, "\x1b")
		}) {
			t.Errorf("%q", describe(l))
		}
		r.h.s.ShowMembers(mark + hostile.All)
		r.last()
	})
	if strings.Contains(log.String(), mark) {
		t.Errorf("logged: %s", log.String())
	}
}

// Membership is what B2 reads of the store.
func TestMemberListReadsMemberships(t *testing.T) {
	s := store.New(store.Config{})
	if joined, held := s.Membership("r", "a"); joined || held {
		t.Error("no room")
	}
	s.ApplyMembership([]byte(`{"log_id":"1","room_id":"r","members":[{"user":{"user_id":"a"},"joined":false}]}`))
	if joined, held := s.Membership("r", "a"); joined || !held {
		t.Errorf("%v %v", joined, held)
	}
	if joined, held := s.Membership("r", "b"); joined || held {
		t.Errorf("%v %v", joined, held)
	}
}
