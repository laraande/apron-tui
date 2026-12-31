package safeget

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func ips(list ...string) []netip.Addr {
	out := make([]netip.Addr, len(list))
	for i, s := range list {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

// resolving is a resolver that gives list for every name.
func resolving(list ...string) func(context.Context, string) ([]netip.Addr, error) {
	return func(context.Context, string) ([]netip.Addr, error) { return ips(list...), nil }
}

// subnets are the interfaces of a test's computer.
func subnets(list ...string) func() ([]net.Addr, error) {
	return func() ([]net.Addr, error) {
		var out []net.Addr
		for _, s := range list {
			ip, n, err := net.ParseCIDR(s)
			if err != nil {
				return nil, err
			}
			out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
		}
		return out, nil
	}
}

// M4.3a2 C2 (B2): each range at its first and last address and just
// outside, each written as numbers and through a name.
func TestOwnNetworkRanges(t *testing.T) {
	const top = "ffff:ffff:ffff:ffff:ffff:ffff:ffff"
	in := []string{
		"10.0.0.0", "10.255.255.255", "172.16.0.0", "172.31.255.255",
		"192.168.0.0", "192.168.255.255", "fc00::", "fdff:" + top,
		"169.254.0.0", "169.254.255.255", "fe80::", "febf:" + top,
		"100.64.0.0", "100.127.255.255", "127.0.0.0", "127.255.255.255", "::1",
		"0.0.0.0", "::", "224.0.0.0", "239.255.255.255", "ff00::", "ffff:" + top,
		"::ffff:10.0.0.1", "::ffff:127.0.0.1", "::ffff:0.0.0.0",
		"64:ff9b::a00:1", "64:ff9b::7f00:1", "64:ff9b::c0a8:101",
		// The subnets of the interfaces.
		"203.0.113.0", "203.0.113.255", "::ffff:203.0.113.9", "64:ff9b::cb00:7109",
		"2001:db8:1::", "2001:db8:1:0:ffff:ffff:ffff:ffff",
	}
	out := []string{
		"9.255.255.255", "11.0.0.0", "172.15.255.255", "172.32.0.0",
		"192.167.255.255", "192.169.0.0", "fbff:" + top, "fe00::",
		"169.253.255.255", "169.255.0.0", "fe7f:" + top, "fec0::",
		"100.63.255.255", "100.128.0.0", "126.255.255.255", "128.0.0.0", "::2",
		"0.0.0.1", "223.255.255.255", "240.0.0.0", "feff:" + top,
		"::ffff:8.8.8.8", "64:ff9b::808:808", "64:ff9b:0:0:0:1:a00:1",
		"203.0.112.255", "203.0.114.0", "2001:db8:0:" + "ffff:ffff:ffff:ffff:ffff",
		"2001:db8:1:1::",
	}
	o := Options{Interfaces: subnets("203.0.113.7/24", "2001:db8:1::7/64")}
	for _, list := range []struct {
		addresses []string
		want      error
	}{{in, ErrOwnNetwork}, {out, nil}} {
		for _, a := range list.addresses {
			o.Resolve = func(context.Context, string) ([]netip.Addr, error) {
				t.Errorf("%s: looked up", a)
				return nil, errors.New("no")
			}
			if _, err := judge(t.Context(), a, o); !errors.Is(err, list.want) {
				t.Errorf("%s as numbers: %v, want %v", a, err, list.want)
			}
			o.Resolve = resolving(a)
			if _, err := judge(t.Context(), "name.example", o); !errors.Is(err, list.want) {
				t.Errorf("%s through a name: %v, want %v", a, err, list.want)
			}
		}
	}
	// A zone, which a resolver may give, hides nothing.
	o.Resolve = resolving("2001:db8:1::5%en0")
	if _, err := judge(t.Context(), "name.example", o); !errors.Is(err, ErrOwnNetwork) {
		t.Errorf("with a zone: %v", err)
	}
	// Interfaces that can't be read add nothing.
	o.Interfaces = func() ([]net.Addr, error) { return nil, errors.New("no") }
	for a, want := range map[string]error{"203.0.113.9": nil, "10.0.0.1": ErrOwnNetwork} {
		if _, err := judge(t.Context(), a, o); !errors.Is(err, want) {
			t.Errorf("no interfaces, %s: %v", a, err)
		}
	}
}

// listed is a fetch of one listed address that nobody asked for, from a
// server on another machine. Its dials are noted, and fail.
type listed struct {
	o     Options
	mu    sync.Mutex
	dials []string
}

func newListed() *listed {
	l := &listed{o: options()}
	l.o.OwnNetwork = true
	l.o.Interfaces = subnets()
	l.o.DialContext = func(_ context.Context, _, address string) (net.Conn, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.dials = append(l.dials, address)
		return nil, errDialed
	}
	return l
}

func (l *listed) get(ctx context.Context, origin string) error {
	_, err := Get(ctx, "wss://chat.example/ws", origin+"/a", NewOrigins([]string{origin}), l.o)
	return err
}

// M4.3a2 C3 (B2): the interfaces are read again for the next fetch.
func TestOwnNetworkInterfacesReadAgain(t *testing.T) {
	l := newListed()
	l.o.Resolve = resolving("203.0.113.9")
	l.o.Interfaces = subnets("203.0.113.1/24")
	if err := l.get(t.Context(), "https://m.example"); !errors.Is(err, ErrOwnNetwork) {
		t.Errorf("on it: %v", err)
	}
	l.o.Interfaces = subnets("198.51.100.1/24")
	if err := l.get(t.Context(), "https://m.example"); !errors.Is(err, ErrNoAnswer) || len(l.dials) != 1 {
		t.Errorf("moved: %v, dials %v", err, l.dials)
	}
}

// M4.3a2 C4 (B3): one address of several on your own network, and nothing is
// contacted; a name is looked up once and only the judged address dialed; a
// localhost name and numbers are not looked up.
func TestOwnNetworkJudgesWhatItDials(t *testing.T) {
	l := newListed()
	l.o.Resolve = resolving("93.184.216.34", "2606:2800:220:1::1", "192.168.1.1")
	if err := l.get(t.Context(), "https://m.example"); !errors.Is(err, ErrOwnNetwork) || len(l.dials) != 0 {
		t.Errorf("one of three: %v, dials %v", err, l.dials)
	}
	var lookups atomic.Int32
	l.o.Resolve = func(context.Context, string) ([]netip.Addr, error) {
		if lookups.Add(1) == 1 {
			return ips("93.184.216.34"), nil
		}
		return ips("127.0.0.1"), nil
	}
	if err := l.get(t.Context(), "https://m.example:8443"); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("once: %v", err)
	}
	if lookups.Load() != 1 || !slices.Equal(l.dials, []string{"93.184.216.34:8443"}) {
		t.Errorf("%d lookups, dials %v", lookups.Load(), l.dials)
	}
	l.dials = nil
	l.o.Resolve = func(context.Context, string) ([]netip.Addr, error) {
		t.Error("looked up")
		return nil, errors.New("no")
	}
	if err := l.get(t.Context(), "https://93.184.216.34"); !errors.Is(err, ErrNoAnswer) || len(l.dials) != 1 {
		t.Errorf("public numbers: %v, dials %v", err, l.dials)
	}
	l.dials = nil
	if err := l.get(t.Context(), "https://10.1.2.3"); !errors.Is(err, ErrOwnNetwork) {
		t.Errorf("private numbers: %v", err)
	}
	// A localhost name is listed for a loopback server only.
	for _, origin := range []string{"http://localhost:9000", "http://a.localhost:9000", "http://127.0.0.1:9000"} {
		_, err := Get(t.Context(), "ws://127.0.0.1:8000/ws", origin+"/a", NewOrigins([]string{origin}), l.o)
		if !errors.Is(err, ErrOwnNetwork) {
			t.Errorf("%s: %v", origin, err)
		}
	}
	if len(l.dials) != 0 {
		t.Errorf("dialed %v", l.dials)
	}
}

// M4.3a2 C5 (B4): the server's own address is not judged.
func TestOwnNetworkNotTheServersOwn(t *testing.T) {
	l := newListed()
	l.o.Interfaces = func() ([]net.Addr, error) {
		t.Error("judged")
		return nil, nil
	}
	for _, server := range []string{"ws://127.0.0.1:8000/ws", "wss://10.0.0.1/ws"} {
		u := "http://127.0.0.1:8000/a"
		if strings.HasPrefix(server, "wss") {
			u = "https://10.0.0.1/a"
		}
		if _, err := Get(t.Context(), server, u, Origins{}, l.o); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%s: %v", server, err)
		}
	}
	if len(l.dials) != 2 {
		t.Errorf("dials %v", l.dials)
	}
}

