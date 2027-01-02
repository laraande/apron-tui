package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseEmbed(t *testing.T) {
	const usage = "embed USER ROOM KIND TITLE [url ADDRESS]"
	for _, c := range []struct{ line, want string }{
		{"embed bob ops poll Lunch?", ""},
		{"embed me ops iframe \"Build 12\" url https://ci.example/12", ""},
		{"embed bob ops terminal \"make test\"", ""},
		{"embed bob ops iframe \"\" url https://ci.example/12", ""}, // no title
		{"embed bob ops poll url", ""},                              // a title, as in any other place
		{"embed bob ops poll", usage},
		{"embed bob ops iframe url https://ci.example/12", usage}, // no TITLE
		{"embed bob ops iframe Build url", usage},
		{"embed bob ops iframe Build https://ci.example/12", usage},
		{"embed bob ops iframe Build link https://ci.example/12", usage},
		{"embed bob ops iframe Build url https://ci.example/12 more", usage},
		{"embed bob ops iframe Build url \"\"", "no ADDRESS"},
		{"embed bob ops \"\" Build", "no KIND"},
		{"embed bob ops upload a.txt", "share"},
		{"embed bob ops append Plan", "append"},
		// aprond drops the url a sender gives a terminal (spec 4.8.2).
		{"embed bob ops terminal Build url https://ci.example/12", "terminal"},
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

// An embed is a message with that one embed and no text, from a user who
// joins the room first, once. Nothing is written to a terminal's write URL,
// and its token stays off published pages (spec 4.8.3).
func TestEmbedStep(t *testing.T) {
	addr, log := uploadServer(t, http.StatusCreated, goodWriteURL)
	r := shareRunner(t, addr)
	for _, line := range []string{
		`embed bob ops terminal "make test"`,
		`embed bob ops iframe "Build 12" url https://ci.example/12`,
		`embed bob ops poll ""`,
	} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		// From the first step on, the terminal's.
		if !slices.Equal(r.secrets, []string{"TOKEN"}) {
			t.Errorf("after %s: secrets %q, want the write URL's token", line, r.secrets)
		}
	}
	msg := func(embed string) string {
		return `message {"body":{"embeds":[` + embed + `],"text":""},"room_id":"r1"}`
	}
	want := []string{
		`auth {"name":"Bob","scheme":"guest"}`,
		`room_join {"room_id":"r1"}`,
		msg(`{"kind":"terminal","title":"make test"}`),
		msg(`{"kind":"iframe","title":"Build 12","url":"https://ci.example/12"}`),
		msg(`{"kind":"poll"}`),
	}
	if got := log(); !slices.Equal(got, want) {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The server answers a kind it hosts nothing for without a write URL, and
// may refuse a message.
func TestEmbedAnswers(t *testing.T) {
	var refuse atomic.Bool // read by the server's goroutine
	srv := httptest.NewServer(fakeWS(t, func() int { return 0 }, func(_ int, method string, _ map[string]any) (any, *apronError) {
		switch {
		case method == "auth":
			return map[string]any{"you": map[string]any{"user_id": "u1"}}, nil
		case method == "message" && refuse.Load():
			return nil, &apronError{Code: -32602, Message: "no such embed"}
		}
		return map[string]any{}, nil
	}))
	t.Cleanup(srv.Close)
	r := shareRunner(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws")
	step := mustParse(t, "embed bob ops poll Lunch?")[0]
	if err := r.do(step); err != nil {
		t.Errorf("no write URL: %v", err)
	}
	if len(r.secrets) != 0 {
		t.Errorf("secrets %q, want none", r.secrets)
	}
	if err := r.do(mustParse(t, "embed bob ops terminal Build")[0]); err == nil || !strings.Contains(err.Error(), "no write_url") {
		t.Errorf("a terminal without a write URL: err = %v, want one that says so", err)
	}
	refuse.Store(true)
	if err := r.do(step); err == nil || !strings.Contains(err.Error(), "no such embed") {
		t.Errorf("err = %v, want the server's", err)
	}
}

// An answer with more embeds than were sent fails the step, and the token
// of each write URL in it is still kept off published pages.
func TestEmbedAnswerWithTwo(t *testing.T) {
	srv := httptest.NewServer(fakeWS(t, func() int { return 0 }, func(_ int, method string, _ map[string]any) (any, *apronError) {
		switch method {
		case "auth":
			return map[string]any{"you": map[string]any{"user_id": "u1"}}, nil
		case "message":
			return map[string]any{"embeds": []any{
				map[string]any{"write_url": "http://x.test/w/ONE"}, map[string]any{"write_url": "http://x.test/w/TWO"},
			}}, nil
		}
		return map[string]any{}, nil
	}))
	t.Cleanup(srv.Close)
	r := shareRunner(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws")
	err := r.do(mustParse(t, "embed bob ops terminal Build")[0])
	if err == nil || strings.Contains(err.Error(), "ONE") || strings.Contains(err.Error(), "TWO") {
		t.Errorf("err = %v, want one without the tokens", err)
	}
	if !slices.Equal(r.secrets, []string{"ONE", "TWO"}) {
		t.Errorf("secrets %q, want both tokens", r.secrets)
	}
}
