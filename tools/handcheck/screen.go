package main

import (
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// lineOf is the index of the first line holding s, or -1.
func lineOf(lines []string, s string) int {
	for i, l := range lines {
		if strings.Contains(l, s) {
			return i
		}
	}
	return -1
}

// lastLineOf is the index of the last line holding s, or -1.
func lastLineOf(lines []string, s string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], s) {
			return i
		}
	}
	return -1
}

// rowSegment is the part of the first line holding text that starts at
// text and ends at the next vertical rule (│ or |) after it: in the
// sidebar, the room's row without the message pane beside it.
func rowSegment(lines []string, text string) (string, bool) {
	i := lineOf(lines, text)
	if i < 0 {
		return "", false
	}
	l := lines[i][strings.Index(lines[i], text)+len(text):]
	if j := strings.IndexAny(l, "│|"); j >= 0 {
		l = l[:j]
	}
	return text + l, true
}

// colors are the names `see … in COLOR` takes. A color matches a palette
// entry (normal or bright) or an rgb() close to it; reverse and bold match
// those styles.
var colors = map[string][]int{
	"red": {1, 9}, "green": {2, 10}, "yellow": {3, 11}, "blue": {4, 12},
	"magenta": {5, 13}, "cyan": {6, 14}, "reverse": nil, "bold": nil,
}

func colorNames() string {
	var n []string
	for k := range colors {
		n = append(n, k)
	}
	sort.Strings(n)
	return strings.Join(n, ", ")
}

// styled is text drawn in one style, from rex's HTML capture.
type styled struct {
	text  string
	style string // the CSS of every enclosing element, joined
}

var tagRE = regexp.MustCompile(`<(/?)([a-zA-Z]+)([^>]*)>`)
var styleRE = regexp.MustCompile(`style="([^"]*)"`)

// parseRuns reads the HTML of `rex capture --format=html` into styled runs.
// rex draws lines with newlines in a pre block, styled text in inline
// divs, and splits a long capture into several blocks: the end of a block
// ends a line.
func parseRuns(h string) []styled {
	var runs []styled
	var stack []string
	var block []bool // stack: the element is not display: inline
	ended := false   // a block closed since the last text
	text := func(s string) {
		if s == "" {
			return
		}
		s = html.UnescapeString(s)
		if ended && len(runs) > 0 && !strings.HasSuffix(runs[len(runs)-1].text, "\n") {
			runs = append(runs, styled{"\n", ""})
		}
		ended = false
		runs = append(runs, styled{s, strings.Join(stack, ";")})
	}
	last := 0
	for _, m := range tagRE.FindAllStringSubmatchIndex(h, -1) {
		text(h[last:m[0]])
		last = m[1]
		closing := h[m[2]:m[3]] == "/"
		name := strings.ToLower(h[m[4]:m[5]])
		if name == "br" {
			runs = append(runs, styled{"\n", strings.Join(stack, ";")})
			continue
		}
		if name == "a" {
			// A terminal link (OSC 8): rex may close it inside the next
			// styled element, whose style its tag must not end.
			continue
		}
		if closing {
			if len(stack) > 0 {
				ended = ended || block[len(block)-1]
				stack, block = stack[:len(stack)-1], block[:len(block)-1]
			}
			continue
		}
		st := ""
		if sm := styleRE.FindStringSubmatch(h[m[6]:m[7]]); sm != nil {
			st = html.UnescapeString(sm[1])
		}
		stack = append(stack, st)
		block = append(block, name == "div" && !strings.Contains(strings.ReplaceAll(st, " ", ""), "display:inline"))
	}
	ended = false // after the last block: only rex's closing newline
	text(h[last:])
	return runs
}

// colorRE finds the foreground color declarations of a style, not
// background-color.
var colorRE = regexp.MustCompile(`(?:^|;)\s*color:\s*(?:var\(--vt-palette-(\d+)\)|rgb\((\d+),\s*(\d+),\s*(\d+)\))`)

// hasColor reports whether CSS style draws in the named color.
func hasColor(style, name string) bool {
	switch name {
	case "reverse":
		return strings.Contains(style, "invert(")
	case "bold":
		return strings.Contains(style, "font-weight: bold") || strings.Contains(style, "font-weight:bold")
	}
	ms := colorRE.FindAllStringSubmatch(style, -1)
	if len(ms) == 0 {
		return false
	}
	m := ms[len(ms)-1] // the innermost element's color wins
	if m[1] != "" {
		n, _ := strconv.Atoi(m[1])
		for _, p := range colors[name] {
			if p == n {
				return true
			}
		}
		return false
	}
	r, _ := strconv.Atoi(m[2])
	g, _ := strconv.Atoi(m[3])
	b, _ := strconv.Atoi(m[4])
	return nearest(r, g, b) == name
}

// nearest names the basic hue of an rgb color (the nearest of six hues,
// 60° apart), or "" for grays and near-black.
func nearest(r, g, b int) string {
	hi, lo := max(r, g, b), min(r, g, b)
	if hi < 64 || hi-lo < hi/3 {
		return ""
	}
	d := float64(hi - lo)
	var h float64
	switch hi {
	case r:
		h = 60 * float64(g-b) / d
	case g:
		h = 60*float64(b-r)/d + 120
	default:
		h = 60*float64(r-g)/d + 240
	}
	if h < 0 {
		h += 360
	}
	names := [...]string{"red", "yellow", "green", "cyan", "blue", "magenta"}
	return names[int(h/60+0.5)%6]
}

// textInColor reports whether text appears somewhere with every one of
// its non-space characters drawn in the named color.
func textInColor(runs []styled, text, name string) (found, colored bool) {
	var all strings.Builder
	var styles []string // per byte of all
	for _, r := range runs {
		all.WriteString(r.text)
		for range len(r.text) {
			styles = append(styles, r.style)
		}
	}
	s := all.String()
	for off := 0; ; {
		i := strings.Index(s[off:], text)
		if i < 0 {
			return found, false
		}
		found = true
		start := off + i
		ok := true
		for j := start; j < start+len(text); j++ {
			if s[j] != ' ' && !hasColor(styles[j], name) {
				ok = false
				break
			}
		}
		if ok {
			return true, true
		}
		off = start + 1
	}
}
