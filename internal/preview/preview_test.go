package preview

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/riff"
	"golang.org/x/image/webp"
)

// pictures serves body over HTTPS and fetches it.
type pictures struct {
	*httptest.Server
	server string // the Apron address whose origin it is
	f      *Fetcher
}

func serve(t *testing.T, h http.HandlerFunc) pictures {
	t.Helper()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	return pictures{s, "wss" + strings.TrimPrefix(s.URL, "https") + "/ws", &Fetcher{RootCAs: pool}}
}

func bodyOf(data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }
}

func (p pictures) fetch(ctx context.Context) (image.Image, error) {
	m, _, err := p.f.Fetch(ctx, p.server, p.URL+"/s3cr3tpath?key=s3cr3tquery", Origins{})
	return m, err
}

func file(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeAll(data []byte, maxPixels int64) (image.Image, error) {
	f := &Fetcher{MaxPixels: maxPixels}
	return f.decode(context.Background(), data, time.Now, time.Now().Add(time.Hour))
}

func TestFetchPictures(t *testing.T) {
	webpSize := func(data []byte) image.Point {
		c, err := formats[len(formats)-1].config(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return image.Pt(c.Width, c.Height)
	}
	cases := []struct {
		name string
		data []byte
		size image.Point
	}{
		{"PNG", pngOf(t, gradient(30, 20)), image.Pt(30, 20)},
		{"JPEG", jpegOf(t, gradient(30, 20)), image.Pt(30, 20)},
		{"progressive JPEG", progressive(40, 24, 3), image.Pt(40, 24)},
		{"GIF of two frames", gifOf(t, image.Pt(8, 6), image.Rect(0, 0, 8, 6), image.Rect(0, 0, 8, 6)), image.Pt(8, 6)},
		{"GIF with a small first frame", gifOf(t, image.Pt(8, 6), image.Rect(2, 1, 5, 3)), image.Pt(3, 2)},
	}
	for _, name := range []string{"lossy.webp", "lossless.webp", "alpha.webp"} {
		data := file(t, name)
		cases = append(cases, struct {
			name string
			data []byte
			size image.Point
		}{name, data, webpSize(data)})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := serve(t, bodyOf(tc.data)).fetch(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if want := (image.Rectangle{Max: tc.size}); got.Bounds() != want {
				t.Errorf("bounds %v, want %v", got.Bounds(), want)
			}
			if strings.HasPrefix(tc.name, "GIF") {
				r, g, b, _ := got.At(0, 0).RGBA()
				if r != 0xffff || g != 0xffff || b != 0xffff { // color 1: the first frame
					t.Errorf("pixel %v, want the first frame's white", got.At(0, 0))
				}
			}
			if tc.name == "alpha.webp" {
				// Fetch gives an RGBA picture whatever the decoder gave.
				full, err := decodeAll(tc.data, 0)
				if err != nil {
					t.Fatal(err)
				}
				if _, ok := full.(*image.NYCbCrA); !ok {
					t.Errorf("%T has no alpha", full)
				}
			}
		})
	}
}

// B1: og.image may name the shared file itself; Fetch takes only the server
// and og.image's URL (B5: no width or height), so it is fetched as any.
func TestFetchTheSharedFileItself(t *testing.T) {
	p := serve(t, bodyOf(pngOf(t, gradient(4, 3))))
	url := p.URL + "/file.png"
	// The embed's url and og.image.url are this one string.
	if err := Check(p.server, url, Origins{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.f.Fetch(t.Context(), p.server, url, Origins{}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckAndFetchAgree(t *testing.T) {
	for _, tc := range []struct {
		server, url string
		want        error
	}{
		{"wss://chat.example/", "https://other.example/a", ErrNoPreview},
		{"ws://chat.example/", "http://chat.example/a", ErrNotSecure},
	} {
		if got := Check(tc.server, tc.url, Origins{}); !errors.Is(got, tc.want) {
			t.Errorf("Check = %v, want %v", got, tc.want)
		}
		if _, _, err := new(Fetcher).Fetch(t.Context(), tc.server, tc.url, Origins{}); !errors.Is(err, tc.want) {
			t.Errorf("Fetch = %v, want %v", err, tc.want)
		}
	}
}

func TestGzipNotUnpacked(t *testing.T) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write(pngOf(t, gradient(4, 4)))
	z.Close()
	p := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(b.Bytes())
	})
	if _, err := p.fetch(t.Context()); !errors.Is(err, ErrNotPicture) {
		t.Errorf("err %v", err)
	}
}

func TestToldByFirstBytes(t *testing.T) {
	p := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(pngOf(t, gradient(5, 5)))
	})
	if m, err := p.fetch(t.Context()); err != nil || m.Bounds().Dx() != 5 {
		t.Errorf("%v, %v", m, err)
	}
}

func TestNotPictures(t *testing.T) {
	whole := pngOf(t, gradient(40, 40))
	wholeJPEG := jpegOf(t, gradient(40, 40))
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"HTML", []byte("<!DOCTYPE html><p>hello")},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		{"animated WebP", animated()},
		{"cut PNG", whole[:len(whole)/2]},
		{"cut JPEG", wholeJPEG[:len(wholeJPEG)/2]},
		{"cut WebP", file(t, "lossy.webp")[:100]},
		{"a magic alone", []byte("GIF89a")},
		{"a PNG too large to count", pngHeader(0x7fffffff, 0x7fffffff)},
		{"a GIF of 0 by 0", gifHeader(0, 0)},
		{"a GIF of no width", gifHeader(0, 5)},
		{"a WebP canvas too large to count", riffOf(webpCanvas(0, 1<<24, 1<<24))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := serve(t, bodyOf(tc.data)).fetch(t.Context()); !errors.Is(err, ErrNotPicture) {
				t.Errorf("err %v", err)
			}
		})
	}
}

