package proto

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

const specPath = "../../protocol/PROTOCOL.md"

// jsoncBlock is one ```jsonc block of PROTOCOL.md.
type jsoncBlock struct {
	line int // line of the opening fence
	text string
}

func readSpecBlocks(t testing.TB) []jsoncBlock {
	t.Helper()
	f, err := os.Open(specPath)
	if err != nil {
		t.Fatalf("%v (run `git submodule update --init`)", err)
	}
	defer f.Close()
	var blocks []jsoncBlock
	var cur *jsoncBlock
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		l := sc.Text()
		switch {
		case cur == nil && strings.HasPrefix(l, "```jsonc"):
			cur = &jsoncBlock{line: n}
		case cur != nil && strings.HasPrefix(l, "```"):
			blocks = append(blocks, *cur)
			cur = nil
		case cur != nil:
			cur.text += l + "\n"
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return blocks
}

var (
	reEmptySlot  = regexp.MustCompile(`,(\s*,)+`)
	reTrailComma = regexp.MustCompile(`,(\s*[}\]])`)
	reLeadComma  = regexp.MustCompile(`([{\[]\s*),`)
)

// cleanJSONC turns the spec's annotated JSON into JSON: it drops // comments
// and the "..." placeholders that stand for elided members and elements,
// and the commas they leave behind. String literals are never changed.
func cleanJSONC(src string) string {
	var out, seg strings.Builder
	flush := func() {
		s := strings.ReplaceAll(seg.String(), "...", "")
		s = reEmptySlot.ReplaceAllString(s, ",")
		s = reTrailComma.ReplaceAllString(s, "$1")
		s = reLeadComma.ReplaceAllString(s, "$1")
		out.WriteString(s)
		seg.Reset()
	}
	for i := 0; i < len(src); i++ {
		switch {
		case src[i] == '"':
			flush()
			j := i + 1
			for j < len(src) && src[j] != '"' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			out.WriteString(src[i : j+1])
			i = j
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
			seg.WriteByte('\n')
		default:
			seg.WriteByte(src[i])
		}
	}
	flush()
	return out.String()
}

func TestCleanJSONC(t *testing.T) {
	for in, want := range map[string]string{
		`{"a": "x // y", "b": 1} // c`:   `{"a": "x // y", "b": 1} `,
		`{"a": 1, ...}`:                  `{"a": 1}`,
		`[{"a": "...", ...}, ...]`:       `[{"a": "..."}]`,
		`{"from": {...}, "body": {...}}`: `{"from": {}, "body": {}}`,
		`{"a": [1, ..., 2]}`:             `{"a": [1, 2]}`,
		`{..., "a": 1}`:                  `{ "a": 1}`,
	} {
		noSpace := func(s string) string { return strings.Join(strings.Fields(s), "") }
		if got := cleanJSONC(in); noSpace(got) != noSpace(want) {
			t.Errorf("cleanJSONC(%q) = %q, want %q", in, got, want)
		}
	}
}

// specValues returns the JSON values of a block. A block that holds a bare
// member, such as `"from": {...}`, is read as an object with that member.
func specValues(b jsoncBlock) ([]jsontext.Value, bool, error) {
	text := strings.TrimSpace(cleanJSONC(b.text))
	fragment := strings.HasPrefix(text, `"`)
	if fragment {
		text = "{" + text + "}"
	}
	d := jsontext.NewDecoder(strings.NewReader(text))
	var vals []jsontext.Value
	for {
		v, err := d.ReadValue()
		if errors.Is(err, io.EOF) {
			return vals, fragment, nil
		}
		if err != nil {
			return vals, fragment, err
		}
		vals = append(vals, v.Clone())
	}
}

func isFrameShaped(v jsontext.Value) bool {
	var m map[string]jsontext.Value
	if v.Kind() != '{' || json.Unmarshal(v, &m) != nil {
		return false
	}
	for _, k := range []string{"method", "id", "result", "error"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// typedParams decodes the params of the methods whose types this package
// defines: notifications the client receives, and requests it sends.
func typedParams(f Frame) error {
	var err error
	switch {
	case f.Method == MethodServer:
		_, err = DecodeParams[Server](f)
	case f.Method == MethodUser:
		_, err = DecodeParams[UserNotice](f)
	case f.Method == MethodMessage:
		_, err = DecodeParams[Message](f)
	case f.Method == MethodAuth && f.HasID:
		_, err = DecodeParams[Auth](f)
	case f.Method == MethodMe && f.HasID:
		_, err = DecodeParams[Me](f)
	}
	return err
}

func typedResult(method string, result jsontext.Value) error {
	var err error
	switch method {
	case MethodAuth:
		_, err = DecodeResult[AuthResult](result)
	case MethodMe:
		_, err = DecodeResult[MeResult](result)
	case MethodMessage:
		_, err = DecodeResult[MessageResult](result)
	}
	return err
}

// TestSpecExamplesDecode is the M0 criterion "every PROTOCOL.md example
// decodes" (docs/DESIGN.md §12): every frame of every example block decodes
// as an envelope (§1.1), and the frames and fragments of the core types
// (§3) decode as those types. Unknown keys in them are ignored (§1).
func TestSpecExamplesDecode(t *testing.T) {
	blocks := readSpecBlocks(t)
	if len(blocks) < 40 {
		t.Fatalf("found %d jsonc blocks in %s; the extraction is broken", len(blocks), specPath)
	}
	var frames, typed, fragments int
	for _, b := range blocks {
		vals, fragment, err := specValues(b)
		if err != nil {
			t.Errorf("PROTOCOL.md:%d: block does not parse after cleaning: %v", b.line, err)
			continue
		}
		if len(vals) == 0 {
			t.Errorf("PROTOCOL.md:%d: block holds no JSON value", b.line)
		}
		if fragment {
			fragments++
			var m struct {
				From *User `json:"from"`
				Body *Body `json:"body"`
			}
			if err := json.Unmarshal(vals[0], &m); err != nil {
				t.Errorf("PROTOCOL.md:%d: fragment: %v", b.line, err)
			}
			continue
		}
		methods := map[string]string{} // request id -> method, within a block
		for _, v := range vals {
			if !isFrameShaped(v) {
				continue // a record or another non-frame object
			}
			frames++
			f, err := DecodeFrame(v)
			if err != nil {
				t.Errorf("PROTOCOL.md:%d: %v\n%s", b.line, err, v)
				continue
			}
			switch f.Kind {
			case KindNotification:
				if f.HasID {
					methods[f.ID] = f.Method
				}
				if err := typedParams(f); err != nil {
					t.Errorf("PROTOCOL.md:%d: %s: %v\n%s", b.line, f.Method, err, v)
				}
				typed++
			case KindResponse:
				if f.Error == nil {
					if err := typedResult(methods[f.ID], f.Result); err != nil {
						t.Errorf("PROTOCOL.md:%d: result of %s: %v\n%s", b.line, methods[f.ID], err, v)
					}
				}
				typed++
			}
		}
	}
	t.Logf("%d blocks, %d frames, %d decoded by kind, %d fragments", len(blocks), frames, typed, fragments)
	if frames < 140 {
		t.Errorf("only %d frames found; the extraction is broken", frames)
	}
}
