package main

import (
	"html/template"
	"strings"
)

// The breadcrumb trail of the published hand-check pages, back to the
// site's front page (the journal), as tools/pages-index draws its own:
// apron-tui › Hand checks › #88 › run at 57fd22052cbe. Hrefs are
// relative, so a page works wherever the site is served from.

type crumb struct{ Name, Href string }

// crumbsCSS styles the trail; each page's own <style> includes it.
const crumbsCSS = `.crumbs{font-size:14px;color:#555;margin:0 0 14px}.crumbs .sep{margin:0 8px}.crumbs [aria-current]{color:#222;font-weight:600}`

var crumbsTmpl = template.Must(template.New("crumbs").Parse(`<nav class="crumbs" aria-label="Breadcrumb">
{{- range $i, $c := .}}{{if $i}}<span class="sep" aria-hidden="true">›</span>{{end}}
{{- if $c.Href}}<a href="{{$c.Href}}">{{$c.Name}}</a>{{else}}<span aria-current="page">{{$c.Name}}</span>{{end}}
{{- end}}</nav>`))

// crumbsHTML draws a trail; the last crumb is the page itself (no link).
func crumbsHTML(cs []crumb) template.HTML {
	if len(cs) > 0 {
		cs[len(cs)-1].Href = ""
	}
	var b strings.Builder
	if err := crumbsTmpl.Execute(&b, cs); err != nil {
		return ""
	}
	return template.HTML(b.String())
}

// The trails, by page. A run's pages are handcheck/pr-<n>/<commit>/<run>/.
func allListCrumbs() []crumb {
	return []crumb{{"apron-tui", "../"}, {"Hand checks", ""}}
}

func prListCrumbs(pr string) []crumb {
	return []crumb{{"apron-tui", "../../"}, {"Hand checks", "../"}, {"#" + pr, ""}}
}

// runCrumbs: a run's page; with several scenarios, scenario names the
// scenario's page, under the run's index.
func runCrumbs(pr, head, scenario string) []crumb {
	cs := []crumb{{"apron-tui", "../../../../"}, {"Hand checks", "../../../"}, {"#" + pr, "../../"}, {"run at " + head, "./"}}
	if scenario != "" {
		cs = append(cs, crumb{scenario, ""})
	}
	return cs
}
