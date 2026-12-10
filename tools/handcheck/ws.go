package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// wsConn is the client side of a WebSocket (RFC 6455) over plain TCP: text
// messages only, enough to talk to a local test server. One goroutine
// reads; writes may come from any.
type wsConn struct {
	c  net.Conn
	r  *bufio.Reader
	mu sync.Mutex // one frame written at a time: a reader answers pings while a caller writes
}

// wsGUID is the fixed value of RFC 6455 section 1.3.
const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// maxMessage bounds one message, so a broken peer cannot grow memory
// without limit.
const maxMessage = 16 << 20

// wsDial opens a ws:// URL. It sends no Origin header.
func wsDial(raw string, timeout time.Duration) (*wsConn, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "ws" {
		return nil, fmt.Errorf("%s: only ws:// is supported", raw)
	}
	host := u.Host
	if u.Port() == "" {
		host += ":80"
	}
	c, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return nil, err
	}
	var k [16]byte
	if _, err := rand.Read(k[:]); err != nil {
		c.Close()
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(k[:])
	path := u.RequestURI()
	req := "GET " + path + " HTTP/1.1\r\nHost: " + u.Host +
		"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: " + key +
		"\r\nSec-WebSocket-Version: 13\r\n\r\n"
	_ = c.SetDeadline(time.Now().Add(timeout)) // a failure surfaces in the next read or write
	if _, err := io.WriteString(c, req); err != nil {
		c.Close()
		return nil, err
	}
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, &http.Request{Method: http.MethodGet})
	if err != nil {
		c.Close()
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		c.Close()
		return nil, fmt.Errorf("%s: handshake answered %s", raw, resp.Status)
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != wsAccept(key) {
		c.Close()
		return nil, fmt.Errorf("%s: wrong Sec-WebSocket-Accept", raw)
	}
	_ = c.SetDeadline(time.Time{}) // a failure surfaces in the next read or write
	return &wsConn{c: c, r: r}, nil
}

func wsAccept(key string) string {
	h := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

// Write sends one text message, masked as a client must.
func (w *wsConn) Write(msg []byte) error {
	return w.writeFrame(0x1, msg)
}

func (w *wsConn) writeFrame(op byte, payload []byte) error {
	n := len(payload)
	if n > maxMessage {
		return fmt.Errorf("websocket: a %d-byte message is too large (limit %d)", n, maxMessage)
	}
	hdr := []byte{0x80 | op}
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n <= 0xffff:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	hdr = append(hdr, mask[:]...)
	w.mu.Lock()
	defer w.mu.Unlock()
	// A peer that stops reading must not block every later write.
	_ = w.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	masked := make([]byte, n)
	for i, b := range payload {
		masked[i] = b ^ mask[i%4]
	}
	bufs := net.Buffers{hdr, masked}
	_, err := bufs.WriteTo(w.c)
	return err
}

// errClosed is returned by Read after the peer's close frame.
var errClosed = errors.New("websocket closed")

// Read returns the next text message. It answers pings, skips pongs, and
// joins fragments.
func (w *wsConn) Read(deadline time.Time) ([]byte, error) {
	_ = w.c.SetReadDeadline(deadline) // a failure surfaces in the read below
	var msg []byte
	for {
		fin, op, payload, err := w.readFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case 0x8:
			return nil, errClosed
		case 0x9:
			if err := w.writeFrame(0xA, payload); err != nil {
				return nil, err
			}
			continue
		case 0xA:
			continue
		case 0x1, 0x2, 0x0:
			if len(msg)+len(payload) > maxMessage {
				return nil, errors.New("websocket message too large")
			}
			msg = append(msg, payload...)
			if fin {
				return msg, nil
			}
		default:
			return nil, fmt.Errorf("websocket: unknown opcode %d", op)
		}
	}
}

func (w *wsConn) readFrame() (fin bool, op byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(w.r, h[:]); err != nil {
		return
	}
	fin, op = h[0]&0x80 != 0, h[0]&0x0f
	masked := h[1]&0x80 != 0
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(w.r, b[:]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(w.r, b[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if n > maxMessage {
		err = errors.New("websocket frame too large")
		return
	}
	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(w.r, mask[:]); err != nil {
			return
		}
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(w.r, payload); err != nil {
		return
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return
}

// Close sends a close frame and closes the connection.
func (w *wsConn) Close() error {
	_ = w.writeFrame(0x8, []byte{0x03, 0xe8}) // best effort: the close below follows regardless
	return w.c.Close()
}