// allocated is the bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestDecompressionBombs(t *testing.T) {
	// Each states 36 million pixels: at one byte each, 36 MB.
	for name, data := range map[string][]byte{
		"PNG":           pngHeader(6000, 6000),
		"JPEG":          jpegHeader(6000, 6000),
		"GIF":           gifHeader(6000, 6000),
		"WebP lossy":    webpLossyHeader(6000, 6000),
		"WebP lossless": webpLosslessHeader(6000, 6000),
		"WebP canvas":   riffOf(webpCanvas(0, 6000, 6000)),
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			n := allocated(func() { _, err = decodeAll(data, 0) })
			if !errors.Is(err, ErrTooLarge) {
				t.Errorf("err %v", err)
			}
			if n > 1<<20 {
				t.Errorf("%d bytes allocated", n)
			}
		})
	}
	// At the limit the check passes: the decode then finds no picture.
	for name, data := range map[string][]byte{"PNG": pngHeader(5000, 5000), "GIF": gifHeader(5000, 5000)} {
		if _, err := decodeAll(data, 0); !errors.Is(err, ErrNotPicture) {
			t.Errorf("%s at the limit: %v", name, err)
		}
	}
	m := pngOf(t, gradient(10, 10))
	if _, err := decodeAll(m, 100); err != nil {
		t.Errorf("exactly the limit: %v", err)
	}
	if _, err := decodeAll(m, 99); !errors.Is(err, ErrTooLarge) {
		t.Errorf("one over: %v", err)
	}
}

// A picture within the pixel limit whose decode would take too much memory
// is refused before it: a small file can state one.
func TestDecodeMemoryLimit(t *testing.T) {
	cmyk := []byte{0x11, 0x11, 0x11, 0x11}
	short := func(b []byte) []byte { return b[:min(len(b), 700)] } // no whole scan
	// Go skips the ff 00 and the two bytes after it. A reader that takes them
	// for a segment of 8 bytes lands inside the next one, on a small gray frame.
	hidden := append([]byte{
		0xff, 0xd8, 0xff, 0x00, 0, 8, 0xff, 0xe1, 0, 17, 0, 0,
		0xff, 0xc0, 0, 11, 8, 0, 8, 0, 8, 1, 1, 0x11, 0,
	}, progressiveOf(5000, 5000, 1, cmyk...)[2:]...)
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"progressive, four components":  {short(progressiveOf(5000, 5000, 1, cmyk...)), ErrTooLarge},
		"progressive 4:4:4":             {short(progressiveOf(5000, 5000, 1, 0x11, 0x11, 0x11)), ErrTooLarge},
		"a frame hidden from the check": {short(hidden), ErrTooLarge},
		"PNG, 16 bits, interlaced":      {pngHeaderOf(5000, 5000, 16, 1), ErrTooLarge},
		"PNG, 16 bits":                  {pngHeaderOf(5000, 5000, 16, 0), ErrTooLarge},
		"PNG, its header not first":     {late(blankPNG(5000, 5000, 16, 1)), ErrTooLarge},
		// As 16 bits alone, this one would pass.
		"PNG, 8 bits, its header not first": {late(pngHeader(4000, 4000)), ErrTooLarge},
		"PNG, one row":                      {pngHeader(25_000_000, 1), ErrTooLarge},
		"PNG, one row, 16 bits":             {pngHeaderOf(25_000_000, 1, 16, 0), ErrTooLarge},
		"PNG, one row, interlaced":          {pngHeaderOf(25_000_000, 1, 8, 1), ErrTooLarge},
		"WebP, lossless":                    {webpLosslessHeader(5000, 5000), ErrTooLarge},
		"WebP, a lossless alpha":            {riffOf(webpCanvas(1<<4, 4000, 4000), chunkOf("ALPH", 1)), ErrTooLarge},
		"WebP, stating 1 GB":                {statedWebP("VP8 ", 100, 80, 1<<30), ErrTooLarge},
		"PNG, interlaced":                   {pngHeaderOf(5000, 5000, 8, 1), ErrNotPicture},
		"a common progressive photo":        {short(progressiveOf(6000, 4000, 1, 0x22, 0x11, 0x11))[:300], ErrNotPicture},
		"progressive, gray, at the limit":   {progressive(5000, 5000, 1)[:300], ErrNotPicture},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			n := allocated(func() { _, err = decodeAll(tc.data, 0) })
			if !errors.Is(err, tc.want) {
				t.Errorf("err %v, want %v", err, tc.want)
			}
			if errors.Is(tc.want, ErrTooLarge) && n > 1<<20 {
				t.Errorf("%d bytes allocated", n)
			}
		})
	}
}

// sizeOf is what data's header states.
func sizeOf(tb testing.TB, data []byte) image.Config {
	tb.Helper()
	for _, f := range formats {
		if matches(data, f.magic) {
			c, err := f.config(bytes.NewReader(data))
			if err != nil {
				tb.Fatal(err)
			}
			return c
		}
	}
	tb.Fatal("no picture")
	return image.Config{}
}

