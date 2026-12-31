package safeget

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
)

// Your own network (docs/DESIGN.md §9.5; slice M4.3a2,
// docs/briefs/M4.3a2.md): a fetch that nobody asked for, from an address
// that is not the server's own, looks the name up once, contacts nothing
// where one of its addresses is on your own network, and else dials only the
// addresses it judged.

const (
	// stagger is how long one address has before the next is tried too.
	stagger = 300 * time.Millisecond
	// maxTried is the most addresses of a name that are tried.
	maxTried = 8
)

var (
	sharedRange = netip.MustParsePrefix("100.64.0.0/10")
	// translated holds an IPv4 address in its last four bytes (RFC 6052).
	translated = netip.MustParsePrefix("64:ff9b::/96")
)

// judge is the addresses to dial for host, or ErrOwnNetwork where one of
// them is on your own network, or ErrNoAnswer where the lookup finds none.
// A localhost name and an address written as numbers are not looked up. The
// interfaces are read for each call.
// N201: with nobody asking, a listed origin is loaded from too, but one on
// your own network is not contacted (§4.8.1, §5.5; ext:media).
func judge(ctx context.Context, host string, o Options) ([]netip.Addr, error) {
	if addr.IsLoopback(host) {
		return nil, ErrOwnNetwork
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		resolve := o.Resolve
		if resolve == nil {
			resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
				return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			}
		}
		// The error is dropped: it names the host.
		if ips, err = resolve(ctx, host); err != nil || len(ips) == 0 {
			return nil, ErrNoAnswer
		}
	}
	local := localPrefixes(o.Interfaces)
	judged := make([]netip.Addr, len(ips))
	for i, ip := range ips {
		// The resolver may give an IPv4 address as a mapped one, and a
		// prefix holds no address with a zone.
		judged[i] = ip.Unmap().WithZone("")
		if ownNetwork(judged[i], local) {
			return nil, ErrOwnNetwork
		}
	}
	return firstToTry(judged), nil
}

// ownNetwork reports that ip, unmapped and with no zone, is on your own
// network: by its range, or in the subnet of an interface (local).
func ownNetwork(ip netip.Addr, local []netip.Prefix) bool {
	if translated.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	if !ip.IsValid() || ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsMulticast() || sharedRange.Contains(ip) {
		return true
	}
	for _, p := range local {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// localPrefixes are the subnets of this computer's interfaces, as list
// gives them (nil: net.InterfaceAddrs). Those that can't be read add
// nothing.
func localPrefixes(list func() ([]net.Addr, error)) []netip.Prefix {
	if list == nil {
		list = net.InterfaceAddrs
	}
	all, err := list()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range all {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		ones, size := n.Mask.Size()
		if ip.Is4In6() {
			ip = ip.Unmap()
			if size == 128 {
				ones -= 96
			}
		}
		if p := netip.PrefixFrom(ip, ones); size > 0 && p.IsValid() {
			out = append(out, p)
		}
	}
	return out
}

// firstToTry are the first maxTried of ips in their order, but the two IP
// versions in turn.
func firstToTry(ips []netip.Addr) []netip.Addr {
	var one, other []netip.Addr
	for _, ip := range ips {
		if ip.Is4() == ips[0].Is4() {
			one = append(one, ip)
		} else {
			other = append(other, ip)
		}
	}
	var out []netip.Addr
	for i := 0; i < max(len(one), len(other)); i++ {
		if i < len(one) {
			out = append(out, one[i])
		}
		if i < len(other) {
			out = append(out, other[i])
		}
	}
	return out[:min(len(out), maxTried)]
}

type dialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// dialJudged dials the judged addresses in place of the name the transport
// asks for; TLS still checks the certificate against that name. request
// ends the dials: the transport's own context does not end with it.
func dialJudged(request context.Context, dial dialFunc, ips []netip.Addr) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, ErrNoAnswer
		}
		if err := request.Err(); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(request, cancel)()
		list := make([]string, len(ips))
		for i, ip := range ips {
			list[i] = net.JoinHostPort(ip.String(), port)
		}
		return dialFirst(ctx, dial, network, list)
	}
}

// dialFirst is the first connection to one of addresses: the next is tried
// stagger after the one before, or at once when that one failed; an earlier
// one that fails hurries nothing. Every other
// connection that comes is closed before it returns.
func dialFirst(ctx context.Context, dial dialFunc, network string, addresses []string) (net.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		i   int
		c   net.Conn
		err error
	}
	results := make(chan result)
	timer := time.NewTimer(stagger)
	defer timer.Stop()
	next, running := 0, 0
	start := func() {
		i := next
		next++
		running++
		go func() {
			c, err := dial(ctx, network, addresses[i])
			results <- result{i, c, err}
		}()
		timer.Reset(stagger)
	}
	var won net.Conn
	var first error
	start()
	for running > 0 {
		var later <-chan time.Time
		if next < len(addresses) && ctx.Err() == nil {
			later = timer.C
		}
		select {
		case <-later:
			start()
		case r := <-results:
			running--
			switch {
			case r.err != nil:
				if first == nil {
					first = r.err
				}
				if r.i == next-1 && next < len(addresses) && ctx.Err() == nil {
					start()
				}
			case ctx.Err() != nil:
				_ = r.c.Close() // one came already, or nobody waits
			default:
				won = r.c
				cancel()
			}
		}
	}
	if won != nil {
		return won, nil
	}
	if first == nil {
		first = ctx.Err()
	}
	return nil, first
}
