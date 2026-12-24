package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The address check of the copy a run would publish and of its comment
// on the pull request (docs/HANDCHECK.md, "Publishing safely"): either
// may name loopback, the example and test domains, GitHub, the hosts the
// run's scenarios name, and link.apron.chat in the Apron links the
// client writes to one of these (plainApronLinks); any other host in a
// URL, an email address or an IPv4 address refuses it, and so does a
// host from the private-hosts list, however it is spelled.

// hostRules are what the address check reads: the hosts the scenarios
// name, and the private-hosts file.
type hostRules struct {
	allowed    map[string]bool // hosts the scenarios name
	private    []string        // the private-hosts file, normalized
	privateIPs []netip.Addr    // its entries that are addresses
	privateErr error           // the file exists but could not be read
}

// newHostRules reads the address check's rules for a run's reports.
func newHostRules(reps []*report) hostRules {
	h := hostRules{allowed: map[string]bool{}}
	for _, r := range reps {
		for _, n := range hostsIn(r.scenarioText) {
			h.allowed[n] = true
		}
	}
	h.private, h.privateIPs, h.privateErr = readPrivateHosts(privateHostsFile())
	return h
}

// problems are why t, to be made public as where, can't be by the hosts
// it names: one from the private-hosts file (as text, or an address in
// any spelling), or a host in a URL, an email address or an IPv4 address
// that is not allowed (allowedHost, or named by a scenario). Each is
// looked for in t as it is and with wrapped rows joined (a URL cut at a
// row's end), without zero-width characters (such as the one a comment
// puts after @). A host in t as it is that runs to a row's end (an email
// domain: through host characters to one) is not read when the joined
// text names, at the same place, a longer host it starts, the cut not
// next to a dot: it is that host cut (https://chat.exa, then mple.com on
// the next row), and the longer host is read in its place. The text
// alone can't tell that from a whole host at a row's end followed by a
// row of host characters (secret.net, then x.example.com): such a host
// is read by its joined host only, so an address that must never be
// published belongs in the private-hosts file, which is searched in
// every form. A private-hosts file that could not be read is not
// reported here: the caller says it.
func (h hostRules) problems(where, t string) []string {
	var out []string
	for _, f := range forms(t) {
		for _, p := range h.private {
			if strings.Contains(f, p) {
				out = append(out, "a host from "+privateHostsFile()+" is in "+where)
				break
			}
		}
		if len(h.privateIPs) > 0 && hasIP(f, h.privateIPs) {
			out = append(out, "a host from "+privateHostsFile()+" is in "+where)
		}
	}
	t = zeroWidth.Replace(t)
	breaks := rowBreak.FindAllStringIndex(t, -1)
	joinedAt := hostsAt(rowBreak.ReplaceAllString(t, ""))
	var names, joined []string
	for _, m := range joinedAt {
		joined = append(joined, m.host)
	}
	for _, m := range hostsAt(t) {
		if !cutAtRowEnd(t[m.end:], m, joinedOffset(breaks, m.start), joinedAt) {
			names = append(names, m.host)
		}
	}
	for _, n := range dedupe(append(names, joined...)) {
		if n == apronLinkHost && !h.allowed[n] {
			if !h.plainApronLinks(t) {
				out = append(out, where+" holds an Apron link ("+n+") with a token, or not in the form the client writes, so its server can't be checked")
			}
			continue
		}
		if !h.allowed[n] && !allowedHost(n) {
			out = append(out, fmt.Sprintf("%s names a host that is not loopback, an example domain or in the scenario: %s", where, n))
		}
	}
	return dedupe(out)
}

// apronLinkHost is the host of every https Apron link (spec A.4). It
// names no server: the link's server= key does.
const apronLinkHost = "link.apron.chat"