// M4.3a2 C6 and C13 (B5): a failed and an empty lookup are no answer; one
// that hangs ends with the fetch's time, and at once on a cancel, with no
// connection after it. No error holds the URL, a host or an address.
func TestOwnNetworkLookupFails(t *testing.T) {
	said := errors.New("lookup secret.example on 10.0.0.53: https://secret.example/a")
	for name, resolve := range map[string]func(context.Context, string) ([]netip.Addr, error){
		"fails": func(context.Context, string) ([]netip.Addr, error) { return nil, said },
		"empty": resolving(),
		"hangs": func(ctx context.Context, _ string) ([]netip.Addr, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"answers late": func(ctx context.Context, _ string) ([]netip.Addr, error) {
			<-ctx.Done()
			return ips("93.184.216.34"), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newListed()
				l.o.Resolve = resolve
				var took time.Duration // until it returns
				if name == "hangs" || name == "answers late" {
					took = l.o.Timeout
				}
				start := time.Now()
				err := l.get(t.Context(), "https://secret.example")
				if !errors.Is(err, ErrNoAnswer) || time.Since(start) != took || len(l.dials) != 0 {
					t.Errorf("after %v, want %v: %v, dials %v", time.Since(start), took, err, l.dials)
				}
				noAddress(t, err)
			})
		})
	}
	t.Run("cancelled", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newListed()
			l.o.Resolve = func(ctx context.Context, _ string) ([]netip.Addr, error) {
				<-ctx.Done()
				return ips("93.184.216.34"), nil
			}
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(time.Second, cancel)
			start := time.Now()
			err := l.get(ctx, "https://secret.example")
			if !errors.Is(err, context.Canceled) || time.Since(start) != time.Second || len(l.dials) != 0 {
				t.Errorf("after %v: %v, dials %v", time.Since(start), err, l.dials)
			}
		})
	})
	t.Run("a dialer's error", func(t *testing.T) {
		l := newListed()
		l.o.Resolve = resolving("93.184.216.34")
		l.o.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, said }
		err := l.get(t.Context(), "https://secret.example")
		if !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%v", err)
		}
		noAddress(t, err)
	})
	t.Run("held", func(t *testing.T) {
		l := newListed()
		l.o.Resolve = resolving("10.0.0.53")
		noAddress(t, l.get(t.Context(), "https://secret.example"))
	})
}

