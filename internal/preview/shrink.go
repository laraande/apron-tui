package preview

import (
	"cmp"
	"context"
	"image"
)

// checkEvery is the most pixels read between two looks for a cancel.
const checkEvery = 1 << 16

// fit is the size a picture of w by h is kept at, within maxW by maxH: its
// shape unchanged, each side at least 1, never enlarged.
func fit(w, h, maxW, maxH int) (int, int) {
	if w <= maxW && h <= maxH {
		return w, h
	}
	// The products of two sides of a picture within MaxPixels fit an int64.
	if int64(w)*int64(maxH) >= int64(h)*int64(maxW) {
		return maxW, max(1, int((int64(h)*int64(maxW)+int64(w)/2)/int64(w)))
	}
	return max(1, int((int64(w)*int64(maxH)+int64(h)/2)/int64(h))), maxH
}

// shrink is img made small enough to keep: a new picture of 4 bytes a pixel,
// also when nothing is made smaller, so that the decoder's own is let go.
// Each pixel is the mean of all the pixels it stands for, by their alpha
// (the channels are premultiplied, as image.RGBA's are). It allocates the
// small picture and, where it makes img smaller, one row of sums (32 bytes a
// column, so none for a picture kept at a width of millions), nothing else for
// each pixel of img, and returns ctx's error when that ends, looked at every checkEvery pixels. It is
// the first to read every pixel of a sender's picture: a panic there, as in
// a decoder, is ErrNotPicture.
func (f *Fetcher) shrink(ctx context.Context, img image.Image) (small *image.RGBA, err error) {
	defer func() {
		if recover() != nil {
			small, err = nil, cmp.Or(ctx.Err(), ErrNotPicture)
		}
	}()
	maxW, maxH := f.MaxWidth, f.MaxHeight
	if maxW == 0 {
		maxW = MaxWidth
	}
	if maxH == 0 {
		maxH = MaxHeight
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := fit(w, h, maxW, maxH)
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	// The decoders' pictures and turned give their pixels without an
	// allocation.
	src, direct := img.(image.RGBA64Image)
	read := 0
	// next is the pixel of img at (x, y), or ctx's error.
	next := func(x, y int) (r, g, bl, a uint32, err error) {
		if read%checkEvery == 0 {
			if err := ctx.Err(); err != nil {
				return 0, 0, 0, 0, err
			}
		}
		read++
		if direct {
			c := src.RGBA64At(b.Min.X+x, b.Min.Y+y)
			return uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A), nil
		}
		r, g, bl, a = img.At(b.Min.X+x, b.Min.Y+y).RGBA()
		return r, g, bl, a, nil
	}
	if dw == w && dh == h {
		for y := range h {
			row := out.Pix[y*out.Stride:]
			for x := range w {
				r, g, bl, a, err := next(x, y)
				if err != nil {
					return nil, err
				}
				for k, v := range [4]uint32{r, g, bl, a} {
					row[4*x+k] = uint8((v + 128) / 257) // as below
				}
			}
		}
		// A cancel may have come with the last pixels.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return out, nil
	}
	sums := make([]uint64, 4*dw)
	// The pixel of out at (i, j) stands for those of img from
	// (i*w/dw, j*h/dh) to before ((i+1)*w/dw, (j+1)*h/dh).
	edge := func(i, n, of int) int { return int(int64(i) * int64(n) / int64(of)) }
	for j := range dh {
		clear(sums)
		top, bottom := edge(j, h, dh), edge(j+1, h, dh)
		for y := top; y < bottom; y++ {
			for i := range dw {
				s := sums[4*i : 4*i+4]
				for x := edge(i, w, dw); x < edge(i+1, w, dw); x++ {
					r, g, bl, a, err := next(x, y)
					if err != nil {
						return nil, err
					}
					s[0] += uint64(r)
					s[1] += uint64(g)
					s[2] += uint64(bl)
					s[3] += uint64(a)
				}
			}
		}
		row := out.Pix[j*out.Stride:]
		for i := range dw {
			n := uint64(edge(i+1, w, dw)-edge(i, w, dw)) * uint64(bottom-top)
			for k := range 4 {
				// 257 is 0xffff/0xff, rounded to the nearest.
				row[4*i+k] = uint8(((sums[4*i+k]+n/2)/n + 128) / 257)
			}
		}
	}
	// A cancel may have come with the last pixels.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