var (
	// What follows apronLinkHost in a link the client writes (spec A.4;
	// writeApron in internal/ui): the server, then a room and a message.
	// The server's host is the group; an escape in it, or no scheme, does
	// not match.
	plainApronRE = regexp.MustCompile(`^/#server=wss?://([a-z0-9.-]+)(?::[0-9]+)?(?:/[a-z0-9._~/-]*)?(?:&room=[^\s&=;#?<>"]*)?(?:&message=[^\s&=;#?<>"]*)?`)
	// A token that is shown (not replaced by …), wherever it is: a row of
	// other text may stand between a link and its token= key.
	shownTokenRE = regexp.MustCompile(`token=[^\s…]`)
	// A row's end with the borders and the indent around it.
	rowJoinRE = regexp.MustCompile(`[\s\x{2500}-\x{257f}|]*\n[\s\x{2500}-\x{257f}|]*`)
)

// plainApronLinks reports whether each https Apron link in t is one the
// client writes, to a server a report may name, and t shows no token. A
// link in any other form is not looked into: it refuses the report.
func (h hostRules) plainApronLinks(t string) bool {
	t = rowJoinRE.ReplaceAllString(normText(t), "")
	if shownTokenRE.MatchString(t) {
		return false
	}
	_, rest, found := strings.Cut(t, apronLinkHost)
	for found {
		m := plainApronRE.FindStringSubmatch(rest)
		if m == nil || !h.allowed[m[1]] && !allowedHost(m[1]) {
			return false
		}
		// Checked apart from the pattern, which would match one character
		// less to end before a key it doesn't know.
		if after := rest[len(m[0]):]; after != "" && strings.Contains("&=;#?%@:", after[:1]) {
			return false
		}
		_, rest, found = strings.Cut(rest, apronLinkHost)
	}
	return true
}

// privateHostsFile is where the hosts that must never be published are
// listed, one per line (# starts a comment). Tests replace it.
var privateHostsFile = func() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "handcheck", "private-hosts")
}

