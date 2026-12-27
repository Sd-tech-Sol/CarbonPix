package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func decodable(n string) bool {
	switch strings.ToLower(filepath.Ext(n)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".gif", ".bmp", ".webp", ".tif", ".tiff":
		return true
	}
	return false
}

// Miniatures en mémoire seulement : rien n'est écrit en clair sur l'ordinateur.
var thumbs = struct {
	sync.Mutex
	m    map[string][]byte
	size int
}{m: map[string][]byte{}}
var decSem = make(chan struct{}, max(2, runtime.NumCPU()))

func putThumb(k string, b []byte) {
	thumbs.Lock()
	defer thumbs.Unlock()
	if thumbs.size > 250<<20 {
		thumbs.m, thumbs.size = map[string][]byte{}, 0
	}
	if _, ok := thumbs.m[k]; !ok {
		thumbs.m[k] = b
		thumbs.size += len(b)
	}
}
func getThumb(k string) ([]byte, bool) {
	thumbs.Lock()
	defer thumbs.Unlock()
	b, ok := thumbs.m[k]
	return b, ok
}

func decodeOriented(b []byte) (im image.Image, err error) {
	defer func() {
		if recover() != nil {
			im, err = nil, errors.New("image illisible")
		}
	}()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > 200_000_000 {
		return nil, errors.New("image trop grande")
	}
	im, _, err = image.Decode(bytes.NewReader(b))
	return
}

func shrink(im image.Image, sz int) image.Image {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	if w <= sz && h <= sz {
		return im
	}
	nw, nh := sz, h*sz/w
	if h > w {
		nw, nh = w*sz/h, sz
	}
	d := image.NewRGBA(image.Rect(0, 0, max(nw, 1), max(nh, 1)))
	draw.Draw(d, d.Bounds(), image.NewUniform(color.RGBA{200, 205, 210, 255}), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(d, d.Bounds(), im, im.Bounds(), draw.Over, nil)
	return d
}

// orientation lit la balise EXIF 0x0112 d'un JPEG.
func orientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+10 < len(b) && b[i] == 0xFF; {
		l := int(b[i+2])<<8 | int(b[i+3])
		if b[i+1] == 0xE1 && i+2+l <= len(b) && l > 16 && string(b[i+4:i+8]) == "Exif" {
			t := b[i+10 : i+2+l]
			var o binary.ByteOrder = binary.BigEndian
			if t[0] == 'I' {
				o = binary.LittleEndian
			}
			if len(t) < 8 {
				return 1
			}
			p := int(o.Uint32(t[4:]))
			if p < 0 || p+2 > len(t) {
				return 1
			}
			n := int(o.Uint16(t[p:]))
			for k := 0; k < n && p+14+k*12 <= len(t); k++ {
				e := t[p+2+k*12:]
				if o.Uint16(e) == 0x0112 {
					return int(o.Uint16(e[8:]))
				}
			}
			return 1
		}
		if b[i+1] == 0xDA {
			break
		}
		i += 2 + l
	}
	return 1
}

func orient(im image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return im
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	mx, my := im.Bounds().Min.X, im.Bounds().Min.Y
	W, H := w, h
	if o >= 5 {
		W, H = h, w
	}
	d := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			sx, sy := x, y
			switch o {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			d.Set(x, y, im.At(mx+sx, my+sy))
		}
	}
	return d
}

func toJPEG(im image.Image) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, im, &jpeg.Options{Quality: 80})
	return b.Bytes()
}

// makeThumb produit (et garde en mémoire) la miniature d'une image ordinaire.
func makeThumb(it *Item) (image.Image, error) {
	if b, ok := getThumb(it.path); ok {
		if b == nil {
			return nil, errors.New("sans miniature")
		}
		im, _, e := image.Decode(bytes.NewReader(b))
		return im, e
	}
	im, e := loadScaled(it.path, 320)
	if e != nil {
		return nil, e
	}
	putThumb(it.path, toJPEG(im))
	return im, nil
}

