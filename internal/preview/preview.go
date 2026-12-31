// Package preview fetches the picture of a file card's og.image (§4.8.1)
// through internal/safeget, checks its header, decodes it and makes it small
// enough to keep, within limits (docs/DESIGN.md §8.10, §9.5). An error's text is what follows
// "no preview: " and holds nothing from the server but a status number; no
// error holds a URL (§9.6, S-M7). It imports only internal/safeget.
package preview

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/netip"
	"time"

	"golang.org/x/image/webp"

	"github.com/laraande/apron-tui/internal/safeget"
)

// The limits of one preview (docs/DESIGN.md §4.6).
const (
	MaxBytes  = 20 << 20         // the bytes fetched
	MaxPixels = 25_000_000       // the pixels the picture's header states
	Timeout   = 30 * time.Second // the fetch and the decode together
	// AutoBytes is the most bytes fetched of a picture nobody asked for
	// (FetchByItself).
	AutoBytes = 5 << 20
	MaxMemory = 320 << 20 // the bytes a decode may allocate
	// The size a picture is kept at, at most: 40 by 12 cells of up to 20 by
	// 40 pixels.
	MaxWidth  = 800
	MaxHeight = 480
)

// chunk is the most bytes a decoder gets at a time: Go's decoders can't be
// interrupted, so the time and a cancel are looked at between reads.
const chunk = 512

// The errors of Fetch, with those of safeget under this package's name; a
// status is a *safeget.StatusError.
var (
	ErrNotPicture  = errors.New("not a picture I can read")
	ErrNoPreview   = safeget.ErrNoPreview
	ErrNotSecure   = safeget.ErrNotSecure
	ErrRedirect    = safeget.ErrRedirect
	ErrTooLarge    = safeget.ErrTooLarge
	ErrCertificate = safeget.ErrCertificate
	ErrNoAnswer    = safeget.ErrNoAnswer
	// ErrOwnNetwork is FetchByItself's for an address on your own network,
	// which a fetch you ask for contacts.
	ErrOwnNetwork = safeget.ErrOwnNetwork
	// ErrOverBytes is FetchByItself's for a body over its limit of bytes,
	// which a fetch you ask for may take; it is an ErrTooLarge.
	ErrOverBytes error = overBytes{}
)

type overBytes struct{}

func (overBytes) Error() string        { return ErrTooLarge.Error() }
func (overBytes) Is(target error) bool { return target == ErrTooLarge }

// Origins are the addresses a server lists for its media (safeget.Origins).
type Origins = safeget.Origins

// NewOrigins is safeget.NewOrigins.
func NewOrigins(list []string) Origins { return safeget.NewOrigins(list) }

// slot is the right to decode: one picture at a time in the whole program.
var slot = make(chan struct{}, 1)

