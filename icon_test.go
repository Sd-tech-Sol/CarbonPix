package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"testing"
)

func TestPhotoIcon(t *testing.T) {
	b := photoIcon(image.NewRGBA(image.Rect(0, 0, 300, 500)))
	if n := binary.LittleEndian.Uint16(b[4:]); n != 6 || b[6] != 0 || b[22] != 96 {
		t.Fatal("en-tête", n, b[6], b[22])
	}
	end := 6 + 16*6
	for i := 0; i < 6; i++ {
		n, at := binary.LittleEndian.Uint32(b[14+16*i:]), binary.LittleEndian.Uint32(b[18+16*i:])
		if int(at) != end {
			t.Fatal("décalage", i, at, end)
		}
		end += int(n)
	}
	if end != len(b) {
		t.Fatal("longueur", end, len(b))
	}
	im, e := png.Decode(bytes.NewReader(b[102:]))
	if e != nil || im.Bounds().Dx() != 256 {
		t.Fatal(e)
	}
}