func noAddress(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Error("no error")
		return
	}
	for _, s := range []string{"secret", "10.0", "93.184", "https", "/a"} {
		if strings.Contains(err.Error(), s) {
			t.Errorf("the error holds %q: %v", s, err)
		}
	}
}

// M4.3a2 C7 (B6): the two IP versions in turn, at most eight.
func TestOwnNetworkTriesEight(t *testing.T) {
	got := firstToTry(ips("2001:db8::1", "2001:db8::2", "2001:db8::3", "192.0.2.1", "192.0.2.2"))
	if want := ips("2001:db8::1", "192.0.2.1", "2001:db8::2", "192.0.2.2", "2001:db8::3"); !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
	var many []netip.Addr
	for i := range 1000 {
		many = append(many, netip.AddrFrom4([4]byte{93, 1, byte(i / 250), byte(i % 250)}))
	}
	l := newListed()
	l.o.Resolve = func(context.Context, string) ([]netip.Addr, error) { return many, nil }
	if err := l.get(t.Context(), "https://m.example"); !errors.Is(err, ErrNoAnswer) || len(l.dials) != maxTried {
		t.Errorf("%v, %d dials", err, len(l.dials))
	}
	// All are judged: the last on your own network holds them all off.
	l.dials = nil
	many = append(many, netip.MustParseAddr("192.168.0.1"))
	if err := l.get(t.Context(), "https://m.example"); !errors.Is(err, ErrOwnNetwork) || len(l.dials) != 0 {
		t.Errorf("%v, %d dials", err, len(l.dials))
	}
}

