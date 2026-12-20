package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The `user` step's optional `id ID` asks the server for that user_id
// (spec 3.2: user_id is a request with any scheme), so a scenario can type
// `@<id>`.
func TestParseUserID(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"user carol guest Carol id carol", ""},
		{"user carol guest id carol", ""},
		{"user carol guest id", ""}, // the display name "id"
		{"user bob email bob@x.test id bob", ""},
		{"user carol guest Carol id", "user NAME guest"},
		{"user carol guest Carol x carol", "user NAME guest"},
		{"user carol guest Carol id carol more", "user NAME guest"},
		{"user bob email bob@x.test id", "user NAME guest"},
		{"user carol guest Carol id \"\"", "id needs a user_id"},
	} {
		_, err := parseFile(write(t, t.TempDir(), "s.hc", c.line+"\n"), "")
		if c.want == "" && err != nil {
			t.Errorf("%s: %v", c.line, err)
		}
		if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want an error with %q", c.line, err, c.want)
		}
	}
}

// userIDServer signs in guests and email users, giving each the user_id it
// asked for unless that is taken, and logs the auth requests. An email
// code request calls onEmail with the address.
func userIDServer(t *testing.T, taken string, onEmail func(addr string)) (addr string, log func() []string) {
	var mu sync.Mutex
	var reqs []string
	n := 0
	addr = fakeServer(t, func(method string, p map[string]any) (any, *apronError) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := json.Marshal(p)
		reqs = append(reqs, method+" "+string(b))
		if method != "auth" {
			return map[string]any{}, nil
		}
		if p["email"] != nil {
			onEmail(fmt.Sprint(p["email"]))
			return map[string]any{}, nil
		}
		n++
		id, _ := p["user_id"].(string)
		if id == "" || id == taken {
			id = fmt.Sprintf("guest_%d", n)
		}
		res := map[string]any{"you": map[string]any{"user_id": id}}
		if p["scheme"] == "email" {
			res["token"] = "tok"
		}
		return res, nil
	})
	return addr, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), reqs...) }
}

func TestUserIDIsRequested(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["code-match"] = []string{"sign-in code", "code="}
	r.logPath = filepath.Join(r.dir, "server.log")
	mustWriteFile(t, r.logPath, nil, 0o600)
	addr, log := userIDServer(t, "", func(to string) {
		f, _ := os.OpenFile(r.logPath, os.O_APPEND|os.O_WRONLY, 0)
		fmt.Fprintf(f, "msg=\"sign-in code\" to=%s code=C1\n", to)
		f.Close()
	})
	r.address = addr
	defer r.closeActors()
	for _, line := range []string{
		"user carol guest Carol id carol", "user dave guest id dave",
		"user bob email bob@hc.test id bob", "user erin guest Erin",
	} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	want := []string{
		`auth {"name":"Carol","scheme":"guest","user_id":"carol"}`,
		`auth {"name":"dave","scheme":"guest","user_id":"dave"}`,
		`auth {"email":"bob@hc.test","scheme":"email","user_id":"bob"}`,
		`auth {"scheme":"email","token":"C1","user_id":"bob"}`,
		`auth {"name":"Erin","scheme":"guest"}`,
	}
	if got := log(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for name, id := range map[string]string{"carol": "carol", "dave": "dave", "bob": "bob"} {
		if got, _ := r.userID(name); got != id {
			t.Errorf("%s's user_id is %q, want %q", name, got, id)
		}
	}
}

// A server may assign another user_id than the one asked for (taken, or
// not one it accepts); the step fails then, as `@<id>` would name nobody
// or, when the id is taken, another user. Both sign-in forms.
func TestUserIDOtherThanAskedFails(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["code-match"] = []string{"sign-in code", "code="}
	r.logPath = filepath.Join(r.dir, "server.log")
	mustWriteFile(t, r.logPath, nil, 0o600)
	addr, _ := userIDServer(t, "carol", func(to string) {
		f, _ := os.OpenFile(r.logPath, os.O_APPEND|os.O_WRONLY, 0)
		fmt.Fprintf(f, "msg=\"sign-in code\" to=%s code=C1\n", to)
		f.Close()
	})
	r.address = addr
	defer r.closeActors()
	for _, line := range []string{"user carol guest Carol id carol", "user carol email carol@hc.test id carol"} {
		err := r.do(mustParse(t, line)[0])
		if err == nil || !strings.Contains(err.Error(), `asked for user_id "carol"`) ||
			!strings.Contains(err.Error(), `"guest_`) {
			t.Errorf("%s: got %v, want the asked and the given user_id", line, err)
		}
		if r.actors["carol"] != nil {
			t.Errorf("%s: the user is kept after the step failed", line)
		}
	}
}

// A scenario asking for one user_id twice is refused when it is parsed,
// before anything is built (case apart); a server restart frees the ids.
func TestParseUserIDTwice(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"user carol guest id carol\nuser zed guest id Carol\n", "s.hc:2: user: id Carol is already asked for at "},
		{"user carol guest id carol\nserver restart\nuser zed guest id carol\n", ""},
		{"user carol guest id carol\nuser zed guest id zed\n", ""},
		{"user carol guest id @carol\n", "without the @"},
	} {
		_, err := parseFile(write(t, t.TempDir(), "s.hc", c.text), "")
		if c.want == "" && err != nil {
			t.Errorf("%q: %v", c.text, err)
		}
		if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%q: %v, want an error with %q", c.text, err, c.want)
		}
	}
}
