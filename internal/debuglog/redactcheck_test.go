package debuglog

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// redactCases are frames with what Redact writes for each (good) and what
// a broken one would (bad); FuzzRedact takes each in as a seed. The secrets
// are made up.
var redactCases = []struct{ name, in, good, bad string }{
	{"token", `{"token":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"MADE-UP"}`},
	{"code", `{"code":"MADE-UP"}`, `{"code":"[redacted]"}`, `{"code":"MADE-UP"}`},
	{"code_verifier", `{"code_verifier":"MADE-UP"}`, `{"code_verifier":"[redacted]"}`, `{"code_verifier":"MADE-UP"}`},
	{"credential", `{"credential":{"id":"MADE-UP"}}`, `{"credential":"[redacted]"}`, `{"credential":{"id":"MADE-UP"}}`},
	{"write_url", `{"write_url":"https://up.example/w/MADE-UP"}`, `{"write_url":"[redacted]"}`, `{"write_url":"https://up.example"}`},
	{"state", `{"state":"MADE-UP"}`, `{"state":"[redacted]"}`, `{"state":"MADE-UP"}`},
	{"not a string", `{"token":31337}`, `{"token":"[redacted]"}`, `{"token":31337}`},
	{"null", `{"token":null}`, `{"token":"[redacted]"}`, `{"token":null}`},
	{"part of the value", `{"token":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"[redacted]-UP"}`},
	{"nested arrays", `[[1,[{"a":[{"token":"MADE-UP"}]}]]]`, `[[1,[{"a":[{"token":"[redacted]"}]}]]]`, `[[1,[{"a":[{"token":"MADE-UP"}]}]]]`},
	{"an array as the value", `{"token":["MADE-UP",["MADE-UP"]]}`, `{"token":"[redacted]"}`, `{"token":["[redacted]",["MADE-UP"]]}`},
	{"the second of two names", `{"token":"A","token":"MADE-UP"}`, `{"token":"[redacted]","token":"[redacted]"}`, `{"token":"[redacted]","token":"MADE-UP"}`},
	{"escaped name", `{"\u0074oken":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"MADE-UP"}`},
	{"escaped name kept", `{"\u0074oken":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"\u0074oken":"MADE-UP"}`},
	{"escaped value", `{"token":"\u004dADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"\u004dADE-UP"}`},
	{"a code inside an error's data", `{"error":{"data":{"code":31337}}}`, `{"error":{"data":{"code":"[redacted]"}}}`, `{"error":{"data":{"code":31337}}}`},
	{"a code in an array of errors", `{"error":[{"code":31337}]}`, `{"error":[{"code":"[redacted]"}]}`, `{"error":[{"code":31337}]}`},
	{"a string code in an error", `{"error":{"code":"MADE-UP"}}`, `{"error":{"code":"[redacted]"}}`, `{"error":{"code":"MADE-UP"}}`},
	{"in a string", `{"x":"a?token=MADE-UP&b=1"}`, `{"x":"a?token=[redacted]&b=1"}`, `{"x":"a?token=MADE-UP&b=1"}`},
	{"escaped in a string", `["\u0074oken\u003dMADE-UP"]`, `["token=[redacted]"]`, `["\u0074oken\u003dMADE-UP"]`},
	{"the second in a string", `["?code=A&STATE=MADE-UP"]`, `["?code=[redacted]&STATE=[redacted]"]`, `["?code=[redacted]&STATE=MADE-UP"]`},
	{"a verifier in a string", `["?code_verifier=MADE-UP"]`, `["?code_verifier=[redacted]"]`, `["?code_verifier=MADE-UP"]`},
	{"part of the value in a string", `{"x":"a?token=MADE/UP+A&b=1"}`, `{"x":"a?token=[redacted]&b=1"}`, `{"x":"a?token=[redacted]/UP+A&b=1"}`},
	{"JSON quoted in a string", `["bad params {\"token\":\"MADE-UP\",\"b\":1}"]`, `["bad params {\"token\":\"[redacted]\",\"b\":1}"]`, `["bad params {\"token\":\"MADE-UP\",\"b\":1}"]`},
	{"quoted JSON with spaces", `["{\"state\" : \"MADE UP\"}"]`, `["{\"state\" : \"[redacted]\"}"]`, `["{\"state\" : \"[redacted] UP\"}"]`},
	{"quoted JSON in single quotes", `["{'token': 'MADE-UP', 'b': 1}"]`, `["{'token': '[redacted]', 'b': 1}"]`, `["{'token': 'MADE-UP', 'b': 1}"]`},
	{"an escaped quote in quoted JSON", `["{\"token\":\"MADE\\\"UP\",\"b\":1}"]`, `["{\"token\":\"[redacted]\",\"b\":1}"]`, `["{\"token\":\"[redacted]\"UP\",\"b\":1}"]`},
	{"quoted JSON cut short", `["{\"token\":\"MADE UP"]`, `["{\"token\":\"[redacted]"]`, `["{\"token\":\"[redacted] UP"]`},
	{"quoted JSON quoted again", `["{\\\"token\\\":\\\"MADE-UP\\\",\\\"b\\\":1}"]`, `["{\\\"token\\\":\\\"[redacted]"]`, `["{\\\"token\\\":\\\"MADE-UP\\\",\\\"b\\\":1}"]`},
	{"a number in quoted JSON", `["{\"code\":31337,\"b\":1}"]`, `["{\"code\":[redacted],\"b\":1}"]`, `["{\"code\":31337,\"b\":1}"]`},
	{"an object in quoted JSON", `["{\"credential\":{\"id\":\"MADE-UP\"}}"]`, `["{\"credential\":[redacted]"]`, `["{\"credential\":{\"id\":\"MADE-UP\"}}"]`},
	{"a write_url in quoted JSON", `["{\"write_url\":\"https://up.example/w/MADE-UP\"}"]`, `["{\"write_url\":\"[redacted]\"}"]`, `["{\"write_url\":\"https://up.example/w/MADE-UP\"}"]`},
	{"the second in quoted JSON", `["{\"code\":\"A\",\"code_verifier\":\"MADE-UP\"}"]`, `["{\"code\":\"[redacted]\",\"code_verifier\":\"[redacted]\"}"]`, `["{\"code\":\"[redacted]\",\"code_verifier\":\"MADE-UP\"}"]`},
	{"a longer name", `["?access_token=MADE-UP&b=1"]`, `["?access_token=[redacted]&b=1"]`, `["?access_token=MADE-UP&b=1"]`},
	{"a longer name in quoted JSON", `["{\"accessToken\":\"MADE-UP\"}"]`, `["{\"accessToken\":\"[redacted]\"}"]`, `["{\"accessToken\":\"MADE-UP\"}"]`},
	{"each name ending a longer one, in any case", `["X_CODE=A My_State=B\tdbCredential=C#f Old_Write_URL=D PKCE_Code_Verifier=E&Id_TOKEN=MADE-UP z"]`, `["X_CODE=[redacted] My_State=[redacted]\tdbCredential=[redacted]#f Old_Write_URL=[redacted] PKCE_Code_Verifier=[redacted]&Id_TOKEN=[redacted] z"]`, `["X_CODE=[redacted] My_State=[redacted]\tdbCredential=[redacted]#f Old_Write_URL=[redacted] PKCE_Code_Verifier=[redacted]&Id_TOKEN=MADE-UP z"]`},
	{"ends after a colon", `["{'code':1}] 'state'\n:\n2 ,x"]`, `["{'code':[redacted]}] 'state'\n:\n[redacted] ,x"]`, `["{'code':[redacted] 'state'\n:\n[redacted] ,x"]`},
	{"percent-encoded", `["?to=%2F%3Ftoken%3DMADE-UP%26b%3D1&c=2"]`, `["?to=%2F%3Ftoken%3D[redacted]&c=2"]`, `["?to=%2F%3Ftoken%3DMADE-UP%26b%3D1&c=2"]`},
	{"percent-encoded twice", `["token%253dMADE-UP"]`, `["token%253d[redacted]"]`, `["token%253dMADE-UP"]`},
	{"a quoted value", `["code=\"MADE UP\" b=1"]`, `["code=\"[redacted]\" b=1"]`, `["code=[redacted]\"MADE UP\" b=1"]`},
	{"a value in single quotes", `["code='MADE UP' b=1"]`, `["code='[redacted]' b=1"]`, `["code=[redacted] UP' b=1"]`},
	{"an object after =", `["credential={\"id\":\"MADE-UP\"}"]`, `["credential=[redacted]"]`, `["credential=[redacted]\"id\":\"MADE-UP\"}"]`},
	{"quoted JSON quoted again, with spaces", `["{\\\"token\\\" : \\\"MADE-UP\\\"}"]`, `["{\\\"token\\\" : \\\"[redacted]"]`, `["{\\\"token\\\" : \\\"MADE-UP\\\"}"]`},
	{"an array in quoted JSON", `["{\"token\":[\"A\",\"MADE-UP\"]}"]`, `["{\"token\":[redacted]"]`, `["{\"token\":[redacted],\"MADE-UP\"]}"]`},
	{"ends at ] after a colon", `["['code':31337] b"]`, `["['code':[redacted]] b"]`, `["['code':[redacted] b"]`},
	{"ends at a double quote after =", `["to \"/?token=MADE-UP\" b"]`, `["to \"/?token=[redacted]\" b"]`, `["to \"/?token=[redacted] b"]`},
	{"two forms in one string", `["state%3DA token=B then {\"code\":\"MADE-UP\"} b"]`, `["state%3D[redacted] token=[redacted] then {\"code\":\"[redacted]\"} b"]`, `["state%3D[redacted] token=[redacted] then {\"code\":\"MADE-UP\"} b"]`},
	{"an escaped quote after =", `["token=\\\"MADE-UP\\\" b"]`, `["token=\\\"[redacted]"]`, `["token=\\\"[redacted]\\\" b"]`},
	{"a quoted value after a percent-encoded =", `["token%3D\"MADE UP\" b"]`, `["token%3D\"[redacted]\" b"]`, `["token%3D\"[redacted] UP\" b"]`},
	{"an apostrophe in a value after =", `["?token='ab'MADE-UP&b=1"]`, `["?token='[redacted]"]`, `["?token='[redacted]'MADE-UP&b=1"]`},
	{"two apostrophes in front of a value", `["token=''MADE-UP"]`, `["token='[redacted]"]`, `["token='[redacted]'MADE-UP"]`},
	{"a comma after an apostrophe", `["token='ab',MADE-UP"]`, `["token='[redacted]"]`, `["token='[redacted]',MADE-UP"]`},
	{"an apostrophe in two values", `["?code='&token='MADE-UP'"]`, `["?code='[redacted]"]`, `["?code='[redacted]'MADE-UP'"]`},
	{"a raw backslash ends a quoted value", `["{\"code\":\"abc\\\",\"token\":\"MADE-UP\"}"]`, `["{\"code\":\"[redacted]"]`, `["{\"code\":\"[redacted]\":\"MADE-UP\"}"]`},
	{"a raw backslash ends a quoted value after =", `["code=\"abc\\\" token=\"MADE-UP\""]`, `["code=\"[redacted]"]`, `["code=\"[redacted]\"MADE-UP\""]`},
	{"a quoted value in brackets", `["token=Some(\"MADE-UP\") b"]`, `["token=[redacted]"]`, `["token=[redacted]\"MADE-UP\") b"]`},
	{"a quoted value with a prefix", `["token=b\"MADE-UP\" b"]`, `["token=[redacted]"]`, `["token=[redacted]\"MADE-UP\" b"]`},
	{"spaces around =", `["token = \"MADE UP\" b"]`, `["token = \"[redacted]\" b"]`, `["token = \"MADE UP\" b"]`},
	{"a space after =", `["token= MADE-UP b"]`, `["token= [redacted] b"]`, `["token=[redacted] MADE-UP b"]`},
	{"a quoted name before =", `["\"token\"=\"MADE-UP\" b"]`, `["\"token\"=\"[redacted]\" b"]`, `["\"token\"=\"MADE-UP\" b"]`},
	{"a quoted name before =>", `["{\"token\"=>\"MADE-UP\", \"b\"=>1}"]`, `["{\"token\"=>\"[redacted]\", \"b\"=>1}"]`, `["{\"token\"=>\"MADE-UP\", \"b\"=>1}"]`},
	{"a comparison", `["token == \"MADE-UP\" b"]`, `["token == \"[redacted]\" b"]`, `["token == \"MADE-UP\" b"]`},
	{"a verifier in camel case", `["{\"code\":\"A\",\"codeVerifier\":\"MADE-UP\"}"]`, `["{\"code\":\"[redacted]\",\"codeVerifier\":\"[redacted]\"}"]`, `["{\"code\":\"[redacted]\",\"codeVerifier\":\"MADE-UP\"}"]`},
	{"a write URL in camel case", `["writeUrl=https://up.example/w/MADE-UP b"]`, `["writeUrl=[redacted] b"]`, `["writeUrl=https://up.example/w/MADE-UP b"]`},
	{"a verifier with a hyphen", `["?code-verifier=MADE-UP&b=1"]`, `["?code-verifier=[redacted]&b=1"]`, `["?code-verifier=MADE-UP&b=1"]`},
	{"a write URL with a hyphen in quoted JSON", `["{\"write-url\":\"https://up.example/w/MADE-UP\"}"]`, `["{\"write-url\":\"[redacted]\"}"]`, `["{\"write-url\":\"https://up.example/w/MADE-UP\"}"]`},
	{"longer names with a hyphen", `["PKCE-Code-Verifier=A old-write-url=MADE-UP b"]`, `["PKCE-Code-Verifier=[redacted] old-write-url=[redacted] b"]`, `["PKCE-Code-Verifier=[redacted] old-write-url=MADE-UP b"]`},
	{"a name after an empty value", `["state= token=\"MADE-UP\""]`, `["state= [redacted]"]`, `["state= [redacted]\"MADE-UP\""]`},
	{"a longer name after an empty value", `["state= access_token=\"MADE UP\" b"]`, `["state= [redacted]"]`, `["state= [redacted]\"MADE UP\" b"]`},
	{"a name on the line after an empty value", `["code=\ntoken='MADE UP' b"]`, `["code=\n[redacted]"]`, `["code=\n[redacted] UP' b"]`},
	{"a percent-encoded = after an empty value", `["code= token%3D\"MADE-UP\""]`, `["code= [redacted]"]`, `["code= [redacted]\"MADE-UP\""]`},
	{"a name and a space after an empty value", `["state= token= MADE-UP"]`, `["state= [redacted]"]`, `["state= [redacted] MADE-UP"]`},
	{"a quoted name after an empty value", `["state= \"token\" = \"MADE-UP\""]`, `["state= \"[redacted]"]`, `["state= \"[redacted]\" = \"MADE-UP\""]`},
	{"a name right after an empty value", `["state=token=\"MADE-UP\""]`, `["state=[redacted]"]`, `["state=[redacted]\"MADE-UP\""]`},
	{"a name after an empty value and &", `["state=&token=MADE-UP&b=1"]`, `["state=[redacted]&token=[redacted]&b=1"]`, `["state=[redacted]&token=MADE-UP&b=1"]`},
	{"a quote after a key in a value", `["token=key:\"MADE-UP\""]`, `["token=[redacted]"]`, `["token=[redacted]\"MADE-UP\""]`},
	{"an escaped quote in brackets", `["err: \"token=Some(\\\"MADE-UP\\\")\""]`, `["err: \"token=[redacted]"]`, `["err: \"token=[redacted]\"MADE-UP\\\")\""]`},
	{"a quoted value with a longer prefix", `["token=str\"MADE-UP\""]`, `["token=[redacted]"]`, `["token=[redacted]\"MADE-UP\""]`},
	{"a value in single quotes with a prefix", `["token=b'MADE UP'"]`, `["token=[redacted]"]`, `["token=[redacted] UP'"]`},
	{"a value in backticks", `["token=\u0060MADE UP\u0060 b"]`, `["token=[redacted]"]`, `["token=[redacted] UP\u0060 b"]`},
	{"a value in curly quotes", `["token=\u201cMADE UP\u201d b"]`, `["token=[redacted]"]`, `["token=[redacted] UP\u201d b"]`},
	{"a quoted value in brackets after a colon", `["{\"token\":Some(\"MADE UP\")}"]`, `["{\"token\":[redacted]"]`, `["{\"token\":[redacted] UP\")}"]`},
	{"a tuple after a colon", `["{'token': ('id', 'MADE-UP')}"]`, `["{'token': [redacted]"]`, `["{'token': [redacted], 'MADE-UP')}"]`},
	{"a map", `["bad credential=map[id:abc signature:MADE-UP]"]`, `["bad credential=[redacted]"]`, `["bad credential=[redacted] signature:MADE-UP]"]`},
	{"a struct", `["credential=Credential{ID:\"abc\",Sig:\"MADE-UP\"}"]`, `["credential=[redacted]"]`, `["credential=[redacted]\"abc\",Sig:\"MADE-UP\"}"]`},
	{"a struct with spaces", `["credential=Credential { id: MADE-UP }"]`, `["credential=[redacted]"]`, `["credential=[redacted] { id: MADE-UP }"]`},
	{"a value in angle brackets", `["token=<MADE UP> b"]`, `["token=[redacted]"]`, `["token=[redacted] UP> b"]`},
	{"a pointer to a struct", `["invalid credential=&{abc MADE-UP}"]`, `["invalid credential=[redacted]"]`, `["invalid credential=[redacted]&{abc MADE-UP}"]`},
	{"a pointer to a string", `["token=&\"MADE-UP\""]`, `["token=[redacted]"]`, `["token=[redacted]&\"MADE-UP\""]`},
	{"a raw string", `["token=r#\"MADE-UP\"#"]`, `["token=[redacted]"]`, `["token=[redacted]#\"MADE-UP\"#"]`},
	{"a strict comparison", `["expected token === \"MADE-UP\" b"]`, `["expected token === \"[redacted]\" b"]`, `["expected token ==[redacted] \"MADE-UP\" b"]`},
	{"a strict comparison without quotes", `["token === MADE-UP b"]`, `["token === [redacted] b"]`, `["token ==[redacted] MADE-UP b"]`},
	{"an unequal comparison", `["token != \"MADE-UP\" b"]`, `["token != \"[redacted]\" b"]`, `["token != \"MADE-UP\" b"]`},
	{"a strict unequal comparison", `["token !== MADE-UP b"]`, `["token !== [redacted] b"]`, `["token !== MADE-UP b"]`},
	{"an assignment", `["token := \"MADE-UP\" b"]`, `["token := \"[redacted]\" b"]`, `["token := \"MADE-UP\" b"]`},
	{"quoted JSON quoted again, with a tab", `["\\\"credential\\\":\\t{\\\"id\\\":\\t\\\"abc\\\",\\n\\t\\\"signature\\\":\\t\\\"MADE-UP\\\"}"]`, `["\\\"credential\\\":[redacted]"]`, `["\\\"credential\\\":[redacted],\\n\\t\\\"signature\\\":\\t\\\"MADE-UP\\\"}"]`},
	{"a quoted URL in an error", `["Get \"https://h.example/?token=MADE-UP\": EOF"]`, `["Get \"https://h.example/?token=[redacted]\": EOF"]`, `["Get \"https://h.example/?token=[redacted]"]`},
	{"an empty value", `["token=&b=1"]`, `["token=[redacted]&b=1"]`, `["token=[redacted]"]`},
	{"base64 padding", `["token=AB==&b=1"]`, `["token=[redacted]&b=1"]`, `["token=[redacted]==&b=1"]`},
	{"punctuation in a value", `["token=A-._~%+/=:@!$*;,?)]}Z b"]`, `["token=[redacted] b"]`, `["token=[redacted])]}Z b"]`},
	{"two forms with nothing between", `["state%3DA token=B {\"code\":\"MADE-UP\"} b"]`, `["state%3D[redacted] token=[redacted]"]`, `["state%3D[redacted] token=[redacted] {\"code\":\"MADE-UP\"} b"]`},
	{"a remark after a value", `["token=MADE-UP (request a1)"]`, `["token=[redacted] (request a1)"]`, `["token=[redacted]"]`},
	{"a remark after a value after a colon", `["'token': MADE-UP (request a1)"]`, `["'token': [redacted] (request a1)"]`, `["'token': [redacted]"]`},
	{"a pointer to a tuple", `["token=&(\"MADE-UP\", 1)"]`, `["token=[redacted]"]`, `["token=[redacted]&(\"MADE-UP\", 1)"]`},
	{"text added at the end", `["token=MADE-UP b"]`, `["token=[redacted] b"]`, `["token=[redacted] bMADE-UP"]`},
	{"an error's code in quoted JSON", `["{\"error\":{\"code\":-32001}}"]`, `["{\"error\":{\"code\":[redacted]}}"]`, `["{\"error\":{\"code\":-32001}}"]`},
	{"a name alone", `["the token \"A\" and state: B"]`, `["the token \"A\" and state: B"]`, `["the token \"[redacted]\" and state: B"]`},
	{"an error's own code", `{"error":{"code":-32001}}`, `{"error":{"code":-32001}}`, `{"error":{"code":"[redacted]"}}`},
	{"a longer member name", `{"error":{"data":{"access_token":"MADE-UP"}}}`, `{"error":{"data":{"access_token":"[redacted]"}}}`, `{"error":{"data":{"access_token":"MADE-UP"}}}`},
	{"a member name in camel case", `{"accessToken":"MADE-UP"}`, `{"accessToken":"[redacted]"}`, `{"accessToken":"MADE-UP"}`},
	{"a verifier's member name in camel case", `{"codeVerifier":"MADE-UP"}`, `{"codeVerifier":"[redacted]"}`, `{"codeVerifier":"MADE-UP"}`},
	{"a write URL's member name in camel case", `{"writeUrl":"https://up.example/w/MADE-UP"}`, `{"writeUrl":"[redacted]"}`, `{"writeUrl":"https://up.example/w/MADE-UP"}`},
	{"a verifier's member name with a hyphen", `{"code-verifier":"MADE-UP"}`, `{"code-verifier":"[redacted]"}`, `{"code-verifier":"MADE-UP"}`},
	{"a write URL's member name with a hyphen", `{"write-url":"https://up.example/w/MADE-UP"}`, `{"write-url":"[redacted]"}`, `{"write-url":"https://up.example/w/MADE-UP"}`},
	{"longer member names with a hyphen", `{"PKCE-Code-Verifier":"A","old-write-url":"MADE-UP"}`, `{"PKCE-Code-Verifier":"[redacted]","old-write-url":"[redacted]"}`, `{"PKCE-Code-Verifier":"[redacted]","old-write-url":"MADE-UP"}`},
	{"a member name in another case", `{"Token":"MADE-UP"}`, `{"Token":"[redacted]"}`, `{"Token":"MADE-UP"}`},
	{"each name ending a longer member name", `{"X_CODE":1,"My_State":"B","dbCredential":{"id":"C"},"Old_Write_URL":"D","PKCE_Code_Verifier":["E"],"Id_TOKEN":"MADE-UP"}`, `{"X_CODE":"[redacted]","My_State":"[redacted]","dbCredential":"[redacted]","Old_Write_URL":"[redacted]","PKCE_Code_Verifier":"[redacted]","Id_TOKEN":"[redacted]"}`, `{"X_CODE":"[redacted]","My_State":"[redacted]","dbCredential":"[redacted]","Old_Write_URL":"[redacted]","PKCE_Code_Verifier":"[redacted]","Id_TOKEN":"MADE-UP"}`},
	{"an escaped longer member name", `{"access_\u0074oken":"MADE-UP"}`, `{"access_token":"[redacted]"}`, `{"access_token":"MADE-UP"}`},
	{"a longer name ending in code in an error", `{"error":{"auth_code":31337}}`, `{"error":{"auth_code":"[redacted]"}}`, `{"error":{"auth_code":31337}}`},
	{"an error's code in another case", `{"error":{"Code":31337}}`, `{"error":{"Code":"[redacted]"}}`, `{"error":{"Code":31337}}`},
	{"an error's code under a longer name", `{"last_error":{"code":31337}}`, `{"last_error":{"code":"[redacted]"}}`, `{"last_error":{"code":31337}}`},
	{"the client's own names in a frame", `{"conn_state":"MADE-UP","close_code":31337}`, `{"conn_state":"[redacted]","close_code":"[redacted]"}`, `{"conn_state":"MADE-UP","close_code":31337}`},
	{"a name inside a member name", `{"token_type":"Bearer","tokens":2,"state_id":3}`, `{"token_type":"Bearer","tokens":2,"state_id":3}`, `{"token_type":"[redacted]","tokens":2,"state_id":3}`},
	{"a member left out", `{"a":1,"b":2}`, `{"a":1,"b":2}`, `{"a":1}`},
	{"a member renamed", `{"a":1}`, `{"a":1}`, `{"b":1}`},
	{"a member too many", `{"a":1}`, `{"a":1}`, `{"a":1,"b":2}`},
	{"an element too many", `[1]`, `[1]`, `[1,2]`},
}