// M4.3a2 C10 (B5, B6): every judged address is silent until the fetch's time
// is up: no answer, at that time, and each dial ended.
func TestOwnNetworkConnectsUntilTheTimeIsUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newListed()
		l.o.Resolve = resolving("93.0.0.1", "2606:2800:220:1::1", "93.0.0.2")
		var began, ended atomic.Int32
		l.o.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			began.Add(1)
			defer ended.Add(1)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		start := time.Now()
		err := l.get(t.Context(), "https://secret.example")
		if !errors.Is(err, ErrNoAnswer) || time.Since(start) != l.o.Timeout {
			t.Errorf("after %v: %v", time.Since(start), err)
		}
		noAddress(t, err)
		synctest.Wait()
		if began.Load() != 3 || ended.Load() != 3 {
			t.Errorf("%d dials, %d ended", began.Load(), ended.Load())
		}
	})
}

// FuzzJudge: whatever host a server names and its resolver answers, only
// addresses that were given and are not on your own network are dialed, at
// most maxTried of them, and none after ErrOwnNetwork. raw holds the answer:
// for each address a byte, odd for IPv6, then its 4 or 16 bytes. The chat
// server's own address is not judged: its name is dialed, with no lookup (B4).
func FuzzJudge(f *testing.F) {
	answer := func(list ...string) []byte {
		var raw []byte
		for _, ip := range ips(list...) {
			b := ip.AsSlice()
			raw = append(append(raw, byte(len(b)/16)), b...)
		}
		return raw
	}
	f.Add("m.example", answer("93.184.216.34", "2606:2800:220:1::1"))
	f.Add("m.example", answer("93.184.216.34", "192.168.1.1"))
	f.Add("m.example", answer("::ffff:10.0.0.1"))
	f.Add("m.example", answer("::ffff:93.184.216.34", "64:ff9b::808:808"))
	f.Add("m.example", answer("64:ff9b::7f00:1"))
	f.Add("m.example", answer("203.0.113.9"))
	f.Add("m.example", answer("93.0.0.1", "93.0.0.2", "93.0.0.3", "93.0.0.4", "93.0.0.5", "93.0.0.6", "93.0.0.7", "93.0.0.8", "93.0.0.9"))
	f.Add("m.example", []byte(nil))
	f.Add("chat.example", answer("10.0.0.1"))
	f.Add("CHAT.example:443", []byte(nil))
	f.Add("chat.example:8443", answer("10.0.0.1"))
	f.Add("localhost", answer("93.184.216.34"))
	f.Add("a.localhost.", answer("93.184.216.34"))
	f.Add("10.0.0.1", answer("93.184.216.34"))
	f.Add("8.8.8.8", []byte(nil))
	f.Add("[fe80::1]", []byte(nil))
	f.Add("[64:ff9b::a00:1]", []byte(nil))
	// Written out here, not taken from ownNetwork.
	var off []netip.Prefix
	for _, p := range []string{
		"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "127.0.0.0/8",
		"0.0.0.0/32", "224.0.0.0/4", "203.0.113.0/24",
		"fc00::/7", "fe80::/10", "::1/128", "::/128", "ff00::/8", "2001:db8:1::/64",
	} {
		off = append(off, netip.MustParsePrefix(p))
	}
	nat64 := netip.MustParsePrefix("64:ff9b::/96")
	onOwn := func(ip netip.Addr) bool {
		if nat64.Contains(ip) {
			b := ip.As16()
			ip = netip.AddrFrom4([4]byte(b[12:]))
		}
		return slices.ContainsFunc(off, func(p netip.Prefix) bool { return p.Contains(ip) })
	}
	f.Fuzz(func(t *testing.T, host string, raw []byte) {
		var given []netip.Addr
		for len(raw) > 0 {
			n := 4 + 12*int(raw[0]&1)
			if len(raw) <= n {
				break
			}
			ip, _ := netip.AddrFromSlice(raw[1 : 1+n])
			given, raw = append(given, ip), raw[1+n:]
		}
		l := newListed()
		l.o.Interfaces = subnets("203.0.113.7/24", "2001:db8:1::7/64")
		looked := false
		l.o.Resolve = func(context.Context, string) ([]netip.Addr, error) {
			looked = true
			return given, nil
		}
		err := l.get(t.Context(), "https://"+host)
		if err == nil {
			t.Fatalf("%q: fetched", host)
		}
		if _, own, _ := target("wss://chat.example/ws", "https://"+host+"/a", Origins{}); own {
			if looked || !errors.Is(err, ErrNoAnswer) || !slices.Equal(l.dials, []string{"chat.example:443"}) {
				t.Fatalf("%q, the server's own: %v, looked up %v, dials %v", host, err, looked, l.dials)
			}
			return
		}
		if len(l.dials) > maxTried || len(l.dials) > 0 && !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("%q, %v: %v, dials %v", host, given, err, l.dials)
		}
		if looked && slices.ContainsFunc(given, func(ip netip.Addr) bool { return onOwn(ip.Unmap()) }) &&
			!errors.Is(err, ErrOwnNetwork) {
			t.Fatalf("%q, %v: %v", host, given, err)
		}
		for _, d := range l.dials {
			at, perr := netip.ParseAddrPort(d)
			if perr != nil || onOwn(at.Addr().Unmap()) {
				t.Fatalf("%q, %v: dialed %q", host, given, d)
			}
			if looked && !slices.ContainsFunc(given, func(ip netip.Addr) bool { return ip.Unmap() == at.Addr() }) {
				t.Fatalf("%q, %v: dialed %q, which was not given", host, given, d)
			}
		}
	})
}