var (
	// The host after scheme:// and any user info; punctuation, \ and `
	// end it (a \ before @ is not user info, as a browser reads it; a
	// comment's code span or fence puts a ` after a host). Markdown
	// emphasis after a host (** _ ~~) is taken in, and hostsAt trims it
	// from the host's end; a _ inside a host stays.
	urlHostRE = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://(?:[^\s/@"'<>\\()\[\],;!]*@)?(\[[0-9a-f:.]+\]|[^\s/:"'<>?#\[\]\\(),;!` + "`" + `]+)`)
	// An address's domain ends in letters: a module version
	// (websocket@v1.8.12) is not one. What follows is no letter or
	// digit, a _ included (the emphasis of _admin@secret.net_), where a
	// word boundary would refuse the _ as a word character; hostsAt
	// starts each search at the last domain's end.
	emailRE = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@([a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,})(?:\W|_|$)`)
	// What cutAtRowEnd reads after an email domain's match: the host
	// characters it stopped short of, then a row's end. They hold no dot
	// (a dot after the match is a cut next to one) and end with a host
	// character (a hyphen ending a row may be punctuation after a whole
	// address).
	domainToRowEndRE = regexp.MustCompile(`(?i)^(-[a-z0-9-]*[a-z0-9])?` + rowBreakPattern)
	rowEndRE         = regexp.MustCompile(`^` + rowBreakPattern)
	// A host's spelling that cutAtRowEnd can take as cut: one holding any
	// other character (secret.net.* ending a sentence in emphasis) is
	// read as it is.
	hostChars = regexp.MustCompile(`^[a-z0-9.-]*`)
	ipv4RE    = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

// hostsIn are the hosts a text names: in URLs, email addresses and IPv4
// addresses; lower case.
func hostsIn(t string) []string {
	var out []string
	for _, m := range hostsAt(t) {
		out = append(out, m.host)
	}
	return dedupe(out)
}

// hostAt is a host a text names, and where in the text it is.
type hostAt struct {
	host    string // lower case
	spelled string // as the text spells it, lower case, trailing dots kept
	start   int    // where spelled starts in the text
	end     int    // where spelled ends in the text
	email   bool   // an email address's domain
}

// hostsAt are the hosts a text names, as hostsIn, in the order of their
// kind (URLs, email addresses, IPv4 addresses) and with each place one
// is named.
func hostsAt(t string) []hostAt {
	var out []hostAt
	add := func(m []int, trim, trimEnd string, email bool) {
		// start counts in t, not in the lower case, which may be longer
		// or shorter (the Kelvin sign); trim and trimEnd are ASCII.
		raw := t[m[0]:m[1]]
		start := m[1] - len(strings.TrimLeft(raw, trim))
		sp := strings.TrimLeft(strings.ToLower(raw), trim)
		if h := strings.TrimRight(sp, trimEnd); h != "" {
			out = append(out, hostAt{h, sp, start, m[1], email})
		}
	}
	for _, m := range urlHostRE.FindAllStringSubmatchIndex(t, -1) {
		// A URL's host ends without markdown emphasis
		// (**https://chat.example.com**).
		add(m[2:4], "[].", "[].*_~", false)
	}
	// Each search starts where the last domain ended, not after the
	// character emailRE reads past it: that character may be the next
	// address's whole local part (x@chat.example.com.@secret.net).
	for i := 0; i < len(t); {
		m := emailRE.FindStringSubmatchIndex(t[i:])
		if m == nil {
			break
		}
		add([]int{i + m[2], i + m[3]}, ".", ".", true)
		i += m[3]
	}
	for _, m := range ipv4RE.FindAllStringIndex(t, -1) {
		add(m, "", "", false)
	}
	return out
}

// joinedOffset is where byte i of a text is once the row breaks at
// breaks (rowBreak's matches in it) are taken out; i is not inside one.
func joinedOffset(breaks [][]int, i int) int {
	j := i
	for _, b := range breaks {
		if b[1] > i {
			break
		}
		j -= b[1] - b[0]
	}
	return j
}

// cutAtRowEnd reports whether the host m, followed in the text by rest,
// is a longer host cut at a row's end: rest starts with a row's end
// (rowBreak: padding, then a line break), and joined (the hosts of the
// text with its rows joined) has a host starting at at (where m starts
// once the rows are joined) that is longer, that m starts and that does
// not go on with a dot. An email domain is read on to a row's end
// through a hyphen and the host characters after it: its match stops
// short of one when the cut leaves a last part that does not end in
// letters (chat.scenario-h, then ost.net, matches as chat.scenario).
// What it is read on through holds no dot and ends with a host
// character (secret.net then - may be a whole address followed by
// punctuation). A host the joined one goes on from with a dot
// (secret.net, then .example.com on the next row) may be a whole host
// followed by a row that starts with a dot, so it is not taken as cut,
// nor is one spelled with a dot at its end, hyphens after it aside
// (secret.net. ending a sentence, then example.com; secret.net.-): a
// host cut next to a dot is refused by its cut part, on the safe side.
// Nor is a host spelled with a character outside the letters a to z,
// digits, dots and hyphens (a URL's host may take in punctuation after
// it, such as the * of secret.net.* in emphasis); an internationalized
// host cut that way (café.exa) is read by its cut part too, on the safe
// side.
func cutAtRowEnd(rest string, m hostAt, at int, joined []hostAt) bool {
	sp := m.spelled
	if m.email {
		if t := domainToRowEndRE.FindStringSubmatch(rest); t != nil {
			sp += strings.ToLower(t[1])
			rest = rest[len(t[1]):]
		}
	}
	if hostChars.FindString(sp) != sp || strings.HasSuffix(strings.TrimRight(sp, "-"), ".") || !rowEndRE.MatchString(rest) {
		return false
	}
	for _, j := range joined {
		if j.start == at && len(j.host) > len(sp) && strings.HasPrefix(j.host, sp) && j.host[len(sp)] != '.' {
			return true
		}
	}
	return false
}

// allowedHost: loopback, the example and test domains of RFC 2606 and
// RFC 6761, and GitHub (run.json names the repositories there).
func allowedHost(h string) bool {
	if a, err := netip.ParseAddr(h); err == nil {
		a = a.Unmap()
		return a.IsLoopback() || a.IsUnspecified() // 0.0.0.0 names no machine
	}
	if h == "localhost" || h == "github.com" {
		return true
	}
	for _, d := range []string{"example.com", "example.net", "example.org"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	for _, tld := range []string{".localhost", ".example", ".test", ".invalid"} {
		if strings.HasSuffix(h, tld) {
			return true
		}
	}
	return false
}

// readPrivateHosts reads the private-hosts file: hosts (searched as text)
// and addresses (searched in every spelling). A missing file lists none.
func readPrivateHosts(path string) ([]string, []netip.Addr, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var hosts []string
	var ips []netip.Addr
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l, _, _ := strings.Cut(sc.Text(), "#")
		l = bareHost(normText(strings.TrimSpace(l)))
		if l == "" {
			continue
		}
		if a, ok := parseAnyIP(l); ok {
			ips = append(ips, a)
		}
		hosts = append(hosts, l)
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	return hosts, ips, nil
}

// bareHost is the host of a private-hosts entry written as a URL
// (wss://host/ws) or with a port (host:443, [::1]:443), without a
// trailing dot.
func bareHost(l string) string {
	if _, rest, ok := strings.Cut(l, "://"); ok {
		l = rest
		if i := strings.IndexAny(l, "/?#"); i >= 0 {
			l = l[:i]
		}
		if i := strings.LastIndexByte(l, '@'); i >= 0 {
			l = l[i+1:]
		}
	}
	if h, _, err := net.SplitHostPort(l); err == nil {
		l = h
	}
	return strings.TrimSuffix(strings.Trim(l, "[]"), ".")
}

// portSuffix is a port after an address.
var portSuffix = regexp.MustCompile(`:[0-9]{1,5}$`)

// ipToken is a run of characters an address can be spelled with.
var ipToken = regexp.MustCompile(`[0-9a-fx.:]+`)

// hasIP reports whether t (lower case) spells one of ips in any way: IPv4
// in decimal, octal or hex parts or as one number, IPv6 compressed or
// not, or IPv4 mapped into IPv6; with or without a port after it, and
// with or without a colon after that (dial tcp 10.0.0.5:443: connect).
func hasIP(t string, ips []netip.Addr) bool {
	for _, tok := range ipToken.FindAllString(t, -1) {
		tok = strings.Trim(tok, ".") // not ':': ::ffff:a00:5 starts with it
		bases := []string{tok}
		if b, ok := strings.CutSuffix(tok, ":"); ok {
			bases = append(bases, b) // the address may still end in :: (fe80::)
		}
		var cands []string
		for _, b := range bases {
			cands = append(cands, b)
			if m := portSuffix.FindStringIndex(b); m != nil {
				cands = append(cands, b[:m[0]]) // 0x0a.0.0.5:8080
			}
		}
		for _, c := range cands {
			a, ok := parseAnyIP(c)
			if !ok {
				continue
			}
			for _, ip := range ips {
				if a == ip {
					return true
				}
			}
		}
	}
	return false
}

// parseAnyIP parses an address the way inet_aton and IPv6 do, unmapped.
func parseAnyIP(s string) (netip.Addr, bool) {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap(), true
	}
	parts := strings.Split(s, ".")
	if len(parts) > 4 {
		return netip.Addr{}, false
	}
	var nums []uint64
	for _, p := range parts {
		base := 10
		switch {
		case strings.HasPrefix(p, "0x"):
			p, base = p[2:], 16
		case len(p) > 1 && p[0] == '0':
			p, base = p[1:], 8
		}
		n, err := strconv.ParseUint(p, base, 32)
		if err != nil {
			return netip.Addr{}, false
		}
		nums = append(nums, n)
	}
	// The last part fills the bytes the others leave.
	var v uint64
	for i, n := range nums[:len(nums)-1] {
		if n > 255 {
			return netip.Addr{}, false
		}
		v |= n << (8 * (3 - i))
	}
	last := nums[len(nums)-1]
	if last >= 1<<(8*(5-len(nums))) {
		return netip.Addr{}, false
	}
	v |= last
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), true
}