// What the check counts is no less than what the decode allocates. Each
// picture takes far more than decoderBytes, so a count that leaves out what
// its format costs fails here.
func TestDecodeMemoryCounted(t *testing.T) {
	const w, h = 1500, 1201 // no whole number of blocks
	const row = 1_000_000
	for name, tc := range map[string]struct {
		data func(testing.TB) []byte
		fail bool // no picture, a WebP: the memory is taken before that shows
	}{
		"JPEG":                         {data: func(tb testing.TB) []byte { return jpegOf(tb, gradient(w, h)) }},
		"progressive, gray":            {data: made(progressive(w, h, 2))},
		"progressive 4:4:4":            {data: made(progressiveOf(w, h, 2, 0x11, 0x11, 0x11))},
		"progressive 4:2:0":            {data: made(progressiveOf(w, h, 2, 0x22, 0x11, 0x11))},
		"progressive, chroma sampled":  {data: made(progressiveOf(w, h, 2, 0x41, 0x11, 0x21))},
		"progressive, four components": {data: made(progressiveOf(w, h, 2, 0x11, 0x11, 0x11, 0x11))},
		"progressive CMYK 4:2:0":       {data: made(progressiveOf(w, h, 2, 0x22, 0x11, 0x11, 0x22))},
		"PNG":                          {data: func(tb testing.TB) []byte { return pngOf(tb, gradient(w, h)) }},
		"PNG, 16 bits":                 {data: made(blankPNG(w, h, 16, 0))},
		"PNG, interlaced":              {data: made(blankPNG(w, h, 8, 1))},
		"PNG, 16 bits, interlaced":     {data: made(blankPNG(w, h, 16, 1))},
		"PNG, its header not first":    {data: made(late(blankPNG(w, h, 16, 1)))},
		"PNG, one row":                 {data: made(blankPNG(row, 1, 8, 0))},
		"PNG, one row, 16 bits":        {data: made(blankPNG(row, 1, 16, 0))},
		"PNG, one row, interlaced":     {data: made(blankPNG(row, 1, 8, 1))},
		"PNG, one row, both":           {data: made(blankPNG(row, 1, 16, 1))},
		"PNG, one column, interlaced":  {data: made(blankPNG(1, row, 8, 1))},
		"GIF":                          {data: func(tb testing.TB) []byte { return gifOf(tb, image.Pt(2*w, 2*h), image.Rect(0, 0, 2*w, 2*h)) }},
		"GIF, interlaced":              {data: func(tb testing.TB) []byte { return interlacedGIF(tb, 2*w, 2*h) }},
		"WebP lossy":                   {data: made(riffOf(lossyFrame(w, h)))},
		"WebP lossless":                {data: made(losslessWebP(w, h, false))},
		"WebP lossless, full tables":   {data: made(losslessWebP(w, h, true))},
		"WebP with alpha":              {data: made(alphaWebP(w, h, false))},
		"WebP with alpha, full tables": {data: made(alphaWebP(w, h, true))},
		"WebP stating 128 MiB":         {data: made(overstated(w, h)), fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			data := tc.data(t)
			c := sizeOf(t, data)
			var err error
			n := int64(allocated(func() {
				if tc.fail { // over the limit: the decoder alone
					_, err = webp.Decode(bytes.NewReader(data))
				} else {
					_, err = decodeAll(data, 0)
				}
			}))
			if tc.fail != (err != nil) {
				t.Fatalf("err %v", err)
			}
			if n <= decoderBytes {
				t.Errorf("%d bytes allocated: too small a picture to test the count", n)
			}
			counted := decodeBytes(data, c)
			t.Logf("%d bytes allocated, %d counted", n, counted)
			if n > counted {
				t.Errorf("%d bytes allocated, %d counted", n, counted)
			}
		})
	}
}

func made(data []byte) func(testing.TB) []byte { return func(testing.TB) []byte { return data } }

// The largest square picture that each kind may be: the numbers of
// docs/DESIGN.md §4.6. The PNG's say too that twice what it uses is counted,
// for the tables its file can have made again and again.
func TestLargestPictures(t *testing.T) {
	jpegOf := func(marker byte, sampling ...byte) func(uint16) []byte {
		return func(side uint16) []byte {
			b := []byte{0xff, 0xd8, 0xff, marker, 0, byte(8 + 3*len(sampling)), 8}
			b = binary.BigEndian.AppendUint16(b, side)
			b = binary.BigEndian.AppendUint16(b, side)
			b = append(b, byte(len(sampling)))
			for i, hv := range sampling {
				b = append(b, byte(i+1), hv, 0)
			}
			return append(b, 0xff, 0xda, 0, 2)
		}
	}
	pngOf := func(depth, interlace byte) func(uint16) []byte {
		return func(side uint16) []byte { return pngHeaderOf(uint32(side), uint32(side), depth, interlace) }
	}
	// A file near MaxBytes, in the array of 32 MiB that the fetch leaves it in.
	big := func(f func(uint16) []byte) func(uint16) []byte {
		array := make([]byte, 32<<20)
		return func(side uint16) []byte { return array[:copy(array, f(side))] }
	}
	webpOf := func(chunk string, stated uint32) func(uint16) []byte {
		return func(side uint16) []byte { return statedWebP(chunk, side, side, stated) }
	}
	const all = 5000 // MaxPixels
	for name, tc := range map[string]struct {
		header func(uint16) []byte
		side   uint16
	}{
		"JPEG 4:4:4":                          {jpegOf(0xc0, 0x11, 0x11, 0x11), all},
		"JPEG, CMYK":                          {jpegOf(0xc0, 0x11, 0x11, 0x11, 0x11), all},
		"progressive, gray":                   {jpegOf(0xc2, 0x11), all},
		"progressive 4:2:0":                   {jpegOf(0xc2, 0x22, 0x11, 0x11), all},
		"progressive 4:2:2":                   {jpegOf(0xc2, 0x21, 0x11, 0x11), 4714},       // 22.2 million
		"progressive 4:4:4":                   {jpegOf(0xc2, 0x11, 0x11, 0x11), 4192},       // 17.6
		"progressive CMYK, two of them small": {jpegOf(0xc2, 0x22, 0x11, 0x11, 0x22), 4304}, // 18.5
		"progressive CMYK":                    {jpegOf(0xc2, 0x11, 0x11, 0x11, 0x11), 3728}, // 13.9
		"PNG":                                 {pngOf(8, 0), all},
		"PNG, interlaced":                     {pngOf(8, 1), all},
		"PNG, interlaced, 20 MiB":             {big(pngOf(8, 1)), all},
		"PNG, 16 bits, 20 MiB":                {big(pngOf(16, 0)), 4332}, // 18.8

		"PNG, 16 bits, interlaced, 20 MiB": {big(pngOf(16, 1)), 3537}, // 12.5

		"PNG, 16 bits":                  {pngOf(16, 0), 4567}, // 20.9
		"PNG, 16 bits, interlaced":      {pngOf(16, 1), 3729}, // 13.9
		"GIF":                           {func(side uint16) []byte { return gifHeader(side, side) }, all},
		"WebP lossy, 20 MiB":            {webpOf("VP8 ", 20<<20), all},
		"WebP lossless, a small file":   {webpOf("VP8L", 0), 4137},      // 17.1
		"WebP lossless, 20 MiB":         {webpOf("VP8L", 20<<20), 3743}, // 14.0
		"WebP with alpha, a small file": {webpOf("ALPH", 0), 3530},      // 12.5
		"WebP with alpha, 20 MiB":       {webpOf("ALPH", 20<<20), 3194}, // 10.2
	} {
		t.Run(name, func(t *testing.T) {
			counted := func(side uint16) int64 {
				return decodeBytes(tc.header(side), image.Config{Width: int(side), Height: int(side)})
			}
			if n := counted(tc.side); n > MaxMemory {
				t.Errorf("%d a side: %d bytes counted, over the limit", tc.side, n)
			}
			if n := counted(tc.side + 1); tc.side != all && n <= MaxMemory {
				t.Errorf("%d a side: %d bytes counted, within the limit", tc.side+1, n)
			}
		})
	}
}