// closed is a connection that notes that it was closed.
type closed struct {
	net.Conn
	done atomic.Bool
}

func (c *closed) Close() error {
	c.done.Store(true)
	return nil
}

// M4.3a2 C7 (B6): the next address starts 300 ms after the one before, or at
// once when that one failed; each connection not used is closed.
func TestDialFirst(t *testing.T) {
	// A dial given as -d, d a millisecond or more, is refused after d.
	const hangs, refused, after = -1, -2, time.Duration(0)
	for name, tc := range map[string]struct {
		takes []time.Duration // of each address, or hangs or refused
		at    []time.Duration // when each started
		won   int             // -1: none
		done  time.Duration
	}{
		"the first":            {[]time.Duration{after, hangs}, []time.Duration{0}, 0, 0},
		"the first is silent":  {[]time.Duration{hangs, time.Millisecond}, []time.Duration{0, stagger}, 1, stagger + time.Millisecond},
		"refused goes on":      {[]time.Duration{refused, refused, after}, []time.Duration{0, 0, 0}, 2, 0},
		"all refused":          {[]time.Duration{refused, refused}, []time.Duration{0, 0}, -1, 0},
		"a slow one comes too": {[]time.Duration{2 * stagger, 2 * stagger}, []time.Duration{0, stagger}, 0, 3 * stagger},
		// The first fails while the second, started 10 ms before, runs on.
		"an earlier one is refused": {
			[]time.Duration{-stagger - 10*time.Millisecond, hangs, after},
			[]time.Duration{0, stagger, 2 * stagger}, 2, 2 * stagger,
		},
		"the last started is refused": {
			[]time.Duration{hangs, -10 * time.Millisecond, after},
			[]time.Duration{0, stagger, stagger + 10*time.Millisecond}, 2, stagger + 10*time.Millisecond,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var mu sync.Mutex
				var at []time.Duration
				conns := map[int]*closed{}
				start := time.Now()
				var addresses []string
				for i := range tc.takes {
					addresses = append(addresses, strconv.Itoa(i))
				}
				dial := func(ctx context.Context, _, address string) (net.Conn, error) {
					i, _ := strconv.Atoi(address)
					mu.Lock()
					at = append(at, time.Since(start))
					mu.Unlock()
					switch d := tc.takes[i]; d {
					case refused:
						return nil, errDialed
					case hangs:
						<-ctx.Done()
						return nil, ctx.Err()
					default:
						if d < 0 {
							time.Sleep(-d)
							return nil, errDialed
						}
						// This dial comes through even once it is given up.
						time.Sleep(d)
					}
					c := &closed{}
					mu.Lock()
					conns[i] = c
					mu.Unlock()
					return c, nil
				}
				c, err := dialFirst(t.Context(), dial, "tcp", addresses)
				took := time.Since(start)
				synctest.Wait()
				if tc.won < 0 {
					if c != nil || !errors.Is(err, errDialed) {
						t.Fatalf("%v, %v", c, err)
					}
				} else if c != net.Conn(conns[tc.won]) || err != nil {
					t.Fatalf("got %v, %v", c, err)
				}
				if !slices.Equal(at, tc.at) || took != tc.done {
					t.Errorf("started at %v, done after %v", at, took)
				}
				for i, c := range conns {
					if c.done.Load() == (i == tc.won) {
						t.Errorf("connection %d closed: %v", i, c.done.Load())
					}
				}
			})
		})
	}
	t.Run("two at once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			both := make(chan struct{})
			var conns [2]closed
			dial := func(_ context.Context, _, address string) (net.Conn, error) {
				i, _ := strconv.Atoi(address)
				if i == 1 {
					close(both)
				}
				<-both
				return &conns[i], nil
			}
			c, err := dialFirst(t.Context(), dial, "tcp", []string{"0", "1"})
			if err != nil || conns[0].done.Load() == conns[1].done.Load() || c.(*closed).done.Load() {
				t.Errorf("%v: %v and %v closed", err, conns[0].done.Load(), conns[1].done.Load())
			}
		})
	})
}

