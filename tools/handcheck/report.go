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
	FrameID   int    // the recording's frame of the screen it was judged or failed on
	Frame     int    // that frame's number on the page (0: none)
	raw       string // rex's capture it was drawn from, to draw again redacted
}

type checkReport struct {
	Label      string
	Status     string // pass, fail, not run
	Steps      []shot
	FirstFrame int // its first frame in the recording (0: none)
}

type report struct {
	Scenario, Client, Server string
	Commit                   string // the client's commit, when built at one
	Path                     string // where its page was written (set after writing)
	Started                  string
	Checks                   []checkReport
	Log                      string
	Passed, Failed, NotRun   int
	Rec                      *recView   // the recording, if any frames
	Pub                      *pubHeader // a published page's header (nil: the local report)

	// For the publish step, which draws the page again from these, redacted.
	start        time.Time
	relPath      string // the scenario's path in the repository
	scenarioText string // its text: the hosts it names may be published
	sha256       string
	paused       bool // it has a pause step
	serverRepo   string
	serverCommit string // in full
	codeMatch    [2]string
	secrets      []string
	rec          *recorder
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
	return redrawWith(captured, func(t string) string { return t })
}

// redrawWith is redraw with each run's text passed through text first
// (to redact it).
func redrawWith(captured string, text func(string) string) template.HTML {
	var b strings.Builder
	for _, r := range parseRuns(captured) {
		var keep []string
		for _, d := range strings.Split(r.style, ";") {
			if cssDecl.MatchString(d) {
				keep = append(keep, strings.TrimSpace(d))
			}
		}
		keep = reverse(keep)
		text := template.HTMLEscapeString(text(r.text))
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

// The page's policy: no script but playback (by its hash), styles only
// inline, nothing loaded. It is the first element of the head.
var reportPolicy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src '` + playbackHash + `'; style-src 'unsafe-inline'; img-src 'self'; base-uri 'none'; form-action 'none'">`

var reportPage = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en"><head>` + reportPolicy + `<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>handcheck: {{.Scenario}}</title>
<style>
:root{--vt-palette-0:#000;--vt-palette-1:#c91b00;--vt-palette-2:#00c200;--vt-palette-3:#c7c400;--vt-palette-4:#2a5bd7;--vt-palette-5:#c930c7;--vt-palette-6:#00c5c7;--vt-palette-7:#c7c7c7;--vt-palette-8:#686868;--vt-palette-9:#ff6e67;--vt-palette-10:#5ffa68;--vt-palette-11:#fffc67;--vt-palette-12:#6871ff;--vt-palette-13:#ff77ff;--vt-palette-14:#60fdff;--vt-palette-15:#fff}
body{font:15px/1.45 system-ui,sans-serif;margin:24px;color:#222;max-width:1500px}
h1{font-size:20px}h2{font-size:17px;margin-top:28px}
.pass{color:#1a7f37}.fail{color:#cf222e}.notrun{color:#777}
.step{margin:10px 0 4px;font-family:ui-monospace,monospace;font-size:13px}
.err{white-space:pre-wrap;color:#cf222e;font-family:ui-monospace,monospace;font-size:13px}
pre.screen{background:#1e1e1e;color:#ddd;padding:8px 10px;border-radius:6px;overflow-x:auto;font:13px/1.25 ui-monospace,Menlo,monospace;margin:4px 0 12px;max-width:1100px}
details pre{background:#f6f8fa;padding:8px;overflow-x:auto;font-size:12px}
.meta{color:#555;font-size:13px}
` + crumbsCSS + `
.pub{background:#fff8f2;border:1px solid #f3c9a8;border-radius:8px;padding:10px 14px;margin:0 0 14px;font-size:14px}
label.jump{text-decoration:underline;text-decoration-color:#ff4f00;text-underline-offset:3px;cursor:pointer;font-family:system-ui,sans-serif;font-size:13px;color:#222}
.rec{position:relative;margin:12px 0 24px}
.rec>input{position:absolute;top:0;left:0;width:1px;height:1px;margin:0;opacity:0;pointer-events:none}
.rec .g{display:grid;grid-template-columns:minmax(0,1fr) 280px;gap:16px;align-items:start}
@media(max-width:1000px){.rec .g{grid-template-columns:1fr}}
.fr{display:none}
.frnav,.play{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:8px;align-items:center}
.frnav label,.frnav .off,.play button{font:13px ui-monospace,monospace;min-height:34px;min-width:44px;padding:0 12px;border:1px solid #ccc;border-radius:8px;background:#fff;color:#222;display:inline-flex;align-items:center;cursor:pointer;user-select:none}
.frnav .off{opacity:.4;cursor:default}
.play .pp{min-width:104px;border-color:#ff4f00}.play .pp[aria-pressed=true]{background:#ff4f00;color:#fff}
.play .sp{display:inline-flex}.play .sp button{border-radius:0}.play .sp button:first-child{border-radius:8px 0 0 8px}.play .sp button:last-child{border-radius:0 8px 8px 0}.play .sp button+button{border-left:0}
.play .sp button[aria-pressed=true]{background:#222;color:#fff}
.frhead{display:flex;flex-wrap:wrap;gap:4px 14px;align-items:baseline;font-size:14px}
.num{font:13px ui-monospace,monospace;color:#555}
.frhead code{font-weight:bold}
.frcheck{font-size:13px;color:#555;margin:0 0 6px}
.jm,.fm{font-size:12px;font-weight:bold;color:#fff;background:#ff4f00;border-radius:99px;padding:1px 8px}.fm{background:#cf222e}
.gap{font-size:13px;color:#555;border-left:3px solid #ccc;padding:2px 8px;margin:0 0 6px}
.screens{display:flex;flex-wrap:wrap;gap:10px;cursor:pointer;border:2px solid transparent;border-radius:10px;padding:2px;overflow-x:auto}
.fr.judged .screens{border-color:#ff4f00}.fr.failed .screens{border-color:#cf222e}
.rec:has(>input:focus-visible) .screens{outline:2px dashed #ff4f00;outline-offset:3px}
.scr{background:#1e1e1e;color:#ddd;border-radius:7px;padding:6px 10px 8px;border:1px solid transparent}
.scr.act{border-color:#777}
.scr pre{margin:0;font:12px/1.25 ui-monospace,Menlo,monospace;white-space:pre}
.scr .pl{display:block;font:11px ui-monospace,monospace;color:#8b8f96;margin-bottom:3px}
.side{border:1px solid #ccc;border-radius:10px;max-height:600px;overflow-y:auto}
.side .h{font-size:14px;font-weight:500;padding:8px 12px;border-bottom:1px solid #ccc;position:sticky;top:0;background:#fff}
ol.steps{list-style:none;margin:0;padding:4px 0}
ol.steps li.ck{font-size:13px;font-weight:500;padding:8px 12px 2px}
ol.steps li.cap{font-size:12px;color:#555;padding:2px 12px 2px 22px}
ol.steps label{display:block;padding:3px 12px 3px 20px;font:12px ui-monospace,monospace;cursor:pointer}
ol.steps label:hover{background:#f3f3f3}
ol.steps .m{color:#ff4f00}ol.steps .x{color:#cf222e}
.sub{color:#777;font-family:system-ui,sans-serif;font-size:11px}
</style>{{with .Rec}}<style>{{.CSS}}</style>{{end}}</head><body>
{{with .Pub}}{{.Crumbs}}{{end}}
<h1>{{.Scenario}}</h1>
{{with .Pub}}<div class="pub">Published hand check of <b>pull request #{{.PR}}</b> at <code>{{.Head}}</code> · runner <b>{{.Runner}}</b> (<code>tools/handcheck</code> at <code>{{.RunnerCommit}}</code>{{if .OnMain}}, on main{{end}}) · aprond <code>{{.Server}}</code><br>
<span id="handcheck-published-by"></span>Redacted: {{.Redacted}}<br>
<a href="run.json">run.json</a> · <a href="log.txt">server log (log.txt)</a> · <a href="../../">all runs of #{{.PR}}</a>{{range .Others}} · <a href="{{.Href}}">{{.Name}}</a>{{end}}<br>
Again: <code>{{.Again}}</code> <span class="meta">(it builds the pull request's head, which may have moved since {{.Head}})</span></div>
{{end}}<p class="meta">Started {{.Started}} · client from {{.Client}} · server {{.Server}}<br>
{{.Passed}} passed, {{.Failed}} failed, {{.NotRun}} not run. Each check shows its steps and the screen each step was judged on.</p>
{{with .Rec}}<h2>Recording</h2>
<p class="meta">{{len .Frames}} frames over {{.Secs}} s{{if .LeftOut}}: {{.Captured}} frames captured, {{.LeftOut}} left out (past the cap, each step keeps its last frame and the frames between are thinned){{end}}. Click a frame or a step, then ← → step through it; ▶ plays it. ◆ marks a frame a check was judged on.</p>
<section class="rec" aria-label="the run's recording">
{{range .Frames}}<input type="radio" name="frames" id="f{{.N}}"{{if .Initial}} checked{{end}} aria-label="frame {{.N}}: {{.Step}}">
{{end}}<div class="g"><div class="view">
{{range .Frames}}<div class="fr f{{.N}}{{if .Judged}} judged{{end}}{{if .Failed}} failed{{end}}">
<div class="frnav">{{if .Prev}}<label for="f1">⏮ first</label><label for="f{{.Prev}}">‹ prev</label>{{else}}<span class="off">⏮ first</span><span class="off">‹ prev</span>{{end}}{{if .Next}}<label for="f{{.Next}}">next ›</label><label for="f{{.Of}}">last ⏭</label>{{else}}<span class="off">next ›</span><span class="off">last ⏭</span>{{end}}</div>
<div class="frhead"><span class="num">frame {{.N}} of {{.Of}}</span><span class="num">{{.Time}}</span><span><code>{{.Step}}</code> <span class="num">{{.Pos}}{{if ne .Pane "1"}} · pane {{.Pane}}{{end}}</span></span>{{if .Judged}}<span class="jm">◆ judged</span>{{end}}{{if .Failed}}<span class="fm">✗ failed</span>{{end}}</div>
<div class="frcheck">{{.Check}}</div>
{{if .Err}}<div class="err">{{.Err}}</div>{{end}}
{{if .Gap}}<div class="gap">{{.Gap}} frames left out before this one</div>{{end}}
<label for="f{{.N}}" class="screens">{{range .Panes}}<div class="scr{{if .Acting}} act{{end}}"><span class="pl">pane {{.Name}}</span><pre>{{.Screen}}</pre></div>{{end}}</label>
</div>
{{end}}</div>
<div class="side"><div class="h">Steps</div><ol class="steps">
{{range .Steps}}{{if .Check}}<li class="ck"><span class="{{.Status}}">{{if eq .Status "pass"}}✓{{else if eq .Status "fail"}}✗{{else}}–{{end}}</span> {{.Check}}</li>
{{else}}{{if .Gap}}<li class="cap">··· {{.Gap}} frames left out ···</li>
{{end}}<li><label for="f{{.To}}" class="{{.Class}}">{{.Step}}{{if .Judged}} <span class="m">◆</span>{{end}}{{if .Failed}} <span class="x">✗</span>{{end}}{{if gt .Frames 1}} <span class="sub">{{.Frames}} frames</span>{{end}} <span class="sub">:{{.Line}}</span></label></li>
{{end}}{{end}}</ol></div></div>
</section>{{end}}
{{range .Checks}}<h2 class="{{.Status}}">{{if eq .Status "pass"}}✓{{else if eq .Status "fail"}}✗{{else}}–{{end}} {{.Label}}{{if .FirstFrame}} <label for="f{{.FirstFrame}}" class="jump">in the recording</label>{{end}}</h2>
{{range .Steps}}<div class="step">{{.Step}} <span class="meta">({{.Pos}}{{if ne .Pane "1"}}, pane {{.Pane}}{{end}})</span>{{if .Frame}} <label for="f{{.Frame}}" class="jump">frame {{.Frame}}</label>{{end}}</div>
{{if .Err}}<div class="err">{{.Err}}</div>{{end}}
{{if .Screen}}<pre class="screen">{{.Screen}}</pre>{{end}}
{{end}}{{end}}
{{if not .Pub}}<details><summary>Server log</summary><pre>{{.Log}}</pre></details>{{end}}
<script>` + playback + `</script>
</body></html>
`))