// format is a kind of picture, told by its first bytes: never by the
// Content-Type or og.image.type.
type format struct {
	magic  string // '?' stands for any byte
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

var formats = []format{
	{"\x89PNG\r\n\x1a\n", png.DecodeConfig, png.Decode},
	{"\xff\xd8\xff", jpeg.DecodeConfig, jpeg.Decode},
	// Of a GIF, the first frame; its pixels are counted by its screen.
	{"GIF87a", gif.DecodeConfig, gif.Decode},
	{"GIF89a", gif.DecodeConfig, gif.Decode},
	{"RIFF????WEBPVP8", webp.DecodeConfig, webp.Decode},
}

// Fetcher fetches pictures. The zero value has the limits above; a test sets
// its fields.
type Fetcher struct {
	RootCAs     *x509.CertPool
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
	// Resolve and Interfaces are safeget.Options', for tests.
	Resolve    func(ctx context.Context, host string) ([]netip.Addr, error)
	Interfaces func() ([]net.Addr, error)

	MaxBytes  int64
	MaxPixels int64
	Timeout   time.Duration
	MaxWidth  int
	MaxHeight int

	now     func() time.Time
	waiting func() // called before the wait for the slot
	formats []format
	// received is set by FetchByItself, on its copy: the fetch is then one
	// nobody asked for.
	received *int64
}

// FetchByItself is Fetch for a picture that nobody asked for (docs/DESIGN.md
// §8.10; slice M4.3a, B10): at most AutoBytes, or MaxBytes where that is
// less, and from no address on your own network but the server's own
// (ErrOwnNetwork; slice M4.3a2).
// received is the bytes of the body that came, also with an error.
func (f *Fetcher) FetchByItself(ctx context.Context, server, url string, list Origins) (small image.Image, size image.Point, received int64, err error) {
	g := *f
	g.MaxBytes = AutoBytes
	if f.MaxBytes > 0 {
		g.MaxBytes = min(f.MaxBytes, AutoBytes)
	}
	g.received = &received
	small, size, err = g.Fetch(ctx, server, url, list)
	return small, size, received, err
}

// Check says whether url may be fetched for the server at the normalized
// address server, which lists list, with no request: nil, ErrNoPreview or
// ErrNotSecure.
func Check(server, url string, list Origins) error { return safeget.Check(server, url, list) }

// Fetch fetches the picture at url, which the server at server, which lists
// list, named, decodes it and makes it small (see shrink): a new *image.RGBA
// of at most MaxWidth by MaxHeight, its bounds starting at (0,0), never
// without a pixel.
// size is that of the picture before, upright. It blocks, waiting too while
// another picture is decoded or made small; neither that wait nor the making
// small counts towards the time. When ctx ends it returns ctx's error, which
// is no failure and has no words.
func (f *Fetcher) Fetch(ctx context.Context, server, url string, list Origins) (small image.Image, size image.Point, err error) {
	if err := ctx.Err(); err != nil {
		return nil, image.Point{}, err
	}
	now := f.now
	if now == nil {
		now = time.Now
	}
	limit := f.Timeout
	if limit == 0 {
		limit = Timeout
	}
	max := f.MaxBytes
	if max == 0 {
		max = MaxBytes
	}
	start := now()
	data, err := safeget.Get(ctx, server, url, list, safeget.Options{
		MaxBytes: max, Timeout: limit, RootCAs: f.RootCAs, DialContext: f.DialContext,
		OwnNetwork: f.received != nil, Received: f.received,
		Resolve: f.Resolve, Interfaces: f.Interfaces,
	})
	if err != nil {
		if f.received != nil && errors.Is(err, safeget.ErrTooLarge) {
			err = ErrOverBytes
		}
		return nil, image.Point{}, err
	}
	left := limit - now().Sub(start)

	if f.waiting != nil {
		f.waiting()
	}
	select {
	case slot <- struct{}{}:
	case <-ctx.Done():
		return nil, image.Point{}, ctx.Err()
	}
	defer func() { <-slot }()
	// A cancel may have come with the slot.
	if err := ctx.Err(); err != nil {
		return nil, image.Point{}, err
	}
	full, err := f.decode(ctx, data, now, now().Add(left))
	if err != nil {
		return nil, image.Point{}, err
	}
	// Still under the slot: at most one decoder's picture is in memory, with
	// the copy of it that shrink makes. A copy kept at its own size
	// (MaxWidth, MaxHeight) outlives the slot.
	m, err := f.shrink(ctx, full)
	if err != nil {
		return nil, image.Point{}, err
	}
	return m, full.Bounds().Size(), nil
}

// errStopped is what a decoder's read gets once it gets no more bytes.
var errStopped = errors.New("stopped")

// reader gives a decoder the picture in small pieces, and none once ctx has
// ended or the deadline has passed.
type reader struct {
	ctx      context.Context
	data     *bytes.Reader
	now      func() time.Time
	deadline time.Time
	stopped  bool // a read was refused with bytes left
}

func (r *reader) Read(p []byte) (int, error) {
	if r.data.Len() == 0 {
		return 0, io.EOF
	}
	if r.stopped || r.ctx.Err() != nil || !r.now().Before(r.deadline) {
		r.stopped = true
		return 0, errStopped
	}
	return r.data.Read(p[:min(len(p), chunk)])
}

// decode checks data's header and decodes it. A decoder that has read
// everything runs on to its end: its picture is returned even when late,
// and ctx's error after a cancel.
func (f *Fetcher) decode(ctx context.Context, data []byte, now func() time.Time, deadline time.Time) (img image.Image, err error) {
	list := f.formats
	if list == nil {
		list = formats
	}
	max := f.MaxPixels
	if max == 0 {
		max = MaxPixels
	}
	var kind *format
	for i := range list {
		if matches(data, list[i].magic) {
			kind = &list[i]
			break
		}
	}
	if kind == nil {
		return nil, ErrNotPicture
	}
	r := &reader{ctx: ctx, now: now, deadline: deadline}
	open := func() io.Reader {
		r.data = bytes.NewReader(data)
		return r
	}
	defer func() {
		if recover() != nil {
			img, err = nil, ErrNotPicture
		}
		if cancelled := ctx.Err(); cancelled != nil {
			img, err = nil, cancelled
		} else if r.stopped {
			img, err = nil, ErrTooLarge
		}
	}()

	// The pixels are those the header states, checked before the decode
	// allocates for them.
	c, err := kind.config(open())
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return nil, ErrNotPicture
	}
	if int64(c.Width) > max/int64(c.Height) || decodeBytes(data, c) > MaxMemory {
		return nil, ErrTooLarge
	}
	img, err = kind.decode(open())
	if err != nil || img == nil || img.Bounds().Empty() {
		return nil, ErrNotPicture
	}
	// A GIF's first frame may sit inside its screen: it alone is the picture.
	if p, ok := img.(*image.Paletted); ok {
		p.Rect = p.Rect.Sub(p.Rect.Min)
	}
	// Only a JPEG is turned.
	if data[0] == 0xff {
		img = upright(img, orientation(data))
	}
	return img, nil
}

func matches(data []byte, magic string) bool {
	if len(data) < len(magic) {
		return false
	}
	for i := range len(magic) {
		if magic[i] != '?' && magic[i] != data[i] {
			return false
		}
	}
	return true
}
