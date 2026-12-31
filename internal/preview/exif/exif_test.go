package exif

import "testing"

// The turn mark is read in both byte orders; a broken or missing one is 1.
func TestOrientation(t *testing.T) {
	mm := "MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00"
	ii := "II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x08\x00\x00\x00"
	for _, tc := range []struct {
		name, tiff string
		want       int
	}{
		{"big endian", mm, 6},
		{"little endian", ii, 8},
		{"cut short", mm[:15], 1},
		{"no header", "xx", 1},
		{"another order", "XX" + mm[2:], 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Orientation([]byte(tc.tiff)); got != tc.want {
				t.Errorf("%d, want %d", got, tc.want)
			}
		})
	}
}

// FuzzOrientation: any bytes give 1 to 8.
func FuzzOrientation(f *testing.F) {
	f.Add([]byte("MM\x00*\x00\x00\x00\x08\x00\x01"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		if o := Orientation(b); o < 1 || o > 8 {
			t.Errorf("%d", o)
		}
	})
}
