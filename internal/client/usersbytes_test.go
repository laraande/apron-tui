package client

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The limits are written out here, so that a changed constant fails a test.
const (
	wantUserBytes = 32 << 20 // docs/DESIGN.md §4.6
	wantNameBytes = 4096
)

// heldUserBytes is the bytes of the strings the kept users hold: each kept
// user_id and name, and both ids of each link to an earlier user_id.
func heldUserBytes(h *harness) int {
	synctest.Wait()
	n := 0
	onLoop(h, func(l *loop) {
		for uid, u := range l.st.users.m {
			n += len(uid) + len(u.name)
		}
		for old, nu := range l.st.users.owner {
			n += len(old) + len(nu)
		}
	})
	return n
}

// Fix kept-users-byte-cap F1, F3: past 32 MiB the kept users are trimmed to
// nine tenths of it, those in no kept member list who wrote no kept message
// first, then the least recently changed; your own stays.
func TestKeptUsersByteCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"ada","name":"Ada"},{"user_id":"h1","name":"H"}]}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"h1"},"body":{"text":"hi"}}`)
		// A member who wrote nothing.
		c.Notify("room_update", `{"joined":[{"room_id":"r1","log_id":"100","latest_log_id":"100","history_log_id":"100","members":[{"user_id":"ada"},{"user_id":"m1","name":"M"}]}]}`)
		synctest.Wait()
		// 9,000 names of 4,000 bytes: 34 MiB, far fewer than MaxUsers.
		name := strings.Repeat("n", 4000)
		onLoop(h, func(l *loop) {
			for i := range 9000 {
				l.st.users.set("u"+strconv.Itoa(i), name)
			}
		})
		c.Notify("room_update", `{"users":[{"user_id":"new","name":"New"}]}`)
		got := keptNames(h)
		// One user is about 4,005 bytes: the trim stops at the first that
		// brings the total to nine tenths.
		most := wantUserBytes / 10 * 9
		if n := heldUserBytes(h); n > most || n < most-8<<10 {
			t.Errorf("%d bytes of kept users, want at most %d and close to it", n, most)
		}
		for uid, want := range map[string]bool{"ada": true, "h1": true, "m1": true, "new": true, "u8999": true, "u0": false, "u1": false} {
			if _, ok := got[uid]; ok != want {
				t.Errorf("%s kept: %v, want %v", uid, ok, want)
			}
		}
	})
}

// F2: a kept name is cut to 4,096 bytes, at a rune's start.
func TestKeptNameCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		at := strings.Repeat("a", wantNameBytes)
		wide := strings.Repeat("é", wantNameBytes/2)
		c.Notify("room_update", `{"users":[{"user_id":"at","name":"`+at+`"},{"user_id":"past","name":"`+at+`b"},`+
			`{"user_id":"rune","name":"a`+wide+`"}]}`)
		got := keptNames(h)
		for uid, want := range map[string]string{"at": at, "past": at, "rune": "a" + wide[:wantNameBytes-2]} {
			if got[uid] != want {
				t.Errorf("%s: %d bytes kept, want the first %d", uid, len(got[uid]), len(want))
			}
		}
	})
}

// F1, F4: the user_ids count too, and so do the links between ids that have
// no kept name yet, which go first; an honest link after them is kept.
func TestKeptUsersLinkBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		synctest.Wait()
		long := strings.Repeat("i", 1<<20)
		onLoop(h, func(l *loop) {
			for i := range 20 {
				l.st.users.renamed("o"+strconv.Itoa(i)+long, "n"+strconv.Itoa(i)+long)
			}
		})
		c.Notify("user", `{"new":{"user_id":"cy","name":"Cy"}}`)
		if n := heldUserBytes(h); n > wantUserBytes {
			t.Errorf("%d bytes of ids, want at most %d", n, wantUserBytes)
		}
		c.Notify("user", `{"new":{"user_id":"mo2"},"old":{"user_id":"mo"}}`)
		c.Notify("user", `{"new":{"user_id":"mo2","name":"Mo"}}`)
		wantKept(t, h, "after the trim", map[string]string{"bo": "Bo", "cy": "Cy", "mo": "Mo", "mo2": "Mo"})
	})
}

// freshBytes counts what k holds anew, to check its running total.
func freshBytes(k *keptUsers) int {
	n := 0
	for uid, u := range k.m {
		n += len(uid) + len(u.name)
	}
	for old, nu := range k.owner {
		n += len(old) + len(nu)
	}
	return n
}

// F1 (C2): the running total equals a fresh count after any sequence of the
// changes of the kept users, with few ids, so that they meet.
func TestKeptUsersByteTotal(t *testing.T) {
	ids := []string{"", "a", "bb", "ccc", "dddd", "eeeee", "ffffff"}
	names := []string{"", "x", "yy", strings.Repeat("n", wantNameBytes+1), strings.Repeat("é", wantNameBytes)}
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 1))
		var k keptUsers
		for step := range 400 {
			id, old := ids[r.IntN(len(ids))], ids[r.IntN(len(ids))]
			u := proto.User{UserID: id}
			switch r.IntN(4) {
			case 0:
				u.Name = proto.Some(names[r.IntN(len(names))])
			case 1:
				u.Name = proto.Some(old)
			}
			op := r.IntN(10)
			switch op {
			case 0:
				k.set(id, names[r.IntN(len(names))])
			case 1:
				k.replace(u)
			case 2:
				k.merge(u)
			case 3:
				k.renamed(old, id)
			case 4:
				k.reused(id, old)
			case 5:
				k.exists(id)
			case 6:
				k.forget(id)
			case 7:
				k.drop(id)
			case 8:
				k.letPendGo()
			case 9:
				k.link(old, id+"+")
			}
			if want := freshBytes(&k); k.bytes != want {
				t.Fatalf("seed %d step %d op %d (%q, %q): total %d, a fresh count %d", seed, step, op, id, old, k.bytes, want)
			}
		}
	}
}

// F2, N203 (C3): a kept name is cut, and a copy: it does not hold the long
// one.
func TestN203_KeptNameCut(t *testing.T) {
	long := strings.Repeat("n", 1<<20)
	var k keptUsers
	k.set("a", long)
	got, _ := k.name("a")
	if len(got) != wantNameBytes || unsafe.StringData(got) == unsafe.StringData(long) {
		t.Errorf("%d bytes kept, shared with the long name: %v", len(got), unsafe.StringData(got) == unsafe.StringData(long))
	}
}

// F2, F6: an account's earlier user_ids hold one copy of its cut name, not
// one each: a frame of long names does not take 65 times its bytes.
func TestKeptNameCutSharedWithOldIDs(t *testing.T) {
	var k keptUsers
	for i := range maxOldIDs {
		k.renamed("o"+strconv.Itoa(i), "a")
	}
	k.set("a", strings.Repeat("n", wantNameBytes+1))
	want, _ := k.name("a")
	for i := range maxOldIDs {
		got, _ := k.name("o" + strconv.Itoa(i))
		if got != want || unsafe.StringData(got) != unsafe.StringData(want) {
			t.Fatalf("o%d: %d bytes, a copy of its own", i, len(got))
		}
	}
}

// F2 (C3): at any offset of a rune, and with bytes that are none before the
// cut, the kept name is a valid prefix of at most 4,096 bytes.
func FuzzKeptNameCut(f *testing.F) {
	for _, tail := range []string{"a", "é", "€", "𝄞", "\x80", "\xc3", "\xff\x80\x80\x80\x80\x80"} {
		for off := range 5 {
			f.Add(wantNameBytes-off, tail)
		}
	}
	f.Add(0, "\x80")
	f.Fuzz(func(t *testing.T, pad int, tail string) {
		if pad < 0 || pad > 2*wantNameBytes || tail == "" || len(tail) > 64 {
			return
		}
		name := strings.Repeat("a", pad) + strings.Repeat(tail, 1+wantNameBytes/len(tail)/4) + "zzzz"
		var k keptUsers
		k.set("u", name)
		got, _ := k.name("u")
		switch {
		case len(name) <= wantNameBytes:
			if got != name {
				t.Fatalf("%d bytes changed to %d", len(name), len(got))
			}
		case len(got) > wantNameBytes || !strings.HasPrefix(name, got):
			t.Fatalf("%d bytes kept, or no prefix", len(got))
		case utf8.ValidString(name) && (!utf8.ValidString(got) || len(got) < wantNameBytes-3):
			t.Fatalf("%d bytes kept of a valid name, valid: %v", len(got), utf8.ValidString(got))
		case len(got) > 0:
			if r, size := utf8.DecodeLastRuneInString(got); r == utf8.RuneError && size == 1 {
				t.Fatalf("the kept name ends in a broken rune: %q", got[len(got)-4:])
			}
		}
	})
}

// F3 (C4): with the users of kept messages alone past 32 MiB, the others go
// first, however new, then the least recently changed of them; you stay.
func TestKeptUsersByteCapHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		long := strings.Repeat("i", 1<<20)
		const held = 40
		id := func(i int) string { return "h" + strconv.Itoa(i) + long }
		for i := range held {
			n := strconv.Itoa(101 + i)
			c.Notify("message", `{"message_id":"`+n+`","log_id":"`+n+`","room_id":"a","from":{"user_id":"`+id(i)+`"},"body":{"text":"hi"}}`)
		}
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := range held {
				l.st.users.set(id(i), "H")
			}
			l.st.users.set("fresh"+long, "F")
			l.capUsers()
		})
		got := keptNames(h)
		if _, ok := got["ada"]; !ok {
			t.Error("you were dropped")
		}
		if _, ok := got["fresh"+long]; ok {
			t.Error("a user of no kept message stayed")
		}
		first := 0
		for first < held {
			if _, ok := got[id(first)]; ok {
				break
			}
			first++
		}
		if first == 0 || first == held {
			t.Fatalf("%d of the %d held users dropped", first, held)
		}
		for i := first; i < held; i++ {
			if _, ok := got[id(i)]; !ok {
				t.Errorf("h%d dropped, newer than a kept one", i)
			}
		}
		if n := heldUserBytes(h); n > wantUserBytes/10*9 {
			t.Errorf("%d bytes kept", n)
		}
	})
}

// fill keeps n users named name, their ids from prefix.
func fill(k *keptUsers, prefix string, n int, name string) {
	for i := range n {
		k.set(prefix+strconv.Itoa(i), name)
	}
}

// F4 (C5): with links that wait for a name past the limit and the kept
// users under it, no kept user goes, not even from above nine tenths.
func TestKeptUsersPendingLinksGoFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100(t, nil)
		long := strings.Repeat("i", 1<<20)
		onLoop(h, func(l *loop) {
			k := &l.st.users
			fill(k, "u", 7700, strings.Repeat("n", 4000)) // 29 MiB
			users := len(k.m)
			k.renamed("o1"+long, "n1"+long)
			k.renamed("o2"+long, "n2"+long)
			if n := freshBytes(k); n <= wantUserBytes {
				t.Fatalf("%d bytes, the case needs more than the limit", n)
			}
			l.capUsers()
			if len(k.m) != users || len(k.pend) != 0 || len(k.owner) != 0 {
				t.Errorf("%d users of %d, %d links waiting", len(k.m), users, len(k.pend))
			}
		})
	})
}

// F5 (C6): each limit trims below itself only when it is the one passed;
// past both, one trim meets both.
func TestKeptUsersBothLimits(t *testing.T) {
	long := strings.Repeat("i", 1<<20)
	for _, tc := range []struct {
		name  string
		setup func(k *keptUsers)
		check func(k *keptUsers) bool
	}{
		{"both", func(k *keptUsers) {
			fill(k, "u", MaxUsers+10, strings.Repeat("n", 800))
		}, func(k *keptUsers) bool { return len(k.m) <= keepUsers && freshBytes(k) <= wantUserBytes/10*9 }},
		{"bytes, more users than the count keeps", func(k *keptUsers) {
			fill(k, long, 33, "H")
			fill(k, "u", 46_000, "U")
		}, func(k *keptUsers) bool { return len(k.m) > keepUsers && freshBytes(k) <= wantUserBytes/10*9 }},
		{"count, more bytes than the trim keeps", func(k *keptUsers) {
			fill(k, "u", MaxUsers, "U")
			fill(k, long, 30, "H")
		}, func(k *keptUsers) bool { return len(k.m) == keepUsers && freshBytes(k) > wantUserBytes/10*9 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, _ := liveAt100(t, nil)
				onLoop(h, func(l *loop) {
					tc.setup(&l.st.users)
					l.capUsers()
					if k := &l.st.users; !tc.check(k) {
						t.Errorf("%d users, %d bytes", len(k.m), freshBytes(k))
					}
				})
			})
		})
	}
}

// F6 (C7): after a trim, 3 MiB of further names start no second one; the
// next comes once the limit is passed again.
func TestKeptUsersByteTrimsAreRare(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100(t, nil)
		name := strings.Repeat("n", 4000)
		onLoop(h, func(l *loop) {
			k := &l.st.users
			fill(k, "u", 9000, name)
			l.capUsers()
			held, passes := freshBytes(k), 0
			start := held
			// held is counted here, not read from k: only a trim takes away.
			add := func(prefix string, upTo int) {
				for i := 0; held < upTo && passes == 0; i++ {
					id := prefix + strconv.Itoa(i)
					k.set(id, name)
					held += len(id) + len(name)
					n := len(k.m)
					l.capUsers()
					if len(k.m) < n {
						passes++
					}
				}
			}
			add("v", start+3<<20)
			if passes != 0 {
				t.Fatalf("%d trims in 3 MiB", passes)
			}
			add("w", wantUserBytes+8<<10)
			if passes != 1 {
				t.Errorf("%d trims past the limit, want 1", passes)
			}
		})
	})
}

// F2, N168 (C8): a cleared name and a name left out stay apart after a cut
// name.
func TestKeptNameCutThenClearedOrLeftOut(t *testing.T) {
	var k keptUsers
	long := proto.User{UserID: "a", Name: proto.Some(strings.Repeat("n", wantNameBytes+1))}
	k.replace(long)
	k.merge(proto.User{UserID: "a", Name: proto.Some("")})
	if n, ok := k.name("a"); !ok || n != "" || k.absent("a") {
		t.Errorf("cleared: %q, kept %v, absent %v", n, ok, k.absent("a"))
	}
	k.replace(long)
	k.replace(proto.User{UserID: "a"})
	if n, ok := k.name("a"); !ok || n != "" || !k.absent("a") {
		t.Errorf("left out: %q, kept %v, absent %v", n, ok, k.absent("a"))
	}
}

// F2 (C9): a name over 4,096 bytes that comes again, unchanged, is no
// change: no room is sent again and no YouUpdated for your own.
func TestKeptLongNameAgainIsNoChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		long := strings.Repeat("n", wantNameBytes+10)
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","name":"Ada","status":"online"}`)
		c.Notify("room_update", `{"joined":[{"room_id":"r1","log_id":"100","latest_log_id":"100","history_log_id":"100","private":true,"members":[{"user_id":"ada"},{"user_id":"ken"}]}]}`)
		users := `{"users":[{"user_id":"ada","name":"` + long + `"},{"user_id":"ken","name":"` + long + `"}]}`
		collect(h)
		c.Notify("room_update", users)
		evs := collect(h)
		if _, ok := lastRoom(evs, "r1"); !ok || len(eventsOf[YouUpdated](evs)) != 1 {
			t.Fatalf("first: the case needs the room sent again and a YouUpdated: %d events", len(evs))
		}
		c.Notify("room_update", users)
		evs = collect(h)
		if _, ok := lastRoom(evs, "r1"); ok || len(eventsOf[YouUpdated](evs)) != 0 {
			t.Errorf("again: the room sent again %v, %d YouUpdated", ok, len(eventsOf[YouUpdated](evs)))
		}
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"`+long+`","status":"dnd"}}`)
		if y := youUpdates(h); len(y) != 0 {
			t.Errorf("a me result with the same name: %d YouUpdated", len(y))
		}
	})
}

// F2: each event that tells the UI your name carries the kept, cut one, so
// that your unsent rows and your delivered ones are named alike.
func TestN203_YourNameIsToldCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cut := strings.Repeat("n", wantNameBytes)
		long := func(end string) string { return cut + end }
		check := func(what string, got []proto.User, uid, want string) {
			t.Helper()
			if len(got) != 1 || got[0].UserID != uid || got[0].Name.V != want {
				t.Errorf("%s: %d events, want one with the name cut to %d bytes", what, len(got), len(want))
			}
		}
		you := func(evs []Event) (out []proto.User) {
			for _, e := range eventsOf[YouUpdated](evs) {
				out = append(out, e.You)
			}
			return out
		}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(bothServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada","name":"`+long("1")+`"}}`)
		rl := c.Take("room_list", "")
		var in []proto.User
		for _, e := range eventsOf[SignedIn](collect(h)) {
			in = append(in, e.You)
		}
		check("sign-in", in, "ada", cut)
		c.Reply(rl.ID, listing())
		collect(h)

		c.Notify("user", `{"you":{"user_id":"ada","name":"`+long("2")+`"}}`)
		check("user notification", you(collect(h)), "ada", cut)

		if _, err := h.s.SetName("Ada"); err != nil {
			t.Fatal(err)
		}
		f := c.Take("me", "")
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"m`+long("3")+`"}}`)
		evs := collect(h)
		check("name write", you(evs), "ada", "m"+cut[1:])
		var done []NameDone
		for _, e := range eventsOf[OutboxChanged](evs) {
			done = append(done, e.Names...)
		}
		if len(done) != 1 || !done[0].Named || done[0].Got != "m"+cut[1:] {
			t.Errorf("the end of the name write: %d events, want one with the name cut to %d bytes", len(done), len(cut))
		}

		h.s.SetStatus(StatusDND)
		f = c.Take("me", `{"status":"dnd"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"`+long("4")+`","status":"dnd"}}`)
		check("status result", you(collect(h)), "ada", cut)

		c.Notify("room_update", `{"users":[{"user_id":"ada","name":"r`+long("5")+`"}]}`)
		check("room_update", you(collect(h)), "ada", "r"+cut[1:])

		c.Notify("user", `{"old":{"user_id":"ada"},"you":{"user_id":"ada2","name":"`+long("6")+`"}}`)
		var ch []proto.User
		for _, e := range eventsOf[IdentityChanged](collect(h)) {
			ch = append(ch, e.You)
		}
		check("identity change", ch, "ada2", cut)
	})
}

// N142: a kept name may be the start of a longer one past 4,092 bytes,
// so /nick with such a name is always sent; a shorter one is compared.
func TestN142_NickLongNameIsSent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		held, typed int
		sent        bool
	}{
		{"the first 4,096 bytes of a longer name", 4200, 4096, true},
		{"the same longer name", 4200, 4200, true},
		{"a whole name of 4,096 bytes", 4096, 4096, true},
		{"the longest name compared", 4092, 4092, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				namedLive(h, c, "u1", strings.Repeat("n", tc.held))
				if _, err := h.s.SetName(strings.Repeat("n", tc.typed)); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if _, ok := c.TryTake("me", ""); ok != tc.sent {
					t.Errorf("sent %v, want %v", ok, tc.sent)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N142: a /nick over 4,092 bytes that the server applied, its reply lost:
// the name held never counts as equal, so it is sent again within the
// resend window (N4), and past it ends as failed, which may have been
// applied; a shorter name is found held, however late.
func TestN142_NickLongNameAfterALostReply(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes int
		after time.Duration
		want  string // "done", "resent", "expired"
	}{
		{"long, within the window", 4200, 0, "resent"},
		{"long, past the window", 4200, ResendWindow + time.Second, "expired"},
		{"the longest name compared, within the window", 4092, 0, "done"},
		{"the longest name compared, past the window", 4092, ResendWindow + time.Second, "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				namedLive(h, c, "u1", "Old")
				name := strings.Repeat("n", tc.bytes)
				k, err := h.s.SetName(name)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f := c.Take("me", "")
				time.Sleep(tc.after)
				c.Close()
				h.outbox() // past the Backoff
				n := srv.Accept()
				n.SendServer(guestServer)
				a := n.Expect("auth")
				n.Reply(a.ID, `{"you":{"user_id":"u1","name":"`+name+`"}}`)
				rl := n.Expect("room_list")
				n.Reply(rl.ID, generalList)
				h.waitState(Live)
				synctest.Wait()
				g, sent := n.TryTake("me", "")
				if sent != (tc.want == "resent") {
					t.Fatalf("sent again %v, want %s", sent, tc.want)
				}
				switch tc.want {
				case "resent":
					if g.ID != f.ID || string(g.Params) != string(f.Params) {
						t.Errorf("sent again as %s, want %s with the same params", g.ID, f.ID)
					}
				case "expired":
					if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != Expired || !e.MayBePosted {
						t.Errorf("state %v, failure %+v, may be posted %v", e.State, e.Failure, e.MayBePosted)
					}
				case "done":
					if ob := h.outbox(); len(ob) != 0 {
						t.Errorf("%d entries left", len(ob))
					}
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N142: a cut never leaves fewer bytes than a name that is compared has, so
// a cut name is never taken for a whole one, whatever its last rune.
func TestN142_CutNameNeverHolds(t *testing.T) {
	for _, r := range []string{"a", "é", "€", "𝄞"} {
		for off := range 4 {
			cut := keptName(strings.Repeat("a", off) + strings.Repeat(r, wantNameBytes))
			if NameHeld(cut, cut) {
				t.Errorf("%q after %d: a cut name of %d bytes holds", r, off, len(cut))
			}
		}
	}
	if !NameHeld("Ada", "Ada") || NameHeld("Ada", "ada") {
		t.Error("a short name is compared exactly")
	}
}
