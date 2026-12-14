package main

import (
	"fmt"
	"html"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// scrubber makes a run's text fit to publish: every sign-in code and
// token the run handled becomes …, and local paths become names
// (~, $CHECKOUT, $CACHE, $TMPDIR, $GOMODCACHE, $GOROOT); the scenario
// paths become relative to the repository. Screens are redacted on their
// text before they are drawn. leaks then refuses what is still there.
type scrubber struct {
	secrets []string    // longest first
	paths   [][2]string // from → to, longest first
	hosts   []string    // this machine's names (hostNames), full name first
	user    string      // the local user's name, lower case
	home    string

	public    []string // URLs that may name the user (a repository's owner), left out of leaks
	hostRules          // the address check: the scenarios' hosts and the private-hosts file

	hitSecrets map[string]bool
	hitPaths   map[string]bool
	screens    []shownText // every screen's text as drawn, rows joined too
}

type shownText struct{ where, text string }

func newScrubber(o pubOptions, reps []*report) *scrubber {
	s := &scrubber{hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}, hostRules: newHostRules(reps)}
	for _, r := range reps {
		for _, v := range r.secrets {
			if len(v) >= 4 {
				s.secrets = append(s.secrets, v)
			}
		}
	}
	sort.Slice(s.secrets, func(i, j int) bool { return len(s.secrets[i]) > len(s.secrets[j]) })
	add := func(from, to string) {
		if from = filepath.Clean(from); len(from) > 1 && filepath.IsAbs(from) {
			s.paths = append(s.paths, [2]string{from, to})
		}
	}
	if o.prDir != "" {
		// The pull request's copy of the scenarios: paths in the repository.
		s.paths = append(s.paths, [2]string{filepath.Clean(o.prDir) + string(filepath.Separator), ""})
	}
	add(o.checkout, "$CHECKOUT")
	if c, err := os.UserCacheDir(); err == nil {
		add(c, "$CACHE")
	}
	mod, root := goPaths()
	add(mod, "$GOMODCACHE")
	add(root, "$GOROOT")
	if tmp := os.TempDir(); tmp != "" {
		add(tmp, "$TMPDIR")
		add("/private"+filepath.Clean(tmp), "$TMPDIR")
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(home, "~")
		s.home = filepath.Clean(home)
	}
	sort.SliceStable(s.paths, func(i, j int) bool { return len(s.paths[i][0]) > len(s.paths[j][0]) })
	s.hosts = hostNames()
	if u := userName(); len(u) >= 3 {
		s.user = strings.ToLower(u)
	}
	return s
}

// tmpRE is a macOS temporary folder, wherever it shows.
var tmpRE = regexp.MustCompile(`(?:/private)?/var/folders/[A-Za-z0-9_+.-]+/[A-Za-z0-9_+.-]+(?:/T)?`)

// text redacts one text.
func (s *scrubber) text(t string) string {
	t = s.secretsOut(t)
	for _, p := range s.paths {
		if strings.Contains(t, p[0]) {
			var hit bool
			if t, hit = replacePath(t, p[0], p[1]); hit && p[1] != "" {
				s.hitPaths[p[0]] = true
			}
		}
	}
	t = tmpRE.ReplaceAllStringFunc(t, func(m string) string { s.hitPaths[m] = true; return "$TMPDIR" })
	for _, h := range s.hosts { // the full name first
		t = replaceHostFold(t, h, "HOST")
	}
	// Again: a path replaced by nothing can join a secret's two halves.
	return s.secretsOut(t)
}

func (s *scrubber) secretsOut(t string) string {
	for _, v := range s.secrets {
		if strings.Contains(t, v) {
			s.hitSecrets[v] = true
			t = strings.ReplaceAll(t, v, "…")
		}
	}
	return t
}

// replacePath replaces path in t where it ends: at the end of t, or
// before a character a path's name can't go on with (so /x/repo is not
// found in /x/repo-old). A path ending in a separator ends anywhere.
func replacePath(t, path, to string) (string, bool) {
	var b strings.Builder
	hit := false
	for {
		i := strings.Index(t, path)
		if i < 0 {
			b.WriteString(t)
			return b.String(), hit
		}
		end := i + len(path)
		if strings.HasSuffix(path, string(filepath.Separator)) || end == len(t) || !nameByte(t[end]) {
			b.WriteString(t[:i])
			b.WriteString(to)
			hit = true
		} else {
			b.WriteString(t[:end])
		}
		t = t[end:]
	}
}