// leakParams name a secret (docs/DESIGN.md §9.6), as a member and inside a
// string, in any case; a longer name that ends in one (access_token) counts
// too. It is the check's own list, not Redact's, so that a name dropped
// there is still checked here.
var leakParams = []string{"token", "code", "state", "code_verifier", "codeVerifier", "code-verifier", "credential", "write_url", "writeUrl", "write-url"}

// leakMemberName says whether a member's name is one of leakParams or ends
// in one.
func leakMemberName(name string) bool {
	for i := range name {
		for _, p := range leakParams {
			if foldedLen(name[i:], p) == len(name)-i {
				return true
			}
		}
	}
	return false
}

// redactLeak reads the frame in and the redacted line out side by side and
// returns what secret of in still shows in out, or "" for none. It skips the
// values of url, avatar and ext, which have rules of their own:
// TestFrameRedaction covers them.
func redactLeak(in, out []byte) string {
	decoder := func(b []byte) *jsontext.Decoder {
		return jsontext.NewDecoder(bytes.NewReader(b), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	}
	return leakValue(decoder(in), decoder(out), "")
}

// leakValue compares the next value of in and of out; parent is the member
// name they are the value of.
func leakValue(in, out *jsontext.Decoder, parent string) string {
	kind := in.PeekKind()
	if got := out.PeekKind(); got != kind {
		return fmt.Sprintf("a value of kind %v came out as kind %v", kind, got)
	}
	tok, err := in.ReadToken()
	if err != nil {
		return "in: " + err.Error()
	}
	var inString string
	if kind == '"' {
		inString = tok.String() // the next read voids tok
	}
	tok, err = out.ReadToken()
	if err != nil {
		return "out: " + err.Error()
	}
	switch kind {
	case '"':
		if p := leakParam(inString, tok.String()); p != "" {
			return fmt.Sprintf("%s in the string %q", p, inString)
		}
	case '[':
		for in.PeekKind() != ']' {
			if leak := leakValue(in, out, ""); leak != "" {
				return leak
			}
		}
		return leakEnd(in, out)
	case '{':
		for in.PeekKind() != '}' {
			if leak := leakMember(in, out, parent); leak != "" {
				return leak
			}
		}
		return leakEnd(in, out)
	}
	return ""
}

// leakEnd reads the end of an array or object of in from both.
func leakEnd(in, out *jsontext.Decoder) string {
	a, errIn := in.ReadToken()
	if errIn != nil {
		return "in: " + errIn.Error()
	}
	end := a.Kind()
	b, errOut := out.ReadToken()
	if errOut != nil {
		return "out: " + errOut.Error()
	}
	if b.Kind() != end {
		return "out holds more than in"
	}
	return ""
}

// leakMember compares one member of an object that is the value of parent.
func leakMember(in, out *jsontext.Decoder, parent string) string {
	tok, err := in.ReadToken()
	if err != nil {
		return "in: " + err.Error()
	}
	name := tok.String() // decoded, so an escaped name counts
	tok, err = out.ReadToken()
	if err != nil {
		return "out: " + err.Error()
	}
	if tok.Kind() != '"' || tok.String() != name {
		return fmt.Sprintf("the member %q is not in out", name)
	}
	// Skipped: see redactLeak.
	own := name == "url" || name == "avatar" || name == "ext"
	if !own && !leakMemberName(name) {
		return leakValue(in, out, name)
	}
	// The code of an error (§1.1) is not a secret.
	errorCode := name == "code" && parent == "error" && in.PeekKind() == '0'
	a, err := in.ReadValue()
	if err != nil {
		return "in: " + err.Error()
	}
	b, err := out.ReadValue()
	if err != nil {
		return "out: " + err.Error()
	}
	switch {
	case own:
	case errorCode:
		if !bytes.Equal(a, b) {
			return fmt.Sprintf("the error's code %s came out as %s", a, b)
		}
	default:
		var s []byte
		if b.Kind() == '"' {
			s, err = jsontext.AppendUnquote(nil, b)
		}
		if err != nil || string(s) != "[redacted]" {
			return fmt.Sprintf("the value of %q: %s", name, b)
		}
	}
	return ""
}

// leakParam reads the string in and the redacted out side by side and
// returns the name in in, in any case, whose value is not exactly
// "[redacted]" in out, "other text" when the rest differs, or "" for
// neither. A value follows the name and an = (or ==, ===, !=, :=, =>), also
// percent-encoded (%3D, %253D), or the name's closing quote and a colon, as
// in JSON.
func leakParam(in, out string) string {
	for in != "" {
		name, before, value := leakNext(in)
		var ok bool
		if out, ok = strings.CutPrefix(out, before); !ok {
			return "other text"
		}
		if name == "" {
			in = ""
			break
		}
		if out, ok = strings.CutPrefix(out, "[redacted]"); !ok {
			return name
		}
		in = in[len(before)+value:]
		if in == "" && out != "" {
			return name
		}
		// Text that the secret's end would leave behind differs from in.
		if in != "" && (out == "" || out[0] != in[0]) {
			return name
		}
	}
	if in == "" && out != "" {
		return "other text"
	}
	return ""
}

const leakSpace = " \t\n\f\r"

// leakNext finds the first secret in s: its name, the text before its value
// (all of s when there is none, with name ""), and the value's length.
func leakNext(s string) (name, before string, value int) {
	name, _, v, param := leakName(s)
	if name == "" {
		return "", s, 0
	}
	quote, v := cutQuote(v)
	value = leakLen(v, quote, param)
	// Another name inside the value: its secret may stand after the end.
	if inner, at, _, _ := leakName(v); inner != "" && at < value {
		value = len(v)
	}
	return name, s[:len(s)-len(v)], value
}

// leakName finds the first name in s with a separator after it: the name,
// where it starts, what follows the separator, and leakSeparator's param.
func leakName(s string) (name string, at int, rest string, param bool) {
	for i := range s {
		for _, p := range leakParams {
			n := foldedLen(s[i:], p)
			if n < 0 {
				continue
			}
			if rest, param, ok := leakSeparator(s[i+n:]); ok {
				return p, i, rest, param
			}
		}
	}
	return "", 0, "", false
}

// foldedLen returns the bytes that p takes at the start of s, in any case,
// or -1.
func foldedLen(s, p string) int {
	runes := 0
	for i := range s {
		if runes == len(p) {
			s = s[:i]
			break
		}
		runes++
	}
	if !strings.EqualFold(s, p) {
		return -1
	}
	return len(s)
}

// leakSeparator returns what follows the separator that s, the text after
// a name, starts with, and whether it is an = and not a colon; ok is false
// when s starts with no separator.
func leakSeparator(s string) (rest string, param, ok bool) {
	quote, v := cutQuote(s)
	v = strings.TrimLeft(v, leakSpace)
	equals := v
	if strings.HasPrefix(v, "!=") || strings.HasPrefix(v, ":=") {
		equals = v[1:]
	}
	if after := strings.TrimLeft(equals, "="); after != equals {
		return strings.TrimLeft(strings.TrimPrefix(after, ">"), leakSpace), true, true
	}
	if after, ok := strings.CutPrefix(v, "%"); ok {
		for strings.HasPrefix(after, "25") {
			after = after[2:]
		}
		if len(after) >= 2 && strings.EqualFold(after[:2], "3D") {
			return strings.TrimLeft(after[2:], leakSpace), true, true
		}
		return "", false, false
	}
	v, ok = strings.CutPrefix(v, ":")
	return strings.TrimLeft(v, leakSpace), false, ok && quote != ""
}

// leakBare match a value not in quotes whose end is plain, after = and
// after a colon: the value (the group) is of plain characters only, and no
// quote or bracket opens after it, except a ( after white space.
var (
	leakBareParam = regexp.MustCompile(`^([A-Za-z0-9\-._~%+/=:@!$*;,?)\]}]*)` +
		`(?:\z|"(?:\z|[\s,}\]):;.&#])|[&#\s]+(?:\z|[^&#\s"'\x60\\{\[(<])|[&#\s]*\s\()`)
	leakBareMember = regexp.MustCompile(`^([A-Za-z0-9\-._~%+/=:@!$*;?)]*)` +
		`(?:\z|[,}\]]|\s[&#\s]*(?:\z|[^&#\s"'\x60\\{\[(<])|(?:\s[&#\s]*)?\s\()`)
)

// leakLen returns the length of the value that s starts with, after the
// quote it opened with, or not in quotes when quote is ""; param is
// leakSeparator's. A value that is not plainly quoted or plainly bare goes
// to the end of s.
func leakLen(s, quote string, param bool) int {
	if quote == "" {
		bare := leakBareMember
		if param {
			bare = leakBareParam
		}
		if m := bare.FindStringSubmatch(s); m != nil {
			return len(m[1])
		}
		return len(s)
	}
	if len(quote) > 1 {
		return len(s)
	}
	escaped := false
	n := strings.IndexFunc(s, func(r rune) bool {
		if escaped || r == '\\' {
			escaped = !escaped
			return false
		}
		return r == rune(quote[0])
	})
	ends := "&#,}]" + leakSpace
	if quote == "'" && param {
		ends = "&#\"" + leakSpace // , } and ] may be part of a query's value
	}
	if n < 0 || n+1 < len(s) && !strings.Contains(ends, s[n+1:n+2]) {
		return len(s)
	}
	return n
}

// cutQuote cuts a quote, double or single, with the backslashes before it,
// from the start of s; quote is "" when s starts with none.
func cutQuote(s string) (quote, rest string) {
	n := len(s) - len(strings.TrimLeft(s, `\`))
	if n < len(s) && (s[n] == '"' || s[n] == '\'') {
		return s[:n+1], s[n+1:]
	}
	return "", s
}

// FuzzRedact's check, redactLeak(in, out), tells what secret of in the
// line out still shows ("" for none). It must not pass a leak: each bad
// line below is what a broken Redact would write for its frame, and each
// good line is what Redact writes.
func TestRedactLeakFindsLeaks(t *testing.T) {
	for _, tc := range redactCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Redact([]byte(tc.in)); err != nil || string(got) != tc.good {
				t.Errorf("Redact(%s) = %s, %v; want %s", tc.in, got, err, tc.good)
			}
			if leak := redactLeak([]byte(tc.in), []byte(tc.good)); leak != "" {
				t.Errorf("redactLeak reports %q in the redacted line %s", leak, tc.good)
			}
			if leak := redactLeak([]byte(tc.in), []byte(tc.bad)); leak == "" {
				t.Errorf("redactLeak passes %s", tc.bad)
			}
		})
	}
}

// Every secret name as a member: alone, ending a longer name, in another
// case, in camel case and with an escape, over each kind of value.
func TestRedactHidesEverySecretMemberName(t *testing.T) {
	for _, p := range leakParams {
		upper := strings.ToUpper(p[:1]) + p[1:]
		escaped := fmt.Sprintf(`\u%04x`, p[0]) + p[1:]
		for _, name := range []string{p, "x_" + p, strings.ToUpper(p), "my" + upper, escaped} {
			for _, value := range []string{`"MADE-UP"`, `31337`, `{"a":"MADE-UP"}`, `["MADE-UP"]`, `true`, `null`} {
				in := `{"data":{"` + name + `":` + value + `}}`
				got, err := Redact([]byte(in))
				if err != nil {
					t.Fatalf("Redact(%s): %v", in, err)
				}
				if !strings.HasSuffix(string(got), `":"[redacted]"}}`) {
					t.Errorf("Redact(%s) = %s; want the value redacted", in, got)
				}
			}
		}
	}
}
