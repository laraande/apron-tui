package sendfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"slices"
	"testing"

	"github.com/laraande/apron-tui/internal/preview/exif"
)

func segment(marker byte, body []byte) []byte {
	b := binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2))
	return append(b, body...)
}

// located is the body of an Exif segment with a turn mark o, a camera, a
// date and a place.
func located(o int) []byte {
	be := binary.BigEndian
	const entries = 4
	data := 8 + 2 + entries*12 + 4
	var values []byte
	add := func(s string) uint32 {
		at := uint32(data + len(values))
		values = append(values, s...)
		return at
	}
	entry := func(b []byte, tag, typ uint16, n, v uint32) []byte {
		b = be.AppendUint16(be.AppendUint16(b, tag), typ)
		return be.AppendUint32(be.AppendUint32(b, n), v)
	}
	camera, date := add("HCcamera\x00"), add("2001:02:03 04:05:06\x00")
	place := uint32(data + len(values))
	gps := be.AppendUint16(nil, 1)
	gps = entry(gps, 0x001b, 7, 8, place+2+12+4) // GPSProcessingMethod
	gps = append(be.AppendUint32(gps, 0), "HCplace\x00"...)
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = be.AppendUint16(tiff, entries)
	tiff = entry(tiff, 0x0110, 2, 9, camera)
	tiff = entry(tiff, 0x0112, 3, 1, uint32(o)<<16)
	tiff = entry(tiff, 0x0132, 2, 20, date)
	tiff = entry(tiff, 0x8825, 4, 1, place)
	tiff = be.AppendUint32(tiff, 0)
	return slices.Concat([]byte("Exif\x00\x00"), tiff, values, gps)
}

// dirty is pic with every kind of segment that must go, the two that stay,
// and a second picture after its end.
func dirty(pic []byte, o int) []byte {
	icc := segment(0xe2, []byte("ICC_PROFILE\x00\x01\x01the profile"))
	adobe := segment(0xee, []byte("Adobe\x00\x64\x00\x00\x00\x00\x01"))
	return slices.Concat(pic[:2],
		segment(0xe0, []byte("JFIF\x00HCjfif")),
		segment(0xe1, located(o)),
		segment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00HCxmp")),
		segment(0xe1, located(3)),
		segment(0xed, []byte("Photoshop 3.0\x00HCiptc")),
		segment(0xfe, []byte("HCcomment")),
		segment(0xe2, []byte("MPF\x00HCfurther")),
		segment(0xee, []byte("Adobe HCadobe-of-another-length")),
		icc, adobe,
		pic[2:], []byte("HCtrailer"), pic)
}

var secrets = []string{"HCjfif", "HCcamera", "2001:02:03", "HCplace", "HCxmp", "HCiptc", "HCcomment", "HCfurther", "HCadobe", "HCtrailer"}

func clean(t testing.TB, b []byte, turn bool) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := cleanJPEG(&out, bytes.NewReader(b), turn); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	m, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// scans is a gray progressive JPEG whose first scan comes three times, with
// a restart interval of 0.
func scans(w, h int) []byte {
	b := []byte{0xff, 0xd8}
	b = append(b, segment(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...))...)
	b = append(b, segment(0xc2, []byte{8, 0, byte(h), 0, byte(w), 1, 1, 0x11, 0})...)
	b = append(b, segment(0xc4, append(append([]byte{0, 1}, make([]byte, 15)...), 0))...)
	b = append(b, segment(0xdd, []byte{0, 0})...)
	blocks := (w + 7) / 8 * ((h + 7) / 8)
	bits := make([]byte, blocks/8)
	if rest := blocks % 8; rest != 0 {
		bits = append(bits, 0xff>>rest)
	}
	for range 3 {
		b = append(b, segment(0xda, []byte{1, 1, 0, 0, 0, 0})...)
		b = append(b, bits...)
	}
	return append(b, 0xff, 0xd9)
}