// An 8-bit PNG of 25 million pixels is refused only when very wide, and how
// wide depends on its file: docs/DESIGN.md §4.6.
func TestWidePNGs(t *testing.T) {
	const small, big = 1 << 10, 32 << 20 // the arrays that hold a file, big from 16 MiB on
	for _, tc := range []struct {
		width, height uint32
		interlace     byte
		array         int
		ok            bool
	}{
		{8_333_333, 3, 0, small, true},
		{8_333_333, 3, 0, big, false},
		{6_250_000, 4, 0, big, true},
		{2_083_333, 12, 1, small, true},
		{2_272_727, 11, 1, small, false},
		{25_000, 1000, 1, big, true},
		{26_000, 961, 1, big, true},
		{40_000, 625, 1, big, false},
		{50_000, 500, 1, big, false},
	} {
		data := append(make([]byte, 0, tc.array), pngHeaderOf(tc.width, tc.height, 8, tc.interlace)...)
		n := decodeBytes(data, image.Config{Width: int(tc.width), Height: int(tc.height)})
		if (n <= MaxMemory) != tc.ok {
			t.Errorf("%d by %d, interlace %d, array %d: %d bytes counted", tc.width, tc.height, tc.interlace, tc.array, n)
		}
	}
}

// The part of a WebP that sets its count is the one the decoder reaches.
func TestWebPPart(t *testing.T) {
	lossy := lossyFrame(20, 20)
	letters := chunkOf("VP8 ", append(slices.Clip(lossy[8:]), "ALPHVP8L"...)...)
	canvas := webpCanvas(1<<4, 20, 20)
	alpha, lossless := chunkOf("ALPH", 0, 1, 2), chunkOf("VP8L", 1, 2, 3)
	odd, even := chunkOf("ICCP", 1, 2, 3), chunkOf("abcd", 1, 2)
	lying := chunkOf("abcd", 1, 2)
	lying[4] = 200
	huge := chunkOf("abcd", 1, 2)
	copy(huge[4:], "\xff\xff\xff\xff")
	cutLossy := chunkOf("VP8 ", lossy[8:]...)
	cutLossy = cutLossy[:len(cutLossy)-1]
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"lossy":                         {riffOf(lossy), "VP8 "},
		"the letters in the lossy data": {riffOf(letters), "VP8 "},
		"the letters in a comment":      {riffOf(canvas, chunkOf("XMP ", []byte("ALPHVP8L")...), lossy), "VP8 "},
		"alpha after the picture":       {riffOf(lossy, alpha), "VP8 "},
		"alpha":                         {riffOf(canvas, alpha, lossy), "ALPH"},
		"lossless":                      {riffOf(lossless), "VP8L"},
		"alpha after others":            {riffOf(canvas, odd, even, alpha, lossy), "ALPH"},
		"lossless after others":         {riffOf(canvas, even, odd, chunkOf("abcd"), lossless), "VP8L"},
		"lossy after others":            {riffOf(canvas, odd, even, lossy), "VP8 "},
		"a lying length":                {riffOf(canvas, lying, lossy), ""},
		"the largest length":            {riffOf(canvas, huge, lossy), ""},
		"a cut header":                  {riffOf(canvas, lossy[:7]), ""},
		"a cut picture":                 {riffOf(cutLossy), ""},
		"no padding at the end":         {riffOf(chunkOf("VP8L", 1, 2, 3)[:11]), "VP8L"},
		"nothing":                       {riffOf(), ""},
	} {
		if got := webpPart(tc.data); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	count := func(b []byte) int64 { return decodeBytes(b, image.Config{Width: 5000, Height: 5000}) }
	if n := count(riffOf(letters)); n > MaxMemory {
		t.Errorf("a lossy one with the letters in it: %d bytes counted", n)
	}
	if n, most := count(riffOf(canvas, lying, lossy)), count(riffOf(canvas, even, alpha, lossy)); n < most-100 {
		t.Errorf("one that can't be followed: %d bytes counted, %d with alpha", n, most)
	}
}

