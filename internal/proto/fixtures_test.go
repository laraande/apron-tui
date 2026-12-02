package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const wireFixtures = "../../protocol/tests/fixtures/wire"

type wireFixture struct {
	Kind     string `json:"kind"`
	Variants []struct {
		Name  string                      `json:"name"`
		Steps []map[string]jsontext.Value `json:"steps"`
	} `json:"variants"`
}

// withJSONRPC adds "jsonrpc": "2.0" at the top level of a frame, as the
// fixtures' second run does (wire README, "Common structure").
func withJSONRPC(t *testing.T, frame jsontext.Value) jsontext.Value {
	t.Helper()
	var m map[string]jsontext.Value
	if err := json.Unmarshal(frame, &m); err != nil {
		t.Fatal(err)
	}
	m["jsonrpc"] = jsontext.Value(`"2.0"`)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestWireFixturesDecode decodes every frame that the shared wire fixtures
// send to a client (receive steps, and replies built from reply steps), in
// both envelope forms. The two forms must decode to the same Frame: the
// "jsonrpc" key is ignored (§1).
func TestWireFixturesDecode(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(wireFixtures, "*", "*.json"))
	if err != nil || len(files) < 30 {
		t.Fatalf("found %d wire fixtures (%v); run `git submodule update --init`", len(files), err)
	}
	total := 0
	for _, file := range files {
		name, _ := filepath.Rel(wireFixtures, file)
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var fx wireFixture
			if err := json.Unmarshal(raw, &fx); err != nil {
				t.Fatal(err)
			}
			for _, v := range fx.Variants {
				methods := map[string]string{} // capture label -> method
				for i, step := range v.Steps {
					var frame jsontext.Value
					var replyTo string
					switch {
					case step["request"] != nil:
						var r struct {
							As    string `json:"as"`
							Match struct {
								Method string `json:"method"`
							} `json:"match"`
						}
						if err := json.Unmarshal(step["request"], &r); err != nil {
							t.Fatalf("%s step %d: %v", v.Name, i, err)
						}
						methods[r.As] = r.Match.Method
						continue
					case step["receive"] != nil:
						frame = step["receive"]
					case step["reply"] != nil:
						var r struct {
							To     string         `json:"to"`
							Result jsontext.Value `json:"result,omitzero"`
							Error  jsontext.Value `json:"error,omitzero"`
						}
						if err := json.Unmarshal(step["reply"], &r); err != nil {
							t.Fatalf("%s step %d: %v", v.Name, i, err)
						}
						replyTo = r.To
						// The runner sends the captured runtime id; any string works.
						out := map[string]jsontext.Value{"id": jsontext.Value(`"runtime-` + r.To + `"`)}
						if r.Result != nil {
							out["result"] = r.Result
						}
						if r.Error != nil {
							out["error"] = r.Error
						}
						if frame, err = json.Marshal(out); err != nil {
							t.Fatal(err)
						}
					default:
						continue
					}
					total++
					plain, err := DecodeFrame(frame)
					if err != nil {
						t.Errorf("%s step %d: %v\n%s", v.Name, i, err, frame)
						continue
					}
					rpc, err := DecodeFrame(withJSONRPC(t, frame))
					if err != nil {
						t.Errorf("%s step %d with jsonrpc: %v", v.Name, i, err)
						continue
					}
					if !reflect.DeepEqual(plain, rpc) {
						t.Errorf("%s step %d: jsonrpc changes the decoded frame", v.Name, i)
					}
					switch plain.Kind {
					case KindNotification:
						if err := typedParams(plain); err != nil {
							t.Errorf("%s step %d: %s: %v\n%s", v.Name, i, plain.Method, err, frame)
						}
					case KindResponse:
						if plain.Error == nil {
							if err := typedResult(methods[replyTo], plain.Result); err != nil {
								t.Errorf("%s step %d: result of %s: %v", v.Name, i, methods[replyTo], err)
							}
						}
					case KindConnError:
						t.Errorf("%s step %d: unexpected id-less error", v.Name, i)
					}
				}
			}
		})
	}
	if total < 500 {
		t.Errorf("decoded only %d frames; the fixtures were not read", total)
	}
}