func loadScaled(p string, sz int) (image.Image, error) {
	decSem <- struct{}{}
	defer func() { <-decSem }()
	b, e := os.ReadFile(p)
	if e != nil {
		return nil, e
	}
	im, e := decodeOriented(b)
	if e != nil {
		return nil, e
	}
	return orient(shrink(im, sz), orientation(b)), nil
}

// thumbFor : toutes les sources possibles, de la plus simple à la plus coûteuse.
func thumbFor(it *Item, sz int) []byte {
	key := it.path
	if sz > 320 {
		key += "|grand"
	}
	if b, ok := getThumb(key); ok {
		return b
	}
	if it.Cloud {
		return nil
	}
	var out []byte
	if decodable(it.Name) && it.Size < 150<<20 {
		if im, e := loadScaled(it.path, sz); e == nil {
			out = toJPEG(im)
		}
	}
	if out == nil && (it.Kind == "photo" || it.Kind == "video") {
		out = helperThumb(it.path, sz)
	}
	if out == nil && it.Kind == "photo" {
		tags := []string{"-ThumbnailImage", "-PreviewImage", "-JpgFromRaw", "-OtherImage"}
		if sz > 320 {
			tags = []string{"-JpgFromRaw", "-PreviewImage", "-OtherImage", "-ThumbnailImage"}
		}
		for _, t := range tags {
			b, e := uiExif(append(append([]string{"-b", t}, commonArgs...), it.path))
			if e == nil && len(b) > 500 {
				if im, e := decodeOriented(b); e == nil {
					out = toJPEG(shrink(im, sz))
					break
				}
			}
		}
	}
	putThumb(key, out)
	return out
}

func dhash(im image.Image) (h [4]uint64, ok bool) {
	g := image.NewGray(image.Rect(0, 0, 17, 16))
	draw.BiLinear.Scale(g, g.Bounds(), im, im.Bounds(), draw.Src, nil)
	lo, hi := uint8(255), uint8(0)
	for i := 0; i < 256; i++ {
		x, y := i%16, i/16
		a, b := g.GrayAt(x, y).Y, g.GrayAt(x+1, y).Y
		lo, hi = min(lo, a), max(hi, a)
		if a > b {
			h[i/64] |= 1 << (i % 64)
		}
	}
	return h, hi-lo > 24 // une image presque unie ne prouve rien
}

// ---------- Processus auxiliaire pour les miniatures Windows ----------

var helper struct {
	sync.Mutex
	c   *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

func helperThumb(p string, sz int) []byte {
	if runtime.GOOS != "windows" {
		return nil
	}
	helper.Lock()
	defer helper.Unlock()
	if helper.c == nil {
		exe, _ := os.Executable()
		c := exec.Command(exe, "--miniatures")
		hideWindow(c)
		in, e1 := c.StdinPipe()
		out, e2 := c.StdoutPipe()
		if e1 != nil || e2 != nil || c.Start() != nil {
			return nil
		}
		helper.c, helper.in, helper.out = c, in, bufio.NewReader(out)
	}
	c := helper.c
	tm := time.AfterFunc(12*time.Second, func() { c.Process.Kill() })
	defer tm.Stop()
	io.WriteString(helper.in, strconv.Itoa(sz)+"\t"+p+"\n")
	var n uint32
	if binary.Read(helper.out, binary.LittleEndian, &n) == nil && n < 50<<20 {
		b := make([]byte, n)
		if _, e := io.ReadFull(helper.out, b); e == nil {
			if n == 0 {
				return nil
			}
			return b
		}
	}
	c.Process.Kill()
	c.Wait()
	helper.c = nil
	return nil
}

func helperMain() {
	r := bufio.NewReader(os.Stdin)
	for {
		l, e := r.ReadString('\n')
		if e != nil {
			return
		}
		a, p, _ := strings.Cut(strings.TrimRight(l, "\r\n"), "\t")
		var b []byte
		if im, e := shellThumb(p, atoi(a)); e == nil {
			b = toJPEG(im)
		}
		binary.Write(os.Stdout, binary.LittleEndian, uint32(len(b)))
		os.Stdout.Write(b)
	}
}