// C8 (B5): every detail goes, the profile stays, and the picture is the
// same.
func TestCleanJPEG(t *testing.T) {
	for name, pic := range map[string][]byte{
		"baseline": jpegBytes(t, 17, 13), "progressive": scans(40, 24),
		// Data that holds stuffed bytes and restart markers.
		"large": jpegBytes(t, 300, 200),
	} {
		in := dirty(pic, 6)
		for _, s := range secrets {
			if !bytes.Contains(in, []byte(s)) {
				t.Fatalf("%q is not in the input", s)
			}
		}
		out := clean(t, in, false)
		for _, s := range append(secrets, "Exif") {
			if bytes.Contains(out, []byte(s)) {
				t.Errorf("%s: %q stays", name, s)
			}
		}
		if !bytes.Contains(out, []byte("the profile")) || !bytes.Contains(out, []byte("Adobe\x00\x64")) {
			t.Errorf("%s: the profile or Adobe's went", name)
		}
		a, b := decode(t, pic), decode(t, out)
		if a.Bounds() != b.Bounds() {
			t.Fatalf("%s: %v, was %v", name, b.Bounds(), a.Bounds())
		}
		for y := range a.Bounds().Dy() {
			for x := range a.Bounds().Dx() {
				if a.At(x, y) != b.At(x, y) {
					t.Fatalf("%s: pixel %d,%d", name, x, y)
				}
			}
		}
		if !bytes.HasSuffix(out, []byte{0xff, 0xd9}) {
			t.Errorf("%s: no end", name)
		}
	}
}

// C10 (B6): each turn mark from sips is there alone; libheif's is dropped,
// and a mark of 1 is none.
func TestCleanJPEGTurnMark(t *testing.T) {
	pic := jpegBytes(t, 8, 6)
	for o := 1; o <= 8; o++ {
		in := dirty(pic, o)
		got := clean(t, in, true)
		if o == 1 {
			if bytes.Contains(got, []byte("Exif")) {
				t.Errorf("1: a segment")
			}
			continue
		}
		mark := turnMark(o)
		if bytes.Count(got, []byte("Exif")) != 1 || !bytes.Contains(got, mark) || exif.Orientation(mark[10:]) != o {
			t.Errorf("%d: %q", o, got[:60])
		}
		if int(binary.BigEndian.Uint16(mark[2:]))+2 != len(mark) {
			t.Errorf("%d: length", o)
		}
		if got := clean(t, in, false); bytes.Contains(got, []byte("Exif")) {
			t.Errorf("%d: kept from libheif", o)
		}
	}
}

// C9 (B5): a JPEG cut short, or none, fails.
func TestCleanJPEGCut(t *testing.T) {
	for name, pic := range map[string][]byte{"baseline": jpegBytes(t, 17, 13), "progressive": scans(16, 16)} {
		for n := range len(pic) {
			if err := cleanJPEG(io.Discard, bytes.NewReader(pic[:n]), true); !errors.Is(err, errJPEG) {
				t.Fatalf("%s cut at %d: %v", name, n, err)
			}
		}
	}
	for _, b := range []string{"", "no picture", "\xff\xd8\xff\xd9", "\xff\xd8\xff\xd8", "\xff\xd8\xff\x00", "\xff\xd8x",
		"\xff\xd8\xff\xda\x00\x02\xff\xd9", "\xff\xd8\xff\xfe\x00\x01", "\x89PNG"} {
		if err := cleanJPEG(io.Discard, bytes.NewReader([]byte(b)), true); !errors.Is(err, errJPEG) {
			t.Errorf("%q: %v", b, err)
		}
	}
}

// C9: any bytes are taken without a panic, and what comes out has only the
// kept kinds of segment, and is cleaned to itself.
func FuzzCleanJPEG(f *testing.F) {
	f.Add(jpegBytes(f, 8, 8), true)
	f.Add(dirty(jpegBytes(f, 8, 8), 6), true)
	f.Add(scans(8, 8), false)
	f.Add([]byte("\xff\xd8\xff\xc0\x00\x02\xff\xda\x00\x02a\xff\x00\xff\xd0\xff\xff\xd9"), false)
	f.Fuzz(func(t *testing.T, b []byte, turn bool) {
		var out bytes.Buffer
		if cleanJPEG(&out, bytes.NewReader(b), turn) != nil {
			return
		}
		got := out.Bytes()
		for i := 2; ; {
			if got[i] != 0xff {
				t.Fatalf("no marker at %d: %q", i, got)
			}
			m := got[i+1]
			if m == 0xd9 {
				if i+2 != len(got) {
					t.Fatalf("after the end: %q", got)
				}
				break
			}
			n := int(binary.BigEndian.Uint16(got[i+2:]))
			body := got[i+4 : i+2+n]
			if !kept(m, body) && !(turn && m == 0xe1 && n == 34) {
				t.Fatalf("kept %x %q", m, body)
			}
			i += 2 + n
			if m != 0xda {
				continue
			}
			for i+1 < len(got) && (got[i] != 0xff || got[i+1] == 0 || got[i+1] >= 0xd0 && got[i+1] <= 0xd7) {
				i++
			}
		}
		if again := clean(t, got, turn); !bytes.Equal(again, got) {
			t.Fatalf("cleaned twice: %q, then %q", got, again)
		}
	})
}