// blocked is a PNG format whose decode waits on release, after sending on
// started, and then ends as end says.
func blocked(started chan<- struct{}, release <-chan struct{}, end func() (image.Image, error)) []format {
	return []format{{formats[0].magic, png.DecodeConfig, func(io.Reader) (image.Image, error) {
		started <- struct{}{}
		<-release
		return end()
	}}}
}

func TestOneDecodeAtATime(t *testing.T) {
	data := pngOf(t, gradient(4, 4))
	for name, tc := range map[string]struct {
		end    func() (image.Image, error)
		cancel bool
		want   error
	}{
		"ends":      {end: func() (image.Image, error) { return gradient(1, 1), nil }},
		"fails":     {end: func() (image.Image, error) { return nil, errors.New("x") }, want: ErrNotPicture},
		"panics":    {end: func() (image.Image, error) { panic("x") }, want: ErrNotPicture},
		"cancelled": {end: func() (image.Image, error) { return gradient(1, 1), nil }, cancel: true, want: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			first, second := serve(t, bodyOf(data)), serve(t, bodyOf(data))
			started, release := make(chan struct{}), make(chan struct{})
			first.f.formats = blocked(started, release, tc.end)
			var firstOver atomic.Bool
			waiting := make(chan struct{})
			second.f.waiting = func() { close(waiting) }
			second.f.formats = []format{{formats[0].magic, png.DecodeConfig, func(r io.Reader) (image.Image, error) {
				if !firstOver.Load() {
					t.Error("the second decode began before the first ended")
				}
				return png.Decode(r)
			}}}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 2)
			go func() {
				_, err := first.fetch(ctx)
				done <- err
			}()
			<-started
			go func() {
				_, err := second.fetch(t.Context())
				done <- err
			}()
			<-waiting
			time.Sleep(20 * time.Millisecond) // let the second reach the slot
			if tc.cancel {
				cancel()
			}
			firstOver.Store(true)
			close(release)
			got := []error{<-done, <-done}
			// Either may report first.
			if !(errors.Is(got[0], tc.want) && errors.Is(got[1], nil)) && !(errors.Is(got[0], nil) && errors.Is(got[1], tc.want)) {
				t.Errorf("errors %v, want %v and nil", got, tc.want)
			}
		})
	}
}

func TestCancelWhileWaiting(t *testing.T) {
	p := serve(t, bodyOf(pngOf(t, gradient(4, 4))))
	var decodes atomic.Int32
	p.f.formats = []format{{formats[0].magic, func(r io.Reader) (image.Config, error) {
		decodes.Add(1)
		return png.DecodeConfig(r)
	}, png.Decode}}

	t.Run("returns at once", func(t *testing.T) {
		slot <- struct{}{}
		defer func() { <-slot }()
		ctx, cancel := context.WithCancel(t.Context())
		p.f.waiting = cancel
		if _, err := p.fetch(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("err %v", err)
		}
	})
	t.Run("the slot comes free at the same moment", func(t *testing.T) {
		for range 40 {
			slot <- struct{}{}
			ctx, cancel := context.WithCancel(t.Context())
			p.f.waiting = func() {
				cancel()
				<-slot
			}
			if _, err := p.fetch(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("err %v", err)
			}
			if len(slot) != 0 {
				t.Fatal("the slot was kept")
			}
		}
	})
	if n := decodes.Load(); n != 0 {
		t.Errorf("%d header checks", n)
	}
}

func TestCancelledCallMakesNoRequest(t *testing.T) {
	var requests atomic.Int32
	p := serve(t, func(http.ResponseWriter, *http.Request) { requests.Add(1) })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.fetch(ctx); !errors.Is(err, context.Canceled) || requests.Load() != 0 {
		t.Errorf("err %v, %d requests", err, requests.Load())
	}
}

// clock is a time a test moves.
type clock struct{ add atomic.Int64 }

var start = time.Unix(1_000_000, 0)

func (c *clock) now() time.Time { return start.Add(time.Duration(c.add.Load())) }
func (c *clock) pass()          { c.add.Add(int64(time.Hour)) }

func TestWaitingTakesNoTime(t *testing.T) {
	p := serve(t, bodyOf(pngOf(t, gradient(4, 4))))
	var c clock
	p.f.now = c.now
	slot <- struct{}{}
	p.f.waiting = func() {
		c.pass()
		<-slot
	}
	if _, err := p.fetch(t.Context()); err != nil {
		t.Errorf("err %v", err)
	}
}

// watched records what a decoder is given, and calls after on each read.
type watched struct {
	r     io.Reader
	sizes *[]int
	after func(reads int)
}

func (w watched) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if n > 0 {
		*w.sizes = append(*w.sizes, n)
		w.after(len(*w.sizes))
	}
	return n, err
}

