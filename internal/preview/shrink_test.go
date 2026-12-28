package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand/v2"
	"sync/atomic"
	"testing"
)

// flat is a picture of one color and any size that takes no memory; read
// counts the pixels asked for, and after is called on each.
type flat struct {
	w, h  int
	c     color.RGBA64
	read  *int
	after func(read int)
}

func (f flat) Bounds() image.Rectangle { return image.Rect(0, 0, f.w, f.h) }
func (f flat) ColorModel() color.Model { return color.RGBA64Model }
func (f flat) At(x, y int) color.Color { return f.RGBA64At(x, y) }
func (f flat) RGBA64At(int, int) color.RGBA64 {
	if f.read != nil {
		*f.read++
		if f.after != nil {
			f.after(*f.read)
		}
	}
	return f.c
}

func shrunk(t testing.TB, f *Fetcher, img image.Image) *image.RGBA {
	t.Helper()
	m, err := f.shrink(context.Background(), img)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestShrinkSizes(t *testing.T) {
	for _, tc := range []struct{ w, h, wantW, wantH int }{
		{1600, 1200, 640, 480},
		{4000, 100, 800, 20},
		{100, 4000, 12, 480},
		{25_000_000, 1, 800, 1},
		{1, 25_000_000, 1, 480},
		{800, 480, 800, 480},
		{801, 480, 800, 479},
		{32, 32, 32, 32},
	} {
		if w, h := fit(tc.w, tc.h, MaxWidth, MaxHeight); w != tc.wantW || h != tc.wantH {
			t.Errorf("%dx%d: %dx%d, want %dx%d", tc.w, tc.h, w, h, tc.wantW, tc.wantH)
		}
		m := shrunk(t, &Fetcher{}, flat{w: tc.w, h: tc.h, c: color.RGBA64{A: 0xffff}})
		if want := image.Rect(0, 0, tc.wantW, tc.wantH); m.Bounds() != want {
			t.Errorf("%dx%d: bounds %v, want %v", tc.w, tc.h, m.Bounds(), want)
		}
	}
}

// Fetch returns the size before beside the small picture.
func TestFetchGivesTheFirstSize(t *testing.T) {
	for _, size := range []image.Point{{1600, 1200}, {32, 32}} {
		p := serve(t, bodyOf(pngOf(t, gradient(size.X, size.Y))))
		m, got, err := p.f.Fetch(t.Context(), p.server, p.URL+"/a", Origins{})
		if err != nil {
			t.Fatal(err)
		}
		if got != size {
			t.Errorf("first size %v, want %v", got, size)
		}
		w, h := fit(size.X, size.Y, MaxWidth, MaxHeight)
		if m.Bounds() != image.Rect(0, 0, w, h) {
			t.Errorf("bounds %v", m.Bounds())
		}
		if _, ok := m.(*image.RGBA); !ok {
			t.Errorf("%T", m)
		}
	}
}

// Dark lines of one pixel on white fade but stay, and half-transparent ones
// keep their color and alpha.
func TestShrinkFineLines(t *testing.T) {
	const w, h = 3200, 320 // made 800 by 80: 4 by 4 pixels to one
	for name, alpha := range map[string]uint8{"opaque": 255, "half transparent": 128} {
		t.Run(name, func(t *testing.T) {
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			for y := range h {
				for x := range w {
					v := uint8(255)
					if x%40 == 1 {
						v = 0
					}
					img.SetNRGBA(x, y, color.NRGBA{v, v, v, alpha})
				}
			}
			m := shrunk(t, &Fetcher{}, img)
			ground := int(m.RGBAAt(5, 0).R)
			sum := 0
			for x := range 800 {
				c := m.RGBAAt(x, 40)
				if c.A != alpha {
					t.Fatalf("alpha %d at %d, want %d", c.A, x, alpha)
				}
				sum += int(c.R)
				if line := x%10 == 0; line != (int(c.R) < ground) {
					t.Fatalf("column %d: %d, the ground %d", x, c.R, ground)
				}
			}
			// The mean color, premultiplied: 39 of 40 columns are white.
			want := float64(alpha) * 39 / 40
			if got := float64(sum) / 800; got < want-1 || got > want+1 {
				t.Errorf("mean %.1f, want %.1f", got, want)
			}
			if got := color.NRGBAModel.Convert(m.At(5, 0)).(color.NRGBA); got.R != 255 || got.A != alpha {
				t.Errorf("the ground is %v", got)
			}
		})
	}
}

// A clear pixel has no color of its own: it takes none into the mean.
func TestShrinkMeanByAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{G: 255, A: 0})
	m := shrunk(t, &Fetcher{MaxWidth: 1, MaxHeight: 1}, img)
	if got := color.NRGBAModel.Convert(m.At(0, 0)).(color.NRGBA); got != (color.NRGBA{255, 0, 0, 128}) {
		t.Errorf("%v", got)
	}
}

