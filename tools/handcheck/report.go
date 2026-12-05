package main

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// A report is what a run saw, written as one HTML page so the run can be
// judged afterwards: looking at the panes while it runs would change them
// (a rex app that shows a pane owns its size and sends it focus).

// shot is one step of a check, with the screen it was judged on.
type shot struct {
	Pos, Step string
	Err       string
	Screen    template.HTML // the pane, re-drawn from rex's HTML capture
	Pane      string
}

type checkReport struct {
	Label  string
	Status string // pass, fail, not run
	Steps  []shot
}

type report struct {
	Scenario, Client, Server string
	Commit                   string // the client's commit, when built at one
	Path                     string // where its page was written (set after writing)
	Started                  string
	Checks                   []checkReport
	Log                      string
	Passed, Failed, NotRun   int
}

// keepReports is how many reports stay in the cache.
const keepReports = 20

var reportName = regexp.MustCompile(`^\d{8}-\d{6}-`)

// cssDecl keeps the declarations of rex's capture that draw text; anything
// else is dropped, so the page holds no markup of the terminal's own.
var cssDecl = regexp.MustCompile(`^\s*(color|background-color):\s*(var\(--vt-palette-\d{1,3}\)|rgb\(\d{1,3},\s*\d{1,3},\s*\d{1,3}\))\s*$|^\s*font-weight:\s*bold\s*$|^\s*font-style:\s*italic\s*$|^\s*filter:\s*invert\(100%\)\s*$|^\s*text-decoration:\s*(underline|line-through)\s*$|^\s*opacity:\s*0?\.\d+\s*$`)

// redraw turns rex's HTML capture into spans the page controls: the text
// escaped, and only the styles above.
func redraw(captured string) template.HTML {
	var b strings.Builder
	for _, r := range parseRuns(captured) {
		var keep []string
		for _, d := range strings.Split(r.style, ";") {
			if cssDecl.MatchString(d) {
				keep = append(keep, strings.TrimSpace(d))
			}
		}
		keep = reverse(keep)
		text := template.HTMLEscapeString(r.text)
		if len(keep) == 0 {
			b.WriteString(text)
			continue
		}
		fmt.Fprintf(&b, `<span style="%s">%s</span>`, template.HTMLEscapeString(strings.Join(keep, ";")), text)
	}
	return template.HTML(b.String())
}

// reverse draws rex's reverse video (filter: invert(100%), which on the
// report's dark screens would turn light text dark on nothing) as reverse:
// the text's color becomes the background and the background its color.
func reverse(decls []string) []string {
	inverted := false
	fg, bg := "#ddd", "#1e1e1e" // the screen's own colors
	var out []string
	for _, d := range decls {
		k, v, _ := strings.Cut(d, ":")
		switch k = strings.TrimSpace(k); {
		case k == "filter":
			inverted = true
		case k == "color":
			fg = strings.TrimSpace(v)
		case k == "background-color":
			bg = strings.TrimSpace(v)
		default:
			out = append(out, d)
		}
	}
	if !inverted {
		return decls
	}
	return append(out, "background-color: "+fg, "color: "+bg)
}

// writeReport writes the report under dir/<time>-<scenario>/index.html,
// keeps the newest keepReports, and returns the page's path.
func writeReport(dir string, rep report) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := time.Now().Format("20060102-150405") + "-" + strings.TrimSuffix(filepath.Base(rep.Scenario), filepath.Ext(rep.Scenario))
	out := filepath.Join(dir, name)
	// Two runs in one second get two folders.
	for i := 2; ; i++ {
		err := os.Mkdir(out, 0o700)
		if err == nil {
			break
		}
		if !os.IsExist(err) || i > 99 {
			return "", err
		}
		out = filepath.Join(dir, fmt.Sprintf("%s-%d", name, i))
	}
	p := filepath.Join(out, "index.html")
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	err = reportPage.Execute(f, rep)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	old, _ := os.ReadDir(dir)
	var names []string
	for _, e := range old {
		// Only the folders this writes: a folder put there by hand stays.
		if e.IsDir() && reportName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keepReports {
		os.RemoveAll(filepath.Join(dir, names[0]))
		names = names[1:]
	}
	return p, nil
}

var reportPage = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>handcheck: {{.Scenario}}</title>
<style>
:root{--vt-palette-0:#000;--vt-palette-1:#c91b00;--vt-palette-2:#00c200;--vt-palette-3:#c7c400;--vt-palette-4:#2a5bd7;--vt-palette-5:#c930c7;--vt-palette-6:#00c5c7;--vt-palette-7:#c7c7c7;--vt-palette-8:#686868;--vt-palette-9:#ff6e67;--vt-palette-10:#5ffa68;--vt-palette-11:#fffc67;--vt-palette-12:#6871ff;--vt-palette-13:#ff77ff;--vt-palette-14:#60fdff;--vt-palette-15:#fff}
body{font:15px/1.45 system-ui,sans-serif;margin:24px;color:#222;max-width:1100px}
h1{font-size:20px}h2{font-size:17px;margin-top:28px}
.pass{color:#1a7f37}.fail{color:#cf222e}.notrun{color:#777}
.step{margin:10px 0 4px;font-family:ui-monospace,monospace;font-size:13px}
.err{white-space:pre-wrap;color:#cf222e;font-family:ui-monospace,monospace;font-size:13px}
pre.screen{background:#1e1e1e;color:#ddd;padding:8px 10px;border-radius:6px;overflow-x:auto;font:13px/1.25 ui-monospace,Menlo,monospace;margin:4px 0 12px}
pre.screen span[style*="invert(100%)"]{filter:none!important;background:#ddd;color:#1e1e1e!important}
details pre{background:#f6f8fa;padding:8px;overflow-x:auto;font-size:12px}
.meta{color:#555;font-size:13px}
</style></head><body>
<h1>{{.Scenario}}</h1>
<p class="meta">Started {{.Started}} · client from {{.Client}} · server {{.Server}}<br>
{{.Passed}} passed, {{.Failed}} failed, {{.NotRun}} not run. Each check shows its steps and the screen each step was judged on.</p>
{{range .Checks}}<h2 class="{{.Status}}">{{if eq .Status "pass"}}✓{{else if eq .Status "fail"}}✗{{else}}–{{end}} {{.Label}}</h2>
{{range .Steps}}<div class="step">{{.Step}} <span class="meta">({{.Pos}}{{if ne .Pane "1"}}, pane {{.Pane}}{{end}})</span></div>
{{if .Err}}<div class="err">{{.Err}}</div>{{end}}
{{if .Screen}}<pre class="screen">{{.Screen}}</pre>{{end}}
{{end}}{{end}}
<details><summary>Server log</summary><pre>{{.Log}}</pre></details>
</body></html>
`))