func TestReadsAreSmallAndStop(t *testing.T) {
	data := progressive(512, 512, 200) // 200 passes, about 100 KiB
	for name, tc := range map[string]struct {
		stop func(*clock, context.CancelFunc)
		want error
	}{
		"time up": {func(c *clock, _ context.CancelFunc) { c.pass() }, ErrTooLarge},
		"cancel":  {func(_ *clock, cancel context.CancelFunc) { cancel() }, context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			var c clock
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var sizes []int
			f := &Fetcher{formats: []format{{formats[1].magic, jpeg.DecodeConfig, func(r io.Reader) (image.Image, error) {
				return jpeg.Decode(watched{r, &sizes, func(n int) {
					if n == 20 {
						tc.stop(&c, cancel)
					}
				}})
			}}}}
			if _, err := f.decode(ctx, data, c.now, c.now().Add(time.Second)); !errors.Is(err, tc.want) {
				t.Errorf("err %v, want %v", err, tc.want)
			}
			if len(sizes) != 20 {
				t.Errorf("%d reads with bytes, want none after the 20th", len(sizes))
			}
			for _, n := range sizes {
				if n > chunk {
					t.Errorf("a read of %d bytes", n)
				}
			}
		})
	}
	// The same file is read whole when nothing stops it.
	if _, err := decodeAll(data, 0); err != nil {
		t.Error(err)
	}
}

func TestStopWithNothingLeftToRead(t *testing.T) {
	data := file(t, "lossy.webp")
	webpFormat := formats[len(formats)-1]
	for name, tc := range map[string]struct {
		stop func(*clock, context.CancelFunc)
		want error
	}{
		"time up": {func(c *clock, _ context.CancelFunc) { c.pass() }, nil},
		"cancel":  {func(_ *clock, cancel context.CancelFunc) { cancel() }, context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			var c clock
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			slow := webpFormat
			slow.decode = func(r io.Reader) (image.Image, error) {
				m, err := webpFormat.decode(r)
				tc.stop(&c, cancel)
				return m, err
			}
			f := &Fetcher{formats: []format{slow}}
			m, err := f.decode(ctx, data, c.now, c.now().Add(time.Second))
			if !errors.Is(err, tc.want) || (m == nil) != (tc.want != nil) {
				t.Errorf("picture %v, err %v, want %v", m != nil, err, tc.want)
			}
		})
	}
}

func TestPanicIsNotAPicture(t *testing.T) {
	p := serve(t, bodyOf(pngOf(t, gradient(4, 4))))
	for _, f := range []format{
		{formats[0].magic, func(io.Reader) (image.Config, error) { panic("x") }, png.Decode},
		{formats[0].magic, png.DecodeConfig, func(io.Reader) (image.Image, error) { panic("x") }},
		// A picture whose pixels are not all there: making it small reads them.
		{formats[0].magic, png.DecodeConfig, func(io.Reader) (image.Image, error) {
			return &image.Gray{Rect: image.Rect(0, 0, 4, 4), Stride: 4, Pix: make([]uint8, 8)}, nil
		}},
	} {
		p.f.formats = []format{f}
		if _, err := p.fetch(t.Context()); !errors.Is(err, ErrNotPicture) {
			t.Errorf("err %v", err)
		}
		if len(slot) != 0 {
			t.Fatal("the slot was kept")
		}
	}
}

// The corners of the stored picture, a b over c d, as each orientation shows
// them.
func TestExifOrientation(t *testing.T) {
	const a, b, c, d = 0, 80, 160, 240
	stored := image.NewGray(image.Rect(0, 0, 32, 16))
	for y := range 16 {
		for x := range 32 {
			stored.SetGray(x, y, color.Gray{Y: [4]uint8{a, b, c, d}[y/8*2+x/16]})
		}
	}
	plain := jpegOf(t, stored)
	corners := [9][4]int{ // top left, top right, bottom left, bottom right
		1: {a, b, c, d}, 2: {b, a, d, c}, 3: {d, c, b, a}, 4: {c, d, a, b},
		5: {a, c, b, d}, 6: {c, a, d, b}, 7: {d, b, c, a}, 8: {b, d, a, c},
	}
	check := func(t *testing.T, data []byte, o int) {
		t.Helper()
		m, err := decodeAll(data, 0)
		if err != nil {
			t.Fatal(err)
		}
		size := image.Pt(32, 16)
		if o >= 5 {
			size = image.Pt(16, 32)
		}
		if m.Bounds() != (image.Rectangle{Max: size}) {
			t.Fatalf("bounds %v, want %v", m.Bounds(), size)
		}
		right, bottom := size.X-1, size.Y-1
		for i, p := range []image.Point{{0, 0}, {right, 0}, {0, bottom}, {right, bottom}} {
			want := corners[o][i]
			for _, got := range []color.Color{m.At(p.X, p.Y), m.(image.RGBA64Image).RGBA64At(p.X, p.Y)} {
				y := int(color.GrayModel.Convert(got).(color.Gray).Y)
				if y < want-4 || y > want+4 {
					t.Errorf("corner %d is %d, want %d", i, y, want)
				}
			}
		}
	}
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		for o := 1; o <= 8; o++ {
			t.Run(fmt.Sprintf("%v %d", order, o), func(t *testing.T) {
				check(t, withExif(plain, tiffOf(order, 0x0112, 3, 1, uint16(o))), o)
			})
		}
	}
	six := tiffOf(binary.BigEndian, 0x0112, 3, 1, 6)
	selfDir := append([]byte(nil), six...)
	binary.BigEndian.PutUint32(selfDir[4:], 0) // the directory is the header
	farDir := append([]byte(nil), six...)
	binary.BigEndian.PutUint32(farDir[4:], 0xffffffff)
	for name, data := range map[string][]byte{
		"none":              plain,
		"0":                 withExif(plain, tiffOf(binary.BigEndian, 0x0112, 3, 1, 0)),
		"9":                 withExif(plain, tiffOf(binary.BigEndian, 0x0112, 3, 1, 9)),
		"another type":      withExif(plain, tiffOf(binary.BigEndian, 0x0112, 4, 1, 6)),
		"two values":        withExif(plain, tiffOf(binary.BigEndian, 0x0112, 3, 2, 6)),
		"another tag":       withExif(plain, tiffOf(binary.BigEndian, 0x0100, 3, 1, 6)),
		"cut":               withExif(plain, six[:14]),
		"a header cut":      withExif(plain, six[:5]),
		"no byte order":     withExif(plain, append([]byte("XX"), six[2:]...)),
		"a looping offset":  withExif(plain, selfDir),
		"an offset outside": withExif(plain, farDir),
	} {
		t.Run(name, func(t *testing.T) { check(t, data, 1) })
	}
	// A fill byte before the segment changes nothing.
	filled := withExif(plain, six)
	check(t, append([]byte{0xff, 0xd8, 0xff}, filled[2:]...), 6)
	// Nor do stray bytes between two segments, which Go's decoder skips.
	for _, stray := range [][]byte{{0}, {1, 2, 3}, {0xff, 0}, {0xff, 0, 5}, {0xff, 0xd3}, {0xff, 0xff, 0xd3}} {
		check(t, slices.Concat(filled[:2], comment, stray, filled[2:]), 6)
	}
}