// A picture that is not made small keeps each pixel, its alpha too, and one
// whose decoder's picture panics is no picture there either.
func TestShrinkCopies(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 5))
	img := image.NewRGBA(image.Rect(3, 2, 40, 25))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.IntN(256))
	}
	m := shrunk(t, &Fetcher{}, img)
	if m.Bounds() != image.Rect(0, 0, 37, 23) || !bytes.Equal(m.Pix, img.Pix) {
		t.Errorf("%v: other pixels", m.Bounds())
	}
	clear := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	clear.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 128})
	if got := shrunk(t, &Fetcher{}, clear).RGBAAt(0, 0); got != (color.RGBA{R: 128, A: 128}) {
		t.Errorf("half transparent: %v", got)
	}
	bad := flat{w: 2, h: 2, read: new(int), after: func(int) { panic("bad pixel") }}
	if m, err := (&Fetcher{}).shrink(t.Context(), bad); m != nil || !errors.Is(err, ErrNotPicture) {
		t.Errorf("a panic: %v, %v", m, err)
	}
}

// A JPEG stored on its side comes out upright and small.
func TestShrinkTurned(t *testing.T) {
	stored := image.NewGray(image.Rect(0, 0, 1600, 1000))
	for y := range 1000 {
		for x := range 800 {
			stored.SetGray(x, y, color.Gray{Y: 255}) // the left half is white
		}
	}
	data := withExif(jpegOf(t, stored), tiffOf(binary.BigEndian, 0x0112, 3, 1, 6))
	p := serve(t, bodyOf(data))
	m, size, err := p.f.Fetch(t.Context(), p.server, p.URL+"/a", Origins{})
	if err != nil {
		t.Fatal(err)
	}
	if size != (image.Point{1000, 1600}) || m.Bounds() != image.Rect(0, 0, 300, 480) {
		t.Fatalf("size %v, bounds %v", size, m.Bounds())
	}
	// A quarter turn clockwise: the left half is now on top.
	top, bottom := m.(*image.RGBA).RGBAAt(150, 100).R, m.(*image.RGBA).RGBAAt(150, 380).R
	if top < 250 || bottom > 5 {
		t.Errorf("top %d, bottom %d", top, bottom)
	}
}

// Making the largest picture small takes memory for the small one, not for
// each pixel of the source.
func TestShrinkAllocates(t *testing.T) {
	const side = 5000
	r := image.Rect(0, 0, side, side)
	pal := color.Palette{color.Black, color.White}
	for name, img := range map[string]image.Image{
		"RGBA":     image.NewRGBA(r),
		"RGBA64":   image.NewRGBA64(r),
		"NRGBA":    image.NewNRGBA(r),
		"NRGBA64":  image.NewNRGBA64(r),
		"Gray":     image.NewGray(r),
		"Gray16":   image.NewGray16(r),
		"CMYK":     image.NewCMYK(r),
		"YCbCr":    image.NewYCbCr(r, image.YCbCrSubsampleRatio420),
		"NYCbCrA":  image.NewNYCbCrA(r, image.YCbCrSubsampleRatio420),
		"paletted": image.NewPaletted(r, pal),
		"turned":   upright(image.NewYCbCr(r, image.YCbCrSubsampleRatio444), 6),
	} {
		var err error
		n := allocated(func() { _, err = (&Fetcher{}).shrink(context.Background(), img) })
		if err != nil || n >= 4<<20 {
			t.Errorf("%s: %d bytes allocated, %v", name, n, err)
		}
	}
	small := image.NewPaletted(image.Rect(0, 0, 3, 2), pal)
	small.SetColorIndex(1, 1, 1)
	m := shrunk(t, &Fetcher{}, small)
	if m.Bounds() != small.Bounds() || len(m.Pix) != 4*6 || m.RGBAAt(1, 1).R != 255 || m.RGBAAt(0, 0).R != 0 {
		t.Errorf("%v, %v", m.Bounds(), m.Pix)
	}
}