// M4.3a2 C7 (B6): through a real TLS server, with a first address that never
// answers; the certificate is checked against the name; a cancel ends every
// connection that is being made.
func TestOwnNetworkConnects(t *testing.T) {
	s, _, o := tlsServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.Host) })
	port := s.URL[strings.LastIndex(s.URL, ":")+1:]
	o.OwnNetwork, o.Interfaces = true, subnets()
	var hung sync.WaitGroup
	o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if strings.HasPrefix(address, "93.0.0.1:") || strings.HasPrefix(address, "93.0.0.3:") {
			defer hung.Done()
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	get := func(ctx context.Context, name string) (string, error) {
		origin := "https://" + name + ":" + port
		body, err := Get(ctx, "wss://chat.example/ws", origin+"/a", NewOrigins([]string{origin}), o)
		return string(body), err
	}
	for kind, list := range map[string][]string{
		"the other version": {"93.0.0.1", "2606:2800:220:1::1"},
		"the same version":  {"93.0.0.1", "93.0.0.2"},
	} {
		o.Resolve = resolving(list...)
		hung.Add(1)
		start := time.Now()
		body, err := get(t.Context(), "example.com")
		if err != nil || body != "example.com:"+port || time.Since(start) >= o.Timeout/2 {
			t.Errorf("%s: %q, %v after %v", kind, body, err, time.Since(start))
		}
		hung.Wait()
	}
	o.Resolve = resolving("93.0.0.2")
	if _, err := get(t.Context(), "other.test"); !errors.Is(err, ErrCertificate) {
		t.Errorf("another name: %v", err)
	}
	o.RootCAs = x509.NewCertPool()
	o.Resolve = resolving("93.0.0.1", "93.0.0.3")
	hung.Add(2)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(2*stagger, cancel)
	if _, err := get(ctx, "example.com"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	hung.Wait() // both dials ended
}
