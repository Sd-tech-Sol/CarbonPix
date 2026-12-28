package main

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"sort"
)

// Mesures faites sur l'image elle-même. Ce sont des estimations : une brume voulue reste une image douce.
type pixStat struct {
	OK, Full             bool // Full : mesuré à la vraie taille
	Sharp                float64
	Burnt, Black         float64 // % de pixels brûlés, % bouchés
	Mean, Contrast, Chro float64
}

func measure(it *Item) (s pixStat) {
	if it.Cloud || it.Kind != "photo" {
		return
	}
	var im image.Image
	if decodable(it.Name) && it.Size < 150<<20 {
		if f, e := os.Open(it.path); e == nil {
			defer f.Close()
			if c, _, e := image.DecodeConfig(f); e == nil && c.Width*c.Height <= 120e6 {
				f.Seek(0, 0)
				if x, _, e := image.Decode(f); e == nil {
					im, s.Full = x, true
				}
			}
		}
	}
	if im == nil {
		b := thumbFor(it, 1400)
		if b == nil {
			return
		}
		x, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			return
		}
		im = x
	}
	return measureImage(im, s.Full)
}

func measureImage(im image.Image, full bool) (s pixStat) {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 32 || h < 32 {
		return
	}
	s.Full = full
	var sum, sum2, chro, n, burnt, black float64
	step := max(1, int(math.Sqrt(float64(w*h)/400000)))
	luma := lumaOf(im)
	for y := 0; y < h; y += step {
		for x := 0; x < w; x += step {
			r, g, bl, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
			R, G, B := float64(r>>8), float64(g>>8), float64(bl>>8)
			l := 0.2126*R + 0.7152*G + 0.0722*B
			sum += l
			sum2 += l * l
			chro += max(R, G, B) - min(R, G, B)
			if min(R, G, B) >= 254 {
				burnt++
			}
			if max(R, G, B) <= 2 {
				black++
			}
			n++
		}
	}
	s.Mean = sum / n / 255 * 100
	s.Contrast = math.Sqrt(max(0, sum2/n-(sum/n)*(sum/n))) / 255 * 100
	s.Chro, s.Burnt, s.Black = chro/n, burnt/n*100, black/n*100
	// Netteté : force des contours fins dans les zones les plus détaillées.
	const t = 48
	var tiles []float64
	gx, gy := max(1, w/t/40), max(1, h/t/40)
	for ty := 0; ty+t < h; ty += t * gy {
		for tx := 0; tx+t < w; tx += t * gx {
			var a, a2, k float64
			for y := ty + 1; y < ty+t-1; y++ {
				for x := tx + 1; x < tx+t-1; x++ {
					v := 4*luma(x, y) - luma(x-1, y) - luma(x+1, y) - luma(x, y-1) - luma(x, y+1)
					a += v
					a2 += v * v
					k++
				}
			}
			tiles = append(tiles, math.Sqrt(max(0, a2/k-(a/k)*(a/k))))
		}
	}
	if len(tiles) == 0 {
		return
	}
	sort.Float64s(tiles)
	s.Sharp = tiles[int(float64(len(tiles)-1)*0.95)]
	s.OK = true
	return
}

func lumaOf(im image.Image) func(x, y int) float64 {
	b := im.Bounds()
	switch p := im.(type) {
	case *image.YCbCr:
		return func(x, y int) float64 { return float64(p.Y[p.YOffset(b.Min.X+x, b.Min.Y+y)]) }
	case *image.Gray:
		return func(x, y int) float64 { return float64(p.GrayAt(b.Min.X+x, b.Min.Y+y).Y) }
	case *image.RGBA:
		return func(x, y int) float64 {
			i := p.PixOffset(b.Min.X+x, b.Min.Y+y)
			return 0.299*float64(p.Pix[i]) + 0.587*float64(p.Pix[i+1]) + 0.114*float64(p.Pix[i+2])
		}
	case *image.NRGBA:
		return func(x, y int) float64 {
			i := p.PixOffset(b.Min.X+x, b.Min.Y+y)
			return 0.299*float64(p.Pix[i]) + 0.587*float64(p.Pix[i+1]) + 0.114*float64(p.Pix[i+2])
		}
	}
	return func(x, y int) float64 {
		return float64(color.GrayModel.Convert(im.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y)
	}
}