// Making a picture of 25 million pixels small, a JPEG stored on its side:
// the pass after a decode that the time limit does not count. M7 runs it on
// the Pi (docs/PLAN.md).
func BenchmarkShrink(b *testing.B) {
	img := upright(image.NewYCbCr(image.Rect(0, 0, 5000, 5000), image.YCbCrSubsampleRatio420), 6)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := (&Fetcher{}).shrink(context.Background(), img); err != nil {
			b.Fatal(err)
		}
	}
}

func TestShrinkCancel(t *testing.T) {
	check := func(size image.Point, at int) {
		// Made small, and copied at its own size (M3.12e1).
		for _, f := range []*Fetcher{{}, {MaxWidth: MaxPixels, MaxHeight: MaxPixels}} {
			ctx, cancel := context.WithCancel(t.Context())
			read := 0
			img := flat{w: size.X, h: size.Y, read: &read, after: func(n int) {
				if n == at {
					cancel()
				}
			}}
			m, err := f.shrink(ctx, img)
			if m != nil || !errors.Is(err, context.Canceled) || read-at > 100_000 {
				t.Errorf("%v within %d, cancel at %d: %d read after it, %v", size, f.MaxWidth, at, read-at, err)
			}
			cancel()
		}
	}
	for _, size := range []image.Point{{5000, 5000}, {25_000_000, 1}, {1, 25_000_000}} {
		for _, at := range []int{1, 200_000, 1_000_003} {
			check(size, at)
		}
	}
	// At the last pixel, on a small picture: each one costs a whole pass.
	check(image.Point{1000, 1000}, 1_000_000)
}

// A second picture is not decoded until the first has been made small.
func TestShrinkHoldsTheDecodeTurn(t *testing.T) {
	data := pngOf(t, gradient(4, 4))
	first, second := serve(t, bodyOf(data)), serve(t, bodyOf(data))
	reading, release := make(chan struct{}), make(chan struct{})
	first.f.formats = []format{{formats[0].magic, png.DecodeConfig, func(io.Reader) (image.Image, error) {
		read := 0
		return flat{w: 4, h: 4, read: &read, after: func(n int) {
			if n == 1 {
				close(reading)
				<-release
			}
		}}, nil
	}}}
	var released atomic.Bool
	waiting := make(chan struct{})
	second.f.waiting = func() { close(waiting) }
	second.f.formats = []format{{formats[0].magic, png.DecodeConfig, func(r io.Reader) (image.Image, error) {
		if !released.Load() {
			t.Error("the second decode began before the first was made small")
		}
		return png.Decode(r)
	}}}
	done := make(chan error, 2)
	go func() {
		_, err := first.fetch(t.Context())
		done <- err
	}()
	<-reading
	go func() {
		_, err := second.fetch(t.Context())
		done <- err
	}()
	<-waiting
	if len(slot) != 1 {
		t.Error("the turn is not held while making small")
	}
	released.Store(true)
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// Every size is kept within the limits, and no color of the small picture is
// outside what the source has.
func TestShrinkProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		w, h := 1+r.IntN(90), 1+r.IntN(90)
		maxW, maxH := 1+r.IntN(40), 1+r.IntN(40)
		lo := r.IntN(200)
		hi := lo + r.IntN(256-lo)
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := range img.Pix {
			img.Pix[i] = uint8(lo + r.IntN(hi-lo+1))
		}
		m := shrunk(t, &Fetcher{MaxWidth: maxW, MaxHeight: maxH}, img)
		b := m.Bounds()
		if b.Min != (image.Point{}) || b.Dx() < 1 || b.Dy() < 1 || b.Dx() > maxW || b.Dy() > maxH || b.Dx() > w || b.Dy() > h {
			t.Fatalf("%dx%d in %dx%d: %v", w, h, maxW, maxH, b)
		}
		if (w <= maxW && h <= maxH) && b != img.Bounds() {
			t.Fatalf("%dx%d in %dx%d: changed to %v", w, h, maxW, maxH, b)
		}
		for _, v := range m.Pix {
			if int(v) < lo || int(v) > hi {
				t.Fatalf("%dx%d in %dx%d: %d, outside %d to %d", w, h, maxW, maxH, v, lo, hi)
			}
		}
	}
}