// A stray byte before the frame does not change what a JPEG counts as.
func TestStrayBytesCountedAlike(t *testing.T) {
	plain := progressiveOf(5000, 4000, 1, 0x22, 0x11, 0x11)
	c := sizeOf(t, plain)
	want := decodeBytes(plain, c)
	for _, stray := range [][]byte{{0}, {0xff, 0}, {0xff, 0xd0}, {0xff}} {
		data := slices.Concat(plain[:2], comment, stray, plain[2:])
		if got := decodeBytes(data, sizeOf(t, data)); got != want || want > MaxMemory {
			t.Errorf("%x: %d bytes counted, want %d", stray, got, want)
		}
	}
}

func TestOtherFormatsNotTurned(t *testing.T) {
	data := pngOf(t, gradient(8, 4))
	m, err := decodeAll(data, 0)
	if err != nil || m.Bounds().Dx() != 8 {
		t.Errorf("%v %v", m, err)
	}
}

func TestTurningMakesNoCopy(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1000, 800))
	var m image.Image
	if n := allocated(func() {
		m = upright(src, 6)
		r := m.(image.RGBA64Image)
		for y := range m.Bounds().Dy() {
			for x := range m.Bounds().Dx() {
				r.RGBA64At(x, y)
			}
		}
	}); n > 4096 {
		t.Errorf("%d bytes allocated", n)
	}
	if m.At(-1, 0) != (color.RGBA{}) || m.(image.RGBA64Image).RGBA64At(800, 0) != (color.RGBA64{}) {
		t.Error("a pixel outside is not empty")
	}
}

func FuzzDecode(f *testing.F) {
	for _, data := range [][]byte{
		pngOf(f, gradient(8, 8)), jpegOf(f, gradient(8, 8)), progressive(16, 16, 2),
		progressiveOf(16, 16, 2, 0x22, 0x11, 0x11), progressiveOf(16, 16, 1, 0x11, 0x11, 0x11, 0x11),
		gifOf(f, image.Pt(8, 8), image.Rect(1, 1, 4, 4)),
		withExif(jpegOf(f, gradient(8, 4)), tiffOf(binary.LittleEndian, 0x0112, 3, 1, 6)),
		animated(), pngHeader(6000, 6000), webpLosslessHeader(20, 20), webpLossyHeader(20, 20),
		blankPNG(9, 7, 16, 1), late(blankPNG(9, 7, 16, 1)), losslessWebP(20, 20, false), alphaWebP(20, 20, false), riffOf(lossyFrame(20, 20)),
	} {
		f.Add(data)
	}
	for _, name := range []string{"lossy.webp", "lossless.webp", "alpha.webp"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		const max = 1 << 16
		m, err := decodeAll(data, max)
		if err != nil {
			if !errors.Is(err, ErrNotPicture) && !errors.Is(err, ErrTooLarge) {
				t.Fatalf("err %v", err)
			}
			return
		}
		b := m.Bounds()
		if b.Min != (image.Point{}) || b.Empty() || int64(b.Dx())*int64(b.Dy()) > max {
			t.Fatalf("bounds %v", b)
		}
		m.At(b.Max.X-1, b.Max.Y-1)
		// Every pixel is read, with no panic to recover from.
		if _, err := (&Fetcher{}).shrink(context.Background(), m); err != nil {
			t.Fatalf("made small: %v", err)
		}
	})
}

// Whichever part of a WebP the decoder reaches first, by its own reader of
// chunks, webpPart names it, or none: then it counts as the costliest.
func FuzzWebPPart(f *testing.F) {
	canvas, alpha := webpCanvas(1<<4, 4, 4), chunkOf("ALPH", 0, 1, 2)
	f.Add(riffOf(canvas, chunkOf("ICCP", 1, 2, 3), alpha, lossyFrame(4, 4)))
	f.Add(riffOf(chunkOf("abcd"), chunkOf("VP8L", 1, 2, 3)))
	f.Add(riffOf(lossyFrame(4, 4), alpha))
	f.Add(overstated(4, 4))
	f.Fuzz(func(t *testing.T, data []byte) {
		if !matches(data, "RIFF????WEBP") {
			return
		}
		_, chunks, err := riff.NewReader(bytes.NewReader(data))
		if err != nil {
			return
		}
		for {
			id, _, body, err := chunks.Next()
			if err != nil {
				return
			}
			switch part := string(id[:]); part {
			case "ALPH", "VP8L", "VP8 ":
				got := webpPart(data)
				if got != part && got != "" {
					t.Fatalf("%q, the decoder reaches %q", got, part)
				}
				return
			case "VP8X": // read, and not only skipped, by the decoder
				_, _ = io.ReadFull(body, make([]byte, 10))
			}
		}
	})
}