// nameByte: a byte a file name can go on with.
func nameByte(c byte) bool {
	return c == '-' || c == '_' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// stockHosts are names a system takes before anyone names it (a Mac on
// some networks calls itself Mac.localdomain, a new Pi raspberrypi). They
// say nothing private, and some are words a report uses ("macOS", "the
// Mac's runner").
var stockHosts = map[string]bool{
	"localhost": true, "localhost.localdomain": true, "mac": true, "imac": true,
	"macbook": true, "macbook-air": true, "macbook-pro": true, "mac-mini": true,
	"mac-studio": true, "mac-pro": true, "raspberrypi": true, "ubuntu": true,
	"debian": true, "linux": true,
}

// hostNames are this machine's names as a report may show them, lower
// case: in full, then before the first dot, as a prompt shows it (zsh %m,
// bash \h). A stock name is left out, and so is one under 3 characters.
func hostNames() []string {
	h, err := hostName()
	if err != nil {
		return nil
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	short, _, _ := strings.Cut(h, ".")
	var out []string
	for _, n := range dedupe([]string{h, short}) {
		if !stockHosts[n] && len(n) >= 3 {
			out = append(out, n)
		}
	}
	return out
}

// hostIndex is where host name h is in s at or after i, as a whole name:
// with no letter, digit or - on either side (so "build-box" is in
// "me@build-box:~" and "/build-box/", not in "build-boxes"); -1 if it
// isn't.
func hostIndex(s, h string, i int) int {
	if h == "" {
		return -1
	}
	part := func(r rune) bool { return r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for i <= len(s) {
		j := strings.Index(s[i:], h)
		if j < 0 {
			return -1
		}
		start, end := i+j, i+j+len(h)
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if (start == 0 || !part(before) || escapeEnd.MatchString(s[max(0, start-escapeLen):start])) && (end == len(s) || !part(after)) {
			return start
		}
		i = start + 1
	}
	return -1
}

// hostLeak is the first of hosts (this machine's names, lower case) that
// t still holds as a whole name, in the ways forms reads it; "" if none.
// The HOST placeholder the redaction writes (in capitals, as a whole name)
// is left out first: a machine named host would find itself in it. It is
// left out of each form after zero-width characters go and rows are
// joined, so a name split next to it (MY, then HOST on the next row) is
// still found, and a placeholder split at a row end is still skipped.
//
// A full name wrapped at a row's end is not whole on either row, so the
// redaction replaces only its short name, and the domain stays after the
// placeholder (HOST.corp- then secret.net). So each form is also read
// with every placeholder put back as the short name, and the full name
// found there is a leak: the whole domain is refused, not published. A
// domain cut short (HOST.corp-sec…, at the pane's edge) or split with
// something between its halves (a pane border, a sidebar column, an
// indent, the next screen) is not found that way, so a placeholder
// followed by a dot and a leading part of the domain (domainCut) is a
// leak too, and so is a short name the redaction leaves followed by one.
// A generic domain (fullHost) is no leak. A name split right at its dot
// (HOST, then .corp-secret.net elsewhere) is not found (docs/BACKLOG.md).
func hostLeak(t string, hosts []string) string {
	t = zeroWidth.Replace(t)
	full, short := fullHost(hosts)
	for _, f := range []string{t, rowBreak.ReplaceAllString(t, "")} {
		low := strings.ToLower(placeholderTo(f, " "))
		for _, h := range hosts {
			if hostIndex(low, h, 0) >= 0 {
				return h
			}
		}
		if full != "" && (hostIndex(strings.ToLower(placeholderTo(f, short)), full, 0) >= 0 || domainCut(f, "HOST", full[len(short)+1:])) {
			return full
		}
		// A short name the redaction leaves (a stock one, or one under 3
		// characters: not in hosts) stays on the screen, in any case,
		// before its domain.
		for _, h := range hosts {
			if s, d, ok := strings.Cut(h, "."); ok && !genericDomains[d] && !slices.Contains(hosts, s) && domainCut(strings.ToLower(f), s, d) {
				return h
			}
		}
	}
	return ""
}

// domainCut reports whether t holds name (as a whole name: the HOST
// placeholder in capitals, or a short name in a lower-cased t) followed
// by a dot and a leading part of domain (lower case): the name
// characters after the dot, in any case and without the dots that end
// them (a cut with ..., a full stop), are not empty and start domain.
// Another domain, even one that starts the same (HOST.corp-other), is
// not, and nor is a part that is a generic domain on its own (HOST.home
// for home.example.com): it says nothing private. A cut of a generic
// label (HOST.hom…) is still refused, as one letter is, and a short name
// under 3 characters can refuse plain text (on the Pi. at a row's end,
// then E for pi.example.com): rare, and the refusal names the host.
func domainCut(t, name, domain string) bool {
	for k := 0; ; {
		i := hostIndex(t, name, k)
		if i < 0 {
			return false
		}
		k = i + len(name)
		rest, ok := strings.CutPrefix(t[k:], ".")
		if !ok {
			continue
		}
		n := strings.IndexFunc(rest, func(r rune) bool {
			return r != '-' && r != '.' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if n < 0 {
			n = len(rest)
		}
		if part := strings.TrimRight(strings.ToLower(rest[:n]), "."); part != "" && !genericDomains[part] && strings.HasPrefix(domain, part) {
			return true
		}
	}
}

// genericDomains say nothing private after a host's short name: macOS
// names a Mac name.local, home routers hand out name.lan or name.home,
// and RFC 8375 gives home.arpa.
var genericDomains = map[string]bool{
	"local": true, "lan": true, "home": true, "localdomain": true,
	"internal": true, "home.arpa": true,
}

// fullHost is the first of hosts that is a full name whose short name
// (before the first dot) is also in hosts, in any order, and whose domain
// is not one of genericDomains, with that short name; "" and "" if none.
func fullHost(hosts []string) (full, short string) {
	for _, h := range hosts {
		if s, d, ok := strings.Cut(h, "."); ok && !genericDomains[d] && slices.Contains(hosts, s) {
			return h, s
		}
	}
	return "", ""
}

// placeholderTo is t with each HOST placeholder (in capitals, as a whole
// name) replaced by to.
func placeholderTo(t, to string) string {
	var b strings.Builder
	for k := 0; ; {
		i := hostIndex(t, "HOST", k)
		if i < 0 {
			b.WriteString(t[k:])
			return b.String()
		}
		b.WriteString(t[k:i] + to)
		k = i + len("HOST")
	}
}

// plainWordHint is what a refusal for host name h adds when h is a plain
// word (letters only, such as server, build or dev): the run may hold it
// as an ordinary word, which the redaction can't tell from the name. It
// doesn't name h.
func plainWordHint(h string) string {
	for _, c := range h {
		if c < 'a' || c > 'z' {
			return ""
		}
	}
	return " (the name is a plain word, which the run may also hold as an ordinary word; renaming the machine gets past it)"
}

// escapeEnd is an escape that ends just before a name, in any case: a
// terminal's control sequence (ESC[32m, ESC[38;2;255;0;0m, ESC[5 q), a
// two-byte escape (ESC 7, ESC(B), %-encoding (%2F), a C or JSON escape
// (\n, @). Its last character is a letter or digit, but not part of
// the name's word. escapeLen is the longest it reads back.
var escapeEnd = regexp.MustCompile(`(?i)(?:\x1b\[[0-?]*[ -/]*[@-~]|\x1b[ -/]*[0-~]|%[0-9a-f]{2}|\\[nrtbf]|\\u[0-9a-f]{4})$`)

const escapeLen = 64

// replaceHostFold replaces host name h (lower case) in s, in any ASCII
// case, where it is a whole name (hostIndex).
func replaceHostFold(s, h, new string) string {
	low := asciiLower(s) // offsets as in s
	var b strings.Builder
	for k := 0; ; {
		i := hostIndex(low, h, k)
		if i < 0 {
			if k == 0 {
				return s
			}
			b.WriteString(s[k:])
			return b.String()
		}
		b.WriteString(s[k:i])
		b.WriteString(new)
		k = i + len(h)
	}
}

// asciiLower is s with only A-Z lower-cased: the same bytes at the same
// offsets, whatever else s holds (strings.ToLower can change both).
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// replaceFold replaces old in s, in any case (old is lower case ASCII or
// compared as lower case).
func replaceFold(s, old, new string) string {
	low := strings.ToLower(s)
	if len(low) != len(s) || !strings.Contains(low, old) {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(low, old)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(new)
		s, low = s[i+len(old):], low[i+len(old):]
	}
}

// linkRE is the sign-in link aprond writes beside a code (it carries a token).
var linkRE = regexp.MustCompile(`link="[^"]+"`)

// log redacts the server log: on the lines that carry a sign-in code
// (code-match), the code's value, whatever it is; every sign-in link; and
// then as any text.
func (s *scrubber) log(l string, codeMatch [2]string) string {
	if key := strings.TrimSuffix(codeMatch[1], "="); codeMatch[0] != "" && key != "" {
		lines := strings.Split(l, "\n")
		for i, line := range lines {
			if strings.Contains(line, codeMatch[0]) {
				lines[i] = s.redactField(line, key)
			}
		}
		l = strings.Join(lines, "\n")
	}
	l = linkRE.ReplaceAllStringFunc(l, func(m string) string {
		// Counted as the token it carries, when it is one the run knows.
		known := false
		for _, v := range s.secrets {
			if strings.Contains(m, v) {
				s.hitSecrets[v], known = true, true
			}
		}
		if !known {
			s.hitSecrets[m] = true
		}
		return `link="…"`
	})
	return s.text(l)
}

// redactField replaces the value of every key=value in a log line, read
// as findCode reads it (logField: quoted, or up to a space), with ….
func (s *scrubber) redactField(line, key string) string {
	var b strings.Builder
	for {
		i := strings.Index(" "+line, " "+key+"=")
		if i < 0 {
			b.WriteString(line)
			return b.String()
		}
		start := i + len(key) + 1
		v := line[start:]
		n := len(v)
		if j := strings.IndexByte(v, ' '); j >= 0 {
			n = j
		}
		if strings.HasPrefix(v, `"`) {
			if q, err := strconv.QuotedPrefix(v); err == nil {
				n = len(q)
			}
		}
		if raw := v[:n]; raw != "" && raw != "…" && raw != `""` {
			val := raw
			if u, err := strconv.Unquote(raw); err == nil {
				val = u
			}
			s.hitSecrets[val] = true
			raw = "…"
			b.WriteString(line[:start] + raw)
		} else {
			b.WriteString(line[:start+n])
		}
		line = v[n:]
	}
}

// redraw draws a capture with its text redacted, and keeps the text for
// leaks.
func (s *scrubber) redraw(captured, where string) template.HTML {
	if captured == "" {
		return ""
	}
	var all strings.Builder
	h := redrawWith(captured, func(t string) string {
		t = s.text(t)
		all.WriteString(t)
		return t
	})
	s.screens = append(s.screens, shownText{where, all.String()})
	return h
}

// page renders a scenario's published page: the report, redacted, with
// the header instead of local paths, and no log (it is log.txt).
func (s *scrubber) page(r *report, hdr *pubHeader) ([]byte, error) {
	where := "a screen of " + r.relPath
	p := *r
	p.Scenario = r.relPath
	p.Client = "pull request " + hdr.PR + " at " + hdr.Head
	p.Server = hdr.Server
	p.Log, p.Path = "", ""
	p.Pub = hdr
	p.Checks = make([]checkReport, len(r.Checks))
	for i, c := range r.Checks {
		c.Label = s.text(c.Label)
		steps := make([]shot, len(c.Steps))
		for j, st := range c.Steps {
			st.Step, st.Pos, st.Err = s.text(st.Step), s.text(st.Pos), s.text(st.Err)
			st.Screen = s.redraw(st.raw, where)
			steps[j] = st
		}
		c.Steps = steps
		c.FirstFrame = 0
		p.Checks[i] = c
	}
	p.Rec = nil
	if r.rec != nil {
		p.Rec = s.recording(r.rec, where).view(p.Checks, pageBudget(p))
	}
	var b strings.Builder
	if err := reportPage.Execute(&b, p); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// recording is a copy of the recording with every frame redrawn redacted.
func (s *scrubber) recording(rec *recorder, where string) *recorder {
	c := *rec
	c.frames = make([]frame, len(rec.frames))
	for i, f := range rec.frames {
		f.Pos, f.Step, f.Err = s.text(f.Pos), s.text(f.Step), s.text(f.Err)
		names := make([]string, 0, len(f.raw))
		for p := range f.raw {
			names = append(names, p)
		}
		sort.Strings(names)
		f.Panes, f.size = nil, frameOverhead
		for _, p := range names {
			h := s.redraw(f.raw[p], where)
			f.Panes = append(f.Panes, paneShot{Name: p, Screen: h})
			f.size += len(h)
		}
		c.frames[i] = f
	}
	return &c
}

// zeroWidth are characters that could hide a name from a plain search.
// So are the marks and bidi controls (U+200E, U+200F, U+202A–U+202E,
// U+2066–U+2069) and the other invisible ones; dots of other widths
// read as dots.
var zeroWidth = strings.NewReplacer("\u200b", "", "\u200c", "", "\u200d", "", "\u2060", "", "\ufeff", "", "\u00ad", "",
	"\u200e", "", "\u200f", "", "\u202a", "", "\u202b", "", "\u202c", "", "\u202d", "", "\u202e", "",
	"\u2066", "", "\u2067", "", "\u2068", "", "\u2069", "", "\u034f", "", "\u180e", "", "\u061c", "",
	"\uff0e", ".", "\u3002", ".", "\uff61", ".")

// privateText says which private-hosts file the check read, for the
// terminal: $XDG_CONFIG_HOME moves it.
func (s *scrubber) privateText() string {
	if len(s.private) == 0 {
		return "none listed (" + privateHostsFile() + ")"
	}
	return fmt.Sprintf("%d from %s", len(s.private), privateHostsFile())
}

// normText is text as the private-hosts search reads it: lower case,
// without invisible characters.
func normText(t string) string { return zeroWidth.Replace(strings.ToLower(t)) }

// rowBreak is a row's end in a screen's text, with the padding before
// it: spaces and tabs (a pull request's text keeps tabs), then a line
// break, \r\n too, should a text keep Windows line ends (no path known
// does: a step shows a "\r" quoted, and the comment's text from the pull
// request has its \r\n made \n).
var rowBreak = regexp.MustCompile(rowBreakPattern)

const rowBreakPattern = `[ \t]*\r?\n`

// forms are the ways a text is searched: as it is, and with wrapped rows
// joined; lower case, without zero-width characters.
func forms(t string) []string {
	t = normText(t)
	return []string{t, rowBreak.ReplaceAllString(t, "")}
}

// leaks is why text, to be published as where, can't be: what the
// redaction left. A page is searched as its text, unescaped.
func (s *scrubber) leaks(where, t string) []string {
	if strings.HasSuffix(where, ".html") {
		t = html.UnescapeString(t)
	}
	for _, u := range s.public { // the run's own repositories, by their owners
		t = replaceFold(t, u, "")
	}
	var out []string
	if h := hostLeak(t, s.hosts); h != "" {
		out = append(out, "this machine's name is still in "+where+plainWordHint(h))
	}
	for _, f := range forms(t) {
		if s.user != "" && hasWord(f, s.user) {
			out = append(out, "your user name is still in "+where)
		}
		if s.home != "" && strings.Contains(f, strings.ToLower(s.home)) {
			out = append(out, "your home directory is still in "+where)
		}
		for _, v := range s.secrets {
			if strings.Contains(f, strings.ToLower(v)) {
				out = append(out, "a sign-in code or token is still in "+where)
				break
			}
		}
	}
	out = append(out, s.hostRules.problems(where, t)...)
	return dedupe(out)
}
