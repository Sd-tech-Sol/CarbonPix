package main

import (
	"image"
	"image/color"
	"testing"
	"time"
)

// Une copie sans métadonnées ne doit jamais fusionner deux déclenchements différents.
func TestPrisesDistinctes(t *testing.T) {
	pic := func(shift int) Look {
		im := image.NewRGBA(image.Rect(0, 0, 320, 240))
		for y := 0; y < 240; y++ {
			for x := 0; x < 320; x++ {
				v := uint8(((x+shift)/20*37 + y/15*53) % 256)
				im.Set(x, y, color.RGBA{v, 255 - v, uint8(y), 255})
			}
		}
		return lookAt(im)
	}
	t0 := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	mk := func(id int, dev string, at time.Time, size int64, dims, name string) *Item {
		lab := "Nom du fichier"
		if dev != "" {
			lab = "EXIF : date de prise de vue"
		}
		return &Item{ID: id, Name: name, Kind: "photo", Device: dev, created: at, Conf: 97, Size: size, Dims: dims, look: pic(0), cands: []Cand{{Label: lab}}}
	}
	a := mk(1, "Canon", t0, 900, "100 × 100", "a.jpg")
	b := mk(2, "Canon", t0.Add(2*time.Second), 900, "100 × 100", "b.jpg")
	c := mk(3, "", t0, 90000, "100 × 100", "c.png")
	g := []*Item{a, b, c}
	findNear(g)
	if a.Near > 0 && a.Near == b.Near && a.NearKind == nearVersion {
		t.Fatal("deux prises distinctes classées comme une même image")
	}
	if c.Near == 0 || c.Best {
		t.Fatalf("la copie doit être regroupée, sans être proposée comme original (%d, %v)", c.Near, c.Best)
	}
}