// comment is an empty comment segment of a JPEG.
var comment = []byte{0xff, 0xfe, 0, 2}

func FuzzOrientation(f *testing.F) {
	plain := progressive(8, 8, 1)
	f.Add(plain)
	f.Add(withExif(plain, tiffOf(binary.BigEndian, 0x0112, 3, 1, 6)))
	f.Add(withExif(plain, tiffOf(binary.LittleEndian, 0x0112, 3, 1, 3)))
	f.Add(slices.Concat(plain[:2], comment, []byte{0, 0xff, 0, 0xff, 0xd1, 0xff}, plain[2:]))
	f.Fuzz(func(t *testing.T, data []byte) {
		if o := orientation(data); o < 1 || o > 8 {
			t.Fatalf("orientation %d", o)
		}
		// The frame that Go's decoder sees is the one that is counted.
		c, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return
		}
		for marker, body := range segments(data) {
			if marker >= 0xc0 && marker <= 0xc2 {
				if len(body) < 9 || int(binary.BigEndian.Uint16(body[1:])) != c.Height || int(binary.BigEndian.Uint16(body[3:])) != c.Width {
					t.Fatalf("frame %x, Go's is %d by %d", body, c.Width, c.Height)
				}
				return
			}
		}
		t.Fatal("no frame, and Go sees one")
	})
}

// B5: the time and memory of large pictures: for each format an ordinary one,
// and the costliest that MaxMemory lets each kind be. It needs no file.
func BenchmarkDecode(b *testing.B) {
	const w, h = 6000, 4000
	for _, bc := range []struct {
		name string
		data func() []byte
	}{
		{"jpeg", func() []byte { return jpegOf(b, gradient(w, h)) }},
		{"jpeg progressive", func() []byte { return progressiveOf(w, h, 10, 0x22, 0x11, 0x11) }},
		{"jpeg costliest", func() []byte { return progressiveOf(4192, 4192, 10, 0x11, 0x11, 0x11) }},
		{"jpeg costliest CMYK", func() []byte { return progressiveOf(3728, 3728, 10, 0x11, 0x11, 0x11, 0x11) }},
		{"png", func() []byte { return pngOf(b, gradient(w, h)) }},
		{"png costliest", func() []byte { return blankPNG(3725, 3725, 16, 1) }},
		{"png costliest not interlaced", func() []byte { return blankPNG(4560, 4560, 16, 0) }},
		{"gif", func() []byte { return gifOf(b, image.Pt(w, h), image.Rect(0, 0, w, h)) }},
		{"gif costliest", func() []byte { return interlacedGIF(b, 5000, 5000) }},
		{"webp lossy", func() []byte { return riffOf(lossyFrame(w, h)) }},
		{"webp lossless", func() []byte { return losslessWebP(4000, 3000, false) }},
		{"webp costliest", func() []byte { return losslessWebP(4100, 4100, true) }},
		{"webp costliest alpha", func() []byte { return alphaWebP(3500, 3500, true) }},
	} {
		b.Run(bc.name, func(b *testing.B) {
			data := bc.data()
			counted := decodeBytes(data, sizeOf(b, data))
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := decodeAll(data, 0); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(counted), "counted-B")
		})
	}
}

// M3.12e1, C11: a Fetcher whose sides are the most pixels keeps a picture at
// its own size in 4 bytes a pixel, the most a fetch takes among them; one
// pixel more is too large. A 16-bit PNG and a JPEG turned upright keep their
// size too.
func TestKeptAtItsOwnSize(t *testing.T) {
	gray := image.NewGray(image.Rect(0, 0, 32, 16))
	turned := withExif(jpegOf(t, gray), tiffOf(binary.BigEndian, 0x0112, 3, 1, 6))
	for name, tc := range map[string]struct {
		data []byte
		size image.Point
		err  error
	}{
		"25 million": {blankPNG(5000, 5000, 8, 0), image.Pt(5000, 5000), nil},
		// A row of sums for each column would take eight times the copy.
		"very wide": {blankPNG(13_900_000, 1, 8, 0), image.Pt(13_900_000, 1), nil},
		"one more":  {pngHeader(25_000_001, 1), image.Point{}, ErrTooLarge},
		"16-bit":    {pngOf(t, image.NewRGBA64(image.Rect(0, 0, 1000, 600))), image.Pt(1000, 600), nil},
		"turned":    {turned, image.Pt(16, 32), nil},
	} {
		t.Run(name, func(t *testing.T) {
			p := serve(t, bodyOf(tc.data))
			p.f.MaxWidth, p.f.MaxHeight = MaxPixels, MaxPixels
			var m image.Image
			var size image.Point
			var err error
			n := allocated(func() { m, size, err = p.f.Fetch(t.Context(), p.server, p.URL+"/p", Origins{}) })
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			// DESIGN §4.6: the decode, and the copy beside it.
			if most := uint64(MaxMemory + 4*tc.size.X*tc.size.Y); n > most {
				t.Errorf("%d bytes allocated, at most %d", n, most)
			}
			if tc.err != nil {
				return
			}
			rgba, ok := m.(*image.RGBA)
			if !ok || size != tc.size || m.Bounds() != (image.Rectangle{Max: tc.size}) || len(rgba.Pix) != 4*tc.size.X*tc.size.Y {
				t.Errorf("%T %v of %v", m, m.Bounds(), size)
			}
		})
	}
}
