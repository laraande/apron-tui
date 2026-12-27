package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestParseShare(t *testing.T) {
	const usage = "share USER ROOM TITLE"
	for _, c := range []struct{ line, want string }{
		{"share bob ops demo.mp4", ""},
		{"share me ops \"my notes.txt\"", ""},
		{"share bob ops demo.mp4 type video/mp4", ""},
		{"share bob ops a.svg type image/svg+xml", ""},
		{"share bob ops demo.mp4 pending", ""},
		{"share bob ops \"\"", ""}, // a file with no title
		{"share bob ops", usage},
		{"share bob ops pending", "no TITLE"}, // not a finished file named "pending"
		{"share bob ops pending pending", ""},
		{"share bob ops dots.png picture", ""},
		{"share bob ops picture", "no TITLE"}, // not a file named "picture"
		{"share bob ops dots.png picture pending", usage},
		{"share bob ops dots.png picture type image/png", usage},
		{"share bob ops demo.mp4 done", usage},
		{"share bob ops demo.mp4 type", usage},
		{"share bob ops demo.mp4 pending type video/mp4", usage},
		{"share bob ops demo.mp4 type video/mp4 pending", usage},
		{"share bob ops demo.mp4 type video", "not a media type"},
		{"share bob ops demo.mp4 type \"video/mp4\\nX-A: b\"", "not a media type"},
		// aprond drops a sender's og, so no step can promise one.
		{"share bob ops demo.mp4 description \"A demo\"", usage},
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

// uploadServer takes messages with an upload embed, answering with
// writeURL (given its own host), and records each request and each write.
func uploadServer(t *testing.T, status int, writeURL func(host string) string) (addr string, log func() []string) {
	var mu sync.Mutex
	var got []string
	note := func(s string) { mu.Lock(); defer mu.Unlock(); got = append(got, s) }
	var host string
	ws := fakeWS(t, func() int { return 0 }, func(_ int, method string, p map[string]any) (any, *apronError) {
		b, _ := json.Marshal(p)
		note(method + " " + string(b))
		switch method {
		case "auth":
			return map[string]any{"you": map[string]any{"user_id": "u1"}}, nil
		case "message":
			e := map[string]any{"embed_id": "e1", "kind": "upload"}
			if u := writeURL(host); u != "" {
				e["write_url"] = u
			}
			return map[string]any{"message_id": "m1", "embeds": []any{e}}, nil
		}
		return map[string]any{}, nil
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/ws" {
			ws(w, req)
			return
		}
		b, _ := io.ReadAll(req.Body)
		note(fmt.Sprintf("%s %s %s %t", req.Method, req.URL.Path, req.Header.Get("Content-Type"), len(b) > 0))
		if status/100 == 3 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		fmt.Fprintln(w, "the server's reason")
	}))
	t.Cleanup(srv.Close)
	host = strings.TrimPrefix(srv.URL, "http://")
	return "ws://" + host + "/ws", func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

func goodWriteURL(host string) string { return "http://" + host + "/w/TOKEN" }

func shareRunner(t *testing.T, addr string) *runner {
	t.Helper()
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.address = addr
	t.Cleanup(r.closeActors)
	if err := r.do(mustParse(t, "user bob guest Bob")[0]); err != nil {
		t.Fatal(err)
	}
	r.rooms["ops"] = "r1"
	r.members["r1"] = map[string]bool{}
	return r
}

// A shared file is a message with one upload embed; writing its content
// finishes it (spec 4.8.3), and a pending one is never written. The user
// joins the room first, once.
func TestShareStep(t *testing.T) {
	addr, log := uploadServer(t, http.StatusCreated, goodWriteURL)
	r := shareRunner(t, addr)
	for _, line := range []string{
		"share bob ops demo.mp4 type video/mp4", "share bob ops notes.txt",
		"share bob ops big.iso pending", `share bob ops ""`,
	} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	msg := func(embed string) string {
		return `message {"body":{"embeds":[` + embed + `],"text":""},"room_id":"r1"}`
	}
	want := []string{
		`auth {"name":"Bob","scheme":"guest"}`,
		`room_join {"room_id":"r1"}`,
		msg(`{"kind":"upload","title":"demo.mp4"}`), "PUT /w/TOKEN video/mp4 true",
		msg(`{"kind":"upload","title":"notes.txt"}`), "PUT /w/TOKEN application/octet-stream true",
		msg(`{"kind":"upload","title":"big.iso"}`),
		msg(`{"kind":"upload"}`), "PUT /w/TOKEN application/octet-stream true",
	}
	if got := log(); !slices.Equal(got, want) {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// write_url is a credential: its token stays off published pages.
	if !slices.Equal(r.secrets, []string{"TOKEN"}) {
		t.Errorf("secrets %q, want the write URL's token", r.secrets)
	}
}

// `picture` writes a real PNG, so the server can name it as an image, large
// enough to be drawn over several cells: four plain areas, each in a color
// that `see ... in COLOR` knows.
func TestSharePicture(t *testing.T) {
	var body []byte
	var mediaType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ = io.ReadAll(req.Body)
		mediaType = req.Header.Get("Content-Type")
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	addr, _ := uploadServer(t, http.StatusCreated, func(string) string { return srv.URL + "/w/TOKEN" })
	r := shareRunner(t, addr)
	r.actors["bob"].host = strings.TrimPrefix(srv.URL, "http://")
	if err := r.do(mustParse(t, "share bob ops dots.png picture")[0]); err != nil {
		t.Fatal(err)
	}
	if mediaType != "image/png" {
		t.Errorf("Content-Type %q, want image/png", mediaType)
	}
	img, err := png.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("the file is not a PNG: %v", err)
	}
	size := img.Bounds().Size()
	if size != image.Pt(320, 192) {
		t.Errorf("size %v, want 320x192", size)
	}
	for _, c := range []struct {
		x, y int
		want string
	}{
		{0, 0, "red"}, {159, 95, "red"}, {160, 0, "green"}, {319, 95, "green"},
		{0, 96, "blue"}, {159, 191, "blue"}, {160, 96, "yellow"}, {319, 191, "yellow"},
	} {
		R, G, B, A := img.At(c.x, c.y).RGBA()
		if got := nearest(int(R>>8), int(G>>8), int(B>>8)); got != c.want || A != 0xffff {
			t.Errorf("(%d,%d) is %q with alpha %#x, want opaque %s", c.x, c.y, got, A, c.want)
		}
	}
}

func TestShareFailures(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		url    func(host string) string
		want   string
		writes int
	}{
		{"refused", 413, goodWriteURL, "the server's reason", 1},
		{"redirect", 307, goodWriteURL, "307", 1},
		{"no write URL", 201, func(string) string { return "" }, "no write_url", 0},
		{"another host", 201, func(string) string { return "http://127.0.0.1:1/w/TOKEN" }, "not on the test server", 0},
		{"another scheme", 201, func(h string) string { return "https://" + h + "/w/TOKEN" }, "not on the test server", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr, log := uploadServer(t, c.status, c.url)
			r := shareRunner(t, addr)
			err := r.do(mustParse(t, "share bob ops demo.mp4")[0])
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want one with %q", err, c.want)
			}
			// An error goes to the output and the report: never the credential.
			if err != nil && strings.Contains(err.Error(), "TOKEN") {
				t.Errorf("the error shows the write URL: %v", err)
			}
			n := 0
			for _, l := range log() {
				if strings.HasPrefix(l, "PUT ") {
					n++
				}
			}
			if n != c.writes {
				t.Errorf("%d writes, want %d: %q", n, c.writes, log())
			}
		})
	}
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	if err := r.do(mustParse(t, "share bob ops demo.mp4")[0]); err == nil || !strings.Contains(err.Error(), "no user bob") {
		t.Errorf("err = %v, want no user bob", err)
	}
	r.actors["bob"] = &actor{}
	if err := r.do(mustParse(t, "share bob ops demo.mp4")[0]); err == nil || !strings.Contains(err.Error(), "no room ops") {
		t.Errorf("err = %v, want no room ops", err)
	}
}

// aprond keeps uploads in the user's data folder unless told otherwise, and
// at start deletes those its store doesn't know: the project file must keep
// them in the run's own folder.
func TestUploadsStayInTheRun(t *testing.T) {
	c, err := readConf(filepath.Join("..", "..", "handcheck", "handcheck.conf"))
	if err != nil {
		t.Fatal(err)
	}
	args := c.vals["server-args"]
	i := slices.Index(args, "--upload.dir")
	if i < 0 || i+1 >= len(args) || !strings.HasPrefix(args[i+1], "{state}/") {
		t.Errorf("server-args %q: want --upload.dir with a folder under {state}", args)
	}
}
