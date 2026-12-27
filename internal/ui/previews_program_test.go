package ui

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// lockedBuffer is a program's output, read while it runs.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// textPNG is a PNG of one color with a tEXt chunk that says words.
func textPNG(t *testing.T, words string) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+3] = 200, 255
	}
	m.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	data := append([]byte("tEXtComment\x00"), words...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)-4))
	chunk = append(chunk, data...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(data))
	// Before the IEND chunk, the file's last 12 bytes.
	whole := b.Bytes()
	out := append([]byte{}, whole[:len(whole)-12]...)
	return append(append(out, chunk...), whole[len(whole)-12:]...)
}

// M3.12c2 C25: the program's whole output for a fetched PNG with a text
// chunk holds none of the chunk's text, with kitty graphics and with
// half-blocks.
func TestPreviewProgramOutput(t *testing.T) {
	const secret = "hidden-words-in-the-chunk"
	file := textPNG(t, secret)
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	mux.HandleFunc("/pic.png", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(file) })
	s := httptest.NewServer(mux)
	defer s.Close()
	address := "ws" + strings.TrimPrefix(s.URL, "http") + "/ws"
	for name, tc := range map[string]struct {
		proto tea.ImageProtocol
		drawn string
	}{
		"kitty":       {tea.ImageProtocolKitty, "\x1b_G"},
		"half-blocks": {tea.ImageProtocolHalfBlocks, "▀"},
	} {
		t.Run(name, func(t *testing.T) {
			sess, err := client.New(client.Config{Address: address})
			if err != nil {
				t.Fatal(err)
			}
			m := NewShell([]Server{{Address: address, Session: sess}}, Options{})
			url := s.URL + "/pic.png"
			r := picRec(1, "a picture", upl("pic.png", url, og(map[string]any{"image": map[string]any{"url": url}})))
			out := &lockedBuffer{}
			pKey := tea.KeyPressMsg{Code: 'p', Text: "p"}
			requests, beforeP := 0, false // the program's loop alone writes them
			until := func(p *tea.Program, what string) {
				t.Helper()
				for deadline := time.Now().Add(20 * time.Second); !strings.Contains(out.String(), what); {
					if time.Now().After(deadline) {
						p.Kill()
						t.Fatalf("no %q: %q", what, out.String())
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(out), tea.WithoutSignalHandler(),
				tea.WithFilter(func(m tea.Model, msg tea.Msg) tea.Msg {
					// C21: Bubble Tea is asked about the terminal's images
					// at the first p that opens, and once.
					switch {
					case reflect.TypeOf(msg) == reflect.TypeOf(tea.RequestImageSupport()):
						requests++
					case msg == tea.Msg(pKey):
						if requests == 0 {
							beforeP = true
						}
					}
					return msg
				}),
				tea.WithWindowSize(100, 30), tea.WithImageProtocol(tc.proto),
				tea.WithEnvironment([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "TTY_FORCE=1"}))
			done := make(chan error, 1)
			go func() { _, err := p.Run(); done <- err }()
			for _, msg := range []tea.Msg{
				serverMsg{0, client.StateChanged{State: client.Live}},
				serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "g", Title: "general"}, Ready: true}}}},
				serverMsg{0, viewOf(r)},
				tea.KeyPressMsg{Code: tea.KeyUp},
			} {
				p.Send(msg)
			}
			until(p, "p: preview")
			p.Send(pKey)
			until(p, tc.drawn)
			p.Send(pKey) // closes
			p.Send(pKey) // opens again
			p.Quit()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got := out.String(); strings.Contains(got, secret) || strings.Contains(got, "tEXt") {
				t.Errorf("the chunk's text is in the output")
			}
			if !beforeP || requests != 1 {
				t.Errorf("the terminal was asked %d times; not before p: %v", requests, beforeP)
			}
		})
	}
}
