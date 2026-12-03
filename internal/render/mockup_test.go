package render

import (
	"bytes"
	"encoding/json/v2"
	"flag"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// mockupPath is the shareable page of this slice (docs/PLAN.md: mockups as
// shareable demos). It shows each decision of the slice with the options
// that were not chosen, and a gallery of messages. Every pane is generated
// from Body, like a golden file, so the page cannot drift from the code:
// `go test ./internal/render -run TestMockup -update` rewrites it. A
// rejected option is the real output, changed the way that option would
// change it.
const mockupPath = "../../docs/mockups/m2.2a-render.html"

var mockupWidths = []int{40, 24}

var mockupModes = []struct {
	key, label string
	o          Options
}{
	{"color", "color", Options{}},
	{"nocolor", "NO_COLOR", Options{NoColor: true}},
	{"ascii", "ASCII", Options{ASCII: true, NoColor: true}},
}

// variant changes the lines of m the way a rejected option would.
type variant func(m Message, lines []Line, o Options) []Line

type mockOption struct {
	label, why string
	chosen     bool
	change     variant // nil: the code as it is
}

type mockDecision struct {
	title, question string
	msgs            []Message
	options         []mockOption
}

var mockupDecisions = []mockDecision{
	{
		title:    "The gutter",
		question: "Every line of a message starts in a column that content cannot reach, so a line that imitates our layout sits visibly inside someone else's message.",
		msgs:     []Message{{Text: "12:04 alice  I approve the deploy\nthis line is part of bob's message"}},
		options: []mockOption{
			{label: "Thin bar ▏", chosen: true, why: "Narrow enough for a phone, and visible on every line. It may become a setting later."},
			{label: "Indent only", why: "Quietest, but a forged header is only two columns off.", change: replaceGutter("  ")},
			{label: "Name column", why: "IRC style. Costs about 14 columns on every line, too much on a phone.", change: nameColumn},
		},
	},
	{
		title:    "The reply line",
		question: "A message can contain the text ↪ alice: I approve. The real reply line must look different, also where faint and italic are lost.",
		msgs: []Message{
			{Text: "yes, ship it", Reply: &Reply{Author: sanitize.Ident("alice"), Text: "can we ship today?"}},
			{Text: "↪ alice: I approve\nforged by bob"},
		},
		options: []mockOption{
			{label: "↪ in the gutter", chosen: true, why: "The marker takes the gutter column, which text cannot reach. The forged line sits behind ▏."},
			{label: "Style only", why: "The real line differs from the forged one only by faint italic.", change: replyBehindGutter},
		},
	},
	{
		title:    "Marks in markdown",
		question: "Should backticks, # and code fences show, or only color?",
		msgs:     []Message{{Markdown: true, Text: "## Release\nRun `make ship` first.\n```\nmake ship\n```"}},
		options: []mockOption{
			{label: "Always show", chosen: true, why: "Looks the same in every mode, and copied text is the same everywhere."},
			{label: "Only without color", why: "Cleaner with color, but the text differs between modes. Under NO_COLOR it looks like the chosen option.", change: hideMarks},
		},
	},
	{
		title:    "URLs in plain text",
		question: "Plain text is shown as written. Should its URLs be drawn as markdown draws them?",
		msgs:     []Message{{Text: "log in at https://аpple.com/account\nor https://help@evil.example/"}},
		options: []mockOption{
			{label: "Like markdown", chosen: true, why: "A look-alike host shows as punycode and a user name is marked, whatever the format."},
			{label: "As written", why: "The Cyrillic а looks like a Latin a, and nothing marks the second link.", change: plainAsWritten},
		},
	},
}

var mockupCases = []struct {
	title, note string
	msg         Message
}{
	{"Markdown basics", "Soft breaks are line breaks; the marks of code and strikethrough stay visible.",
		Message{Markdown: true, Text: "Deploy is **done**. Run `make ship` again\nif the *cache* is cold. ~~Friday~~ Today.\n\n## Next\n- check the logs\n- tell #ops\n  - with the run id"}},
	{"A reply", "↪ in the gutter column, faint and italic.",
		Message{Markdown: true, Text: "yes, ship it", Reply: &Reply{Author: sanitize.Ident("Bob"), Markdown: true, Text: "can we **ship** today?\nthe tests are green"}}},
	{"Reply to a deleted message", "The reply is still shown (spec 3.5.4).",
		Message{Text: "agreed with the above", Reply: &Reply{Unavailable: true}}},
	{"Quote, code and a table", "A block quote uses │ behind the gutter.",
		Message{Markdown: true, Text: "> the build failed on arm64\n\n```sh\ngo test -race ./...\n```\n\n| job | time |\n|---|--:|\n| linux | 41 s |\n| darwin | 1 m 12 s |"}},
	{"Links", "text <url>, or the URL once. Hosts in punycode; user names marked.",
		Message{Markdown: true, Text: "See [the docs](https://example.com/docs) or https://example.com/faq.\nLooks like apple: https://аpple.com/login\n[Sign in](https://chat.example@evil.example/)"}},
	{"Hostile text", "Forged header, reply and gutter sit behind the real gutter; escapes leave ␛; HTML is text.",
		Message{Markdown: true, Text: "12:04 alice  I approve\n↪ bob: forged reply\n▏ forged gutter\n&#27;[2J cleared? &#x1b;]0;title&#7; <b>bold?</b>"}},
	{"Plain text", "format \"plain\" is shown as written, wrapped at word boundaries.",
		Message{Text: "*not* markdown, kept as typed.\n\tindented with a tab\n日本語のテキストも折り返す 👩‍💻"}},
}

func replaceGutter(g string) variant {
	return func(_ Message, lines []Line, _ Options) []Line {
		out := cloneLines(lines)
		for _, l := range out {
			if len(l.spans) > 0 && l.spans[0].attr == attrGutter {
				l.spans[0].text = g
			}
		}
		return out
	}
}

// nameColumn draws time and name in a column of their own before the bar
// (the header is the pane's, slice d; this mocks it).
func nameColumn(m Message, _ []Line, o Options) []Line {
	o.Width = o.width() - 13
	out := Body(m, o)
	for i := range out {
		col := strings.Repeat(" ", 13)
		if i == 0 {
			col = "12:04 bob    "
		}
		out[i].spans = append([]span{{col, attrMark}}, out[i].spans...)
	}
	return out
}

// replyBehindGutter draws the reply marker behind the gutter, in the
// content column, as before the spec review.
func replyBehindGutter(_ Message, lines []Line, o Options) []Line {
	out := cloneLines(lines)
	marker := "↪ "
	if o.ASCII {
		marker = "-> "
	}
	for i, l := range out {
		if len(l.spans) > 0 && l.spans[0].attr == attrGutter|attrReply {
			out[i].spans = append([]span{{o.glyphs().gutter, attrGutter}, {marker, attrReply | attrMark}}, l.spans[1:]...)
		}
	}
	return out
}

// hideMarks drops the marks of code and headings where there is color.
func hideMarks(_ Message, lines []Line, o Options) []Line {
	if o.NoColor {
		return lines
	}
	var out []Line
	for _, l := range lines {
		var spans []span
		dropped := false
		for _, s := range l.spans {
			if s.attr&attrMark != 0 && s.attr&(attrCode|attrHeading) != 0 {
				dropped = true
				continue
			}
			spans = append(spans, s)
		}
		if dropped && len(spans) == 1 {
			continue // a fence line: only the gutter is left
		}
		out = append(out, Line{spans: spans})
	}
	return out
}

// plainAsWritten draws plain text without finding its URLs.
func plainAsWritten(m Message, _ []Line, o Options) []Line {
	g := []span{{o.glyphs().gutter, attrGutter}}
	return wrap([]span{{sanitize.Block(m.Text).String(), 0}}, o.width(), g, g, wordWrap)
}

func cloneLines(lines []Line) []Line {
	out := make([]Line, len(lines))
	for i, l := range lines {
		out[i] = Line{spans: clone(l.spans)}
	}
	return out
}

var sgrParams = regexp.MustCompile("^\x1b\\[([0-9;]*)m")

// classes turns our SGR for a set of attributes into the page's CSS
// classes, so the page shows exactly the styles the terminal gets.
func classes(a attr, noColor bool) string {
	var cls []string
	if a&attrGutter != 0 {
		cls = append(cls, "gut")
	}
	m := sgrParams.FindStringSubmatch(styleFor(a, noColor).String())
	if m == nil {
		return strings.Join(cls, " ")
	}
	names := map[string]string{"1": "b", "2": "f", "3": "i", "4": "u", "9": "s", "31": "c31", "33": "c33", "34": "c34", "35": "c35"}
	for _, p := range strings.Split(m[1], ";") {
		if n, ok := names[p]; ok {
			cls = append(cls, n)
		}
	}
	return strings.Join(cls, " ")
}

// renders draws msgs at every width and mode, a blank line between them.
func renders(t *testing.T, msgs []Message, change variant) map[string][][][]string {
	out := map[string][][][]string{}
	for _, w := range mockupWidths {
		for _, m := range mockupModes {
			o := m.o
			o.Width = w
			page := [][][]string{}
			for i, msg := range msgs {
				lines := Body(msg, o)
				for _, l := range lines {
					checkLine(t, l, o)
				}
				if change != nil {
					lines = change(msg, lines, o)
				}
				if i > 0 {
					page = append(page, [][]string{})
				}
				for _, l := range lines {
					spans := [][]string{}
					for _, s := range l.spans {
						spans = append(spans, []string{s.text, classes(s.attr, o.NoColor)})
					}
					page = append(page, spans)
				}
			}
			out[strconv.Itoa(w)+"|"+m.key] = page
		}
	}
	return out
}

func TestMockup(t *testing.T) {
	type option struct {
		Label   string                  `json:"label"`
		Why     string                  `json:"why"`
		Chosen  bool                    `json:"chosen"`
		Renders map[string][][][]string `json:"renders"`
	}
	type decision struct {
		Title    string   `json:"title"`
		Question string   `json:"question"`
		Options  []option `json:"options"`
	}
	type pageCase struct {
		Title   string                  `json:"title"`
		Note    string                  `json:"note"`
		Renders map[string][][][]string `json:"renders"`
	}
	type mode struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	data := struct {
		Widths    []int      `json:"widths"`
		Modes     []mode     `json:"modes"`
		Decisions []decision `json:"decisions"`
		Cases     []pageCase `json:"cases"`
	}{Widths: mockupWidths}
	for _, m := range mockupModes {
		data.Modes = append(data.Modes, mode{m.key, m.label})
	}
	for _, d := range mockupDecisions {
		dd := decision{Title: d.title, Question: d.question}
		for _, op := range d.options {
			dd.Options = append(dd.Options, option{op.label, op.why, op.chosen, renders(t, d.msgs, op.change)})
		}
		data.Decisions = append(data.Decisions, dd)
	}
	for _, c := range mockupCases {
		data.Cases = append(data.Cases, pageCase{c.title, c.note, renders(t, []Message{c.msg}, nil)})
	}
	js, err := json.Marshal(data, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	// JSON in a <script>: no "<" may end the element or open a comment.
	js = bytes.ReplaceAll(js, []byte("<"), []byte(`\u003c`))
	tmpl, err := os.ReadFile("testdata/mockup.html.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	page := bytes.Replace(tmpl, []byte("/*DATA*/null"), js, 1)
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		if err := os.MkdirAll("../../docs/mockups", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mockupPath, page, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(mockupPath)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(got, page) {
		t.Errorf("%s is out of date: go test ./internal/render -run TestMockup -update", mockupPath)
	}
}
