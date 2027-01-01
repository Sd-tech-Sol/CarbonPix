package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/image/draw"
)

// photoIcon fait d'une photo une icône Windows carrée, aux coins arrondis.
func photoIcon(im image.Image) []byte {
	b := im.Bounds()
	s := min(b.Dx(), b.Dy())
	x, y := b.Min.X+(b.Dx()-s)/2, b.Min.Y+(b.Dy()-s)*35/100 // en hauteur, les visages sont plutôt en haut
	sq := image.Rect(x, y, x+s, y+s)
	sizes := []int{256, 96, 64, 48, 32, 16}
	var data [][]byte
	for _, n := range sizes {
		o := image.NewNRGBA(image.Rect(0, 0, n, n))
		draw.CatmullRom.Scale(o, o.Bounds(), im, sq, draw.Src, nil)
		r, h := float64(n)*.12, float64(n)/2
		for j := 0; j < n; j++ {
			for i := 0; i < n; i++ {
				dx, dy := math.Abs(float64(i)+.5-h)-(h-r), math.Abs(float64(j)+.5-h)-(h-r)
				a := uint8(255)
				if dx > 0 && dy > 0 {
					a = uint8(255 * math.Max(0, math.Min(1, r-math.Hypot(dx, dy)+.5)))
				}
				c := o.NRGBAAt(i, j)
				o.SetNRGBA(i, j, color.NRGBA{c.R, c.G, c.B, a})
			}
		}
		var w bytes.Buffer
		if n == 256 {
			png.Encode(&w, o)
		} else {
			mask := (n + 31) / 32 * 4 * n
			binary.Write(&w, binary.LittleEndian, struct {
				Size         uint32
				W, H         int32
				Planes, Bits uint16
				Comp, Len    uint32
				X, Y         int32
				Used, Needed uint32
			}{Size: 40, W: int32(n), H: int32(2 * n), Planes: 1, Bits: 32, Len: uint32(4*n*n + mask)})
			for j := n - 1; j >= 0; j-- {
				for i := 0; i < n; i++ {
					c := o.NRGBAAt(i, j)
					w.Write([]byte{c.B, c.G, c.R, c.A})
				}
			}
			w.Write(make([]byte, mask))
		}
		data = append(data, w.Bytes())
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	at := 6 + 16*len(sizes)
	for i, n := range sizes {
		out.Write([]byte{byte(n), byte(n), 0, 0}) // 256 s'écrit 0
		binary.Write(&out, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&out, binary.LittleEndian, []uint32{uint32(len(data[i])), uint32(at)})
		at += len(data[i])
	}
	for _, d := range data {
		out.Write(d)
	}
	return out.Bytes()
}

// deskLink met sur le bureau un raccourci vers le magazine, avec la photo choisie comme icône.
// L'icône reste à côté du PDF, sur le disque des photos.
func deskLink(pdf string, it *Item) error {
	desk := desktopDir()
	if desk == "" {
		return errors.New("bureau introuvable")
	}
	if it == nil {
		return errors.New("photo introuvable")
	}
	im, e := jpeg.Decode(bytes.NewReader(thumbFor(it, 1400)))
	if e != nil {
		return errors.New("photo illisible")
	}
	name := clean(baseName(pdf))
	dir := filepath.Join(filepath.Dir(pdf), "Icônes")
	if e := os.MkdirAll(dir, 0o755); e != nil {
		return e
	}
	ico := filepath.Join(dir, name+".ico")
	for i := 2; fileExists(ico); i++ { // un nouveau nom, sinon Windows garde l'ancienne image
		ico = filepath.Join(dir, fmt.Sprintf("%s (%d).ico", name, i))
	}
	if e := os.WriteFile(ico, photoIcon(im), 0o644); e != nil {
		return e
	}
	lnk := filepath.Join(desk, name+".lnk")
	for i := 2; fileExists(lnk); i++ {
		lnk = filepath.Join(desk, fmt.Sprintf("%s (%d).lnk", name, i))
	}
	l, e := newLinker()
	if e != nil {
		return e
	}
	defer l.close()
	l.icon = ico
	return l.make(lnk, pdf, "Magazine CarbonPix", time.Time{})
}

func baseName(p string) string {
	b := filepath.Base(p)
	return b[:len(b)-len(filepath.Ext(b))]
}
