package main

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Un magazine est une suite de pages décrites en points (1/72 de pouce), origine en haut à gauche.
// La même description sert à feuilleter dans l'application et à écrire le PDF.
type magBox struct {
	ID         int `json:"id"`
	X, Y, W, H float64
	Crop       bool // l'image remplit la case, le surplus est masqué
}
type magText struct {
	X, Y, Size float64
	Bold       bool
	Tone       int // 0 texte, 1 discret, 2 blanc
	S          string
}
type magPage struct {
	W, H  float64
	Dark  bool
	Shade bool // voile sombre au bas de la page, sous le titre
	Boxes []magBox
	Texts []magText
}
type magOpts struct {
	IDs      []int
	Title    string
	Slides   bool // pages larges, une ou deux photos, pour un diaporama
	Dark     bool
	Captions bool
	All      bool // une seule photo par page
}

func ratioOf(it *Item) float64 {
	if it.look.Done && it.look.Ratio > 0 {
		return it.look.Ratio
	}
	w, h, _ := strings.Cut(it.Dims, " × ")
	a, b := float64(atoi(w)), float64(atoi(h))
	if a <= 0 || b <= 0 {
		return 1.5
	}
	if e, ok := cacheGet(pkey(it.path)); ok && strings.Contains(e.Tags.any("Orientation"), "90") {
		a, b = b, a
	}
	return a / b
}

var moisPDF = moisFR

func dayFR(it *Item) string {
	t := it.created
	if it.Prec >= pYear {
		return t.Format("2006")
	}
	m := L(moisPDF[t.Month()])
	if it.Prec == pMonth {
		return m + " " + t.Format("2006")
	}
	if conf.Lang == "en" {
		return fmt.Sprintf("%s %d, %d", m, t.Day(), t.Year())
	}
	d := fmt.Sprint(t.Day())
	if t.Day() == 1 {
		d = "1er"
	}
	return d + " " + m + " " + t.Format("2006")
}

func spanFR(g []*Item) string {
	a, b := dayFR(g[0]), dayFR(g[len(g)-1])
	if a == b {
		return a
	}
	return a + " – " + b
}

func placesOf(g []*Item) string {
	var l []string
	seen := map[string]bool{}
	for _, it := range g {
		if p := placeName(it); p != "" && !seen[p] {
			seen[p] = true
			l = append(l, p)
		}
	}
	if len(l) > 3 {
		l = append(l[:3], "…")
	}
	return strings.Join(l, ", ")
}

// fit place un groupe de photos dans un rectangle, sans jamais les rogner.
func fit(r []float64, x, y, w, h, gap float64) (best []magBox, score float64) {
	n := len(r)
	try := func(b []magBox) {
		area := 0.0
		for _, q := range b {
			area += q.W * q.H
		}
		if s := area / (w * h); s > score {
			score, best = s, b
		}
	}
	// Rangées : chaque découpage possible, toutes les photos d'une rangée à la même hauteur.
	for m := 0; m < 1<<(n-1); m++ {
		var rows [][]float64
		cur := []float64{r[0]}
		for i := 1; i < n; i++ {
			if m>>(i-1)&1 == 1 {
				rows = append(rows, cur)
				cur = nil
			}
			cur = append(cur, r[i])
		}
		rows = append(rows, cur)
		total := 0.0
		hs := make([]float64, len(rows))
		for i, q := range rows {
			s := 0.0
			for _, v := range q {
				s += v
			}
			hs[i] = (w - gap*float64(len(q)-1)) / s
			total += hs[i]
		}
		k := math.Min(1, (h-gap*float64(len(rows)-1))/total)
		used := total*k + gap*float64(len(rows)-1)
		cy := y + (h-used)/2
		var b []magBox
		for i, q := range rows {
			rw := gap * float64(len(q)-1)
			for _, v := range q {
				rw += v * hs[i] * k
			}
			cx := x + (w-rw)/2
			for _, v := range q {
				b = append(b, magBox{X: cx, Y: cy, W: v * hs[i] * k, H: hs[i] * k})
				cx += v*hs[i]*k + gap
			}
			cy += hs[i]*k + gap
		}
		try(b)
	}
	// Une grande à gauche, les autres empilées à droite, à hauteur égale.
	if n >= 3 {
		inv := 0.0
		for _, v := range r[1:] {
			inv += 1 / v
		}
		// H = W1/r1 ; W2 = (H - gaps)/inv ; W1 + W2 + gap = w
		g2 := gap * float64(n-2)
		H := (w - gap + g2/inv) / (r[0] + 1/inv)
		k := math.Min(1, h/H)
		H *= k
		W1 := H * r[0]
		W2 := (H - g2) / inv
		if W2 > 0 {
			x0, y0 := x+(w-W1-W2-gap)/2, y+(h-H)/2
			b := []magBox{{X: x0, Y: y0, W: W1, H: H}}
			for _, v := range r[1:] {
				b = append(b, magBox{X: x0 + W1 + gap, Y: y0, W: W2, H: W2 / v})
				y0 += W2/v + gap
			}
			try(b)
		}
	}
	return
}

func layout(items []*Item, o magOpts) []magPage {
	W, H, M, G := 595.0, 794.0, 40.0, 10.0 // 8,27 × 11 pouces
	if o.Slides {
		W, H, M, G = 960, 540, 30, 10
	}
	var pages []magPage
	// Couverture : la photo la plus nette dont la forme convient à la page.
	cover := items[0]
	bs := -1.0
	for _, it := range items {
		s := math.Log2(it.look.Sharp+2) - 4*math.Abs(math.Log(ratioOf(it)/(W/H))) + math.Log2(float64(pixels(it)+1))/3
		if it.Best {
			s++
		}
		if s > bs || bs < 0 && it == items[0] {
			bs, cover = s, it
		}
	}
	title := strings.TrimSpace(o.Title)
	if title == "" {
		title = spanFR(items)
	}
	size := 54.0
	lines := wrap(title, W-2*M, size)
	for len(lines) > 3 && size > 26 {
		size -= 4
		lines = wrap(title, W-2*M, size)
	}
	pg := magPage{W: W, H: H, Dark: true, Shade: true, Boxes: []magBox{{ID: cover.ID, W: W, H: H, Crop: true}}}
	y := H - M - 30 - size*1.05*float64(len(lines)-1)
	for i, s := range lines {
		pg.Texts = append(pg.Texts, magText{M, y + size*1.05*float64(i), size, true, 2, s})
	}
	sub := []string{}
	if title != spanFR(items) {
		sub = append(sub, spanFR(items))
	}
	if p := placesOf(items); p != "" {
		sub = append(sub, p)
	}
	pg.Texts = append(pg.Texts, magText{M, H - M, 14, false, 2, strings.Join(sub, "  ·  ")})
	pages = append(pages, pg)

	foot := 0.0
	if o.Captions {
		foot = 26
	}
	last := 0
	for i := 0; i < len(items); {
		kmax := 4
		if o.Slides {
			kmax = 2
		}
		if o.All {
			kmax = 1
		}
		bk, bsc := 1, -1.0
		var bb []magBox
		for k := 1; k <= kmax && i+k <= len(items); k++ {
			r := make([]float64, k)
			for j := range r {
				r[j] = ratioOf(items[i+j])
			}
			b, s := fit(r, M, M, W-2*M, H-2*M-foot, G)
			// Du rythme : on évite deux pages de suite avec le même nombre de photos.
			if k == last {
				s -= 0.16
			}
			if k > 1 && items[i+k-1].created.Sub(items[i+k-2].created).Hours() > 20 {
				s -= 0.35 // on ne mélange pas deux journées si on peut l'éviter
			}
			if rest := len(items) - i - k; rest == 1 && kmax > 1 {
				s -= 0.1
			}
			if s > bsc {
				bk, bsc, bb = k, s, b
			}
		}
		g := items[i : i+bk]
		p := magPage{W: W, H: H, Dark: o.Dark}
		for j, b := range bb {
			b.ID = g[j].ID
			p.Boxes = append(p.Boxes, b)
		}
		if o.Captions {
			s := spanFR(g)
			if q := placesOf(g); q != "" {
				s += "  ·  " + q
			}
			p.Texts = append(p.Texts, magText{M, H - M + 6, 10, false, 1, s})
			n := fmt.Sprint(len(pages) + 1)
			p.Texts = append(p.Texts, magText{W - M - 6*float64(len(n)), H - M + 6, 10, true, 1, n})
		}
		pages = append(pages, p)
		last = bk
		i += bk
	}
	if !o.Slides && len(pages)%2 == 1 { // dernière page de couverture
		pages = append(pages, magPage{W: W, H: H, Dark: o.Dark, Texts: []magText{{M, H - M, 11, false, 1, title}}})
	}
	return pages
}

// wrap coupe un titre en lignes ; la largeur moyenne d'une lettre grasse suffit ici.
func wrap(s string, w, size float64) (out []string) {
	n := int(w / (size * 0.58))
	cur := ""
	for _, x := range strings.Fields(s) {
		if cur != "" && len([]rune(cur))+1+len([]rune(x)) > n {
			out = append(out, cur)
			cur = ""
		}
		if cur != "" {
			cur += " "
		}
		cur += x
	}
	return append(out, cur)
}

// ---------- PDF ----------

type pdfW struct {
	f   *os.File
	w   *bufio.Writer
	pos int64
	off []int64
	err error
}

func (p *pdfW) write(b []byte) {
	if p.err == nil {
		var n int
		n, p.err = p.w.Write(b)
		p.pos += int64(n)
	}
}
func (p *pdfW) printf(f string, a ...any) { p.write([]byte(fmt.Sprintf(f, a...))) }
func (p *pdfW) reserve() int              { p.off = append(p.off, 0); return len(p.off) }
func (p *pdfW) begin(n int)               { p.off[n-1] = p.pos; p.printf("%d 0 obj\n", n) }
func (p *pdfW) stream(n int, dict string, data []byte) {
	p.begin(n)
	p.printf("<<%s/Length %d>>\nstream\n", dict, len(data))
	p.write(data)
	p.printf("\nendstream\nendobj\n")
}

func deflate(b []byte) []byte {
	var o bytes.Buffer
	z := zlib.NewWriter(&o)
	z.Write(b)
	z.Close()
	return o.Bytes()
}

type jpegInfo struct {
	w, h, comps int
	adobe       bool
	icc, data   []byte
}

// readJPEG garde les données d'image à l'octet près et retire seulement les blocs annexes
// (position GPS, appareil, vidéo cachée d'une photo animée).
func readJPEG(b []byte) (j jpegInfo, ok bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return
	}
	out := append(make([]byte, 0, len(b)), 0xFF, 0xD8)
	icc := map[int][]byte{}
	i := 2
	for i+2 <= len(b) {
		if b[i] != 0xFF {
			return j, false
		}
		m := b[i+1]
		if m == 0xFF {
			i++
			continue
		}
		if m == 0xD9 {
			out = append(out, 0xFF, 0xD9)
			j.data = out
			for k := 1; k <= len(icc); k++ {
				j.icc = append(j.icc, icc[k]...)
			}
			return j, j.w > 0
		}
		if i+4 > len(b) {
			return j, false
		}
		l := int(b[i+2])<<8 | int(b[i+3])
		if l < 2 || i+2+l > len(b) {
			return j, false
		}
		seg := b[i : i+2+l]
		keep := true
		switch {
		case m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC:
			if l < 8 || seg[4] != 8 || m == 0xC3 {
				return j, false // 12 bits ou sans perte : non accepté dans un PDF
			}
			j.h, j.w, j.comps = int(seg[5])<<8|int(seg[6]), int(seg[7])<<8|int(seg[8]), int(seg[9])
		case m == 0xE2 && l > 16 && string(seg[4:15]) == "ICC_PROFILE":
			icc[int(seg[16])] = seg[18:]
			keep = false
		case m == 0xEE && l >= 14 && string(seg[4:9]) == "Adobe":
			j.adobe = true
		case m == 0xE0:
		case m >= 0xE1 && m <= 0xEF, m == 0xFE:
			keep = false
		}
		if keep {
			out = append(out, seg...)
		}
		i += 2 + l
		if m == 0xDA { // données comprimées, jusqu'au prochain vrai marqueur
			s := i
			for i+1 < len(b) && !(b[i] == 0xFF && b[i+1] != 0 && (b[i+1] < 0xD0 || b[i+1] > 0xD7)) {
				i++
			}
			out = append(out, b[s:i]...)
		}
	}
	return j, false
}

type pdfImg struct {
	obj, orient int
	ratio       float64
}

// image ajoute une photo au PDF : JPEG tel quel, autres formats en compression sans perte.
func (p *pdfW) image(it *Item, bg color.Color) (im pdfImg, lossless bool, err error) {
	b, e := os.ReadFile(it.path)
	if e != nil {
		return im, false, e
	}
	lossless = true
	ext := strings.ToLower(filepath.Ext(it.Name))
	jpg, isJ := readJPEG(b)
	if !isJ && !decodable(it.Name) || !isJ && (ext == ".jpg" || ext == ".jpeg") {
		// HEIC, RAW : l'image pleine grandeur intégrée au fichier, sinon le meilleur aperçu de Windows.
		lossless = false
		b = nil
		for _, t := range []string{"-JpgFromRaw", "-PreviewImage", "-OtherImage"} {
			if x, e := uiExif(append(append([]string{"-b", t}, commonArgs...), it.path)); e == nil && len(x) > 20000 {
				if q, ok := readJPEG(x); ok && q.w*q.h > jpg.w*jpg.h {
					jpg, isJ, b = q, true, x
				}
			}
		}
		if h := helperThumb(it.path, 4096); h != nil {
			if q, ok := readJPEG(h); ok && q.w*q.h > jpg.w*jpg.h {
				jpg, isJ, b = q, true, h
			}
		}
		if !isJ {
			return im, false, errors.New("format illisible")
		}
	}
	im.obj = p.reserve()
	if isJ {
		im.orient = orientation(b)
		cs := map[int]string{1: "/DeviceGray", 3: "/DeviceRGB", 4: "/DeviceCMYK"}[jpg.comps]
		if cs == "" {
			return im, false, errors.New("couleurs non prises en charge")
		}
		if len(jpg.icc) > 128 && string(jpg.icc[36:40]) == "acsp" && iccMatches(jpg.icc, jpg.comps) {
			n := p.reserve()
			p.stream(n, fmt.Sprintf("/N %d/Alternate%s/Filter/FlateDecode", jpg.comps, cs), deflate(jpg.icc))
			cs = fmt.Sprintf("[/ICCBased %d 0 R]", n)
		}
		dec := ""
		if jpg.comps == 4 && jpg.adobe {
			dec = "/Decode[1 0 1 0 1 0 1 0]"
		}
		p.stream(im.obj, fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d/BitsPerComponent 8/ColorSpace%s%s/Filter/DCTDecode", jpg.w, jpg.h, cs, dec), jpg.data)
		im.ratio = float64(jpg.w) / float64(jpg.h)
		if im.orient >= 5 {
			im.ratio = 1 / im.ratio
		}
		return im, lossless, p.err
	}
	src, e := decodeOriented(b)
	if e != nil {
		return im, false, e
	}
	r := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, r.Min, draw.Over)
	// Prédicteur PNG « Sub » : la même image, en plus compact.
	row := 1 + r.Dx()*3
	raw := make([]byte, row*r.Dy())
	for y := 0; y < r.Dy(); y++ {
		o := raw[y*row:]
		o[0] = 1
		s := flat.Pix[y*flat.Stride:]
		for x := 0; x < r.Dx(); x++ {
			for c := 0; c < 3; c++ {
				v := s[x*4+c]
				if x > 0 {
					v -= s[(x-1)*4+c]
				}
				o[1+x*3+c] = v
			}
		}
	}
	p.stream(im.obj, fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d/BitsPerComponent 8/ColorSpace/DeviceRGB/Filter/FlateDecode/DecodeParms<</Predictor 15/Colors 3/BitsPerComponent 8/Columns %d>>", r.Dx(), r.Dy(), r.Dx()), deflate(raw))
	im.orient, im.ratio = 1, float64(r.Dx())/float64(r.Dy())
	return im, true, p.err
}

func iccMatches(b []byte, comps int) bool {
	return map[string]int{"RGB ": 3, "GRAY": 1, "CMYK": 4}[string(b[16:20])] == comps && int(binary.BigEndian.Uint32(b)) <= len(b)
}

// matrix place une image dans un rectangle (repère PDF, y vers le haut) en respectant sa rotation.
func matrix(o int, x, y, w, h float64) string {
	m := map[int][6]float64{
		2: {-w, 0, 0, h, x + w, y}, 3: {-w, 0, 0, -h, x + w, y + h}, 4: {w, 0, 0, -h, x, y + h},
		5: {0, -h, -w, 0, x + w, y + h}, 6: {0, -h, w, 0, x, y + h}, 7: {0, h, w, 0, x, y}, 8: {0, h, -w, 0, x + w, y},
	}
	v, ok := m[o]
	if !ok {
		v = [6]float64{w, 0, 0, h, x, y}
	}
	return fmt.Sprintf("%.3f %.3f %.3f %.3f %.3f %.3f cm", v[0], v[1], v[2], v[3], v[4], v[5])
}

var winAnsi = map[rune]byte{'€': 128, '‚': 130, 'ƒ': 131, '„': 132, '…': 133, '†': 134, 'ˆ': 136, '‰': 137, 'Š': 138, '‹': 139, 'Œ': 140, 'Ž': 142, '‘': 145, '’': 146, '“': 147, '”': 148, '•': 149, '–': 150, '—': 151, '™': 153, 'š': 154, '›': 155, 'œ': 156, 'ž': 158, 'Ÿ': 159}

func pdfStr(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, r := range s {
		c, ok := winAnsi[r]
		if !ok {
			if r < 32 || r > 255 {
				c = '?'
			} else {
				c = byte(r)
			}
		}
		if c == '(' || c == ')' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	b.WriteByte(')')
	return b.String()
}

func utf16Str(s string) string {
	b := []byte{0xFE, 0xFF}
	for _, r := range s {
		if r > 0xFFFF {
			r = '?'
		}
		b = append(b, byte(r>>8), byte(r))
	}
	return fmt.Sprintf("<%X>", b)
}

func writePDF(path string, pages []magPage, by map[int]*Item, o magOpts, prog func(int)) (converted, missing int, err error) {
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	p := &pdfW{f: f, w: bufio.NewWriterSize(f, 1<<20)}
	p.printf("%%PDF-1.7\n%%\xE2\xE3\xCF\xD3\n")
	cat, tree, f1, f2, gs := p.reserve(), p.reserve(), p.reserve(), p.reserve(), p.reserve()
	imgs := map[int]pdfImg{}
	bg := color.Color(color.White)
	if o.Dark {
		bg = color.RGBA{13, 18, 32, 255}
	}
	bad := map[int]bool{}
	var kids []int
	for _, pg := range pages {
		var c bytes.Buffer
		res := ""
		fill := "1 1 1 rg"
		if pg.Dark {
			fill = "0.051 0.071 0.125 rg"
		}
		fmt.Fprintf(&c, "%s 0 0 %.2f %.2f re f\n", fill, pg.W, pg.H)
		for _, b := range pg.Boxes {
			if app.stop.Load() {
				return 0, 0, errors.New("Création arrêtée.")
			}
			im, ok := imgs[b.ID]
			if !ok && !bad[b.ID] {
				var good bool
				im, good, err = p.image(by[b.ID], bg)
				if p.err != nil {
					return 0, 0, p.err
				}
				if err != nil {
					err = nil
					missing++
					bad[b.ID] = true
				} else {
					imgs[b.ID] = im
					if !good {
						converted++
					}
				}
				prog(len(imgs) + missing)
			}
			if bad[b.ID] {
				continue
			}
			x, y, w, h := b.X, pg.H-b.Y-b.H, b.W, b.H
			fmt.Fprintf(&c, "q %.3f %.3f %.3f %.3f re W n\n", x, y, w, h)
			if r := im.ratio; b.Crop { // remplir la case
				if r > w/h {
					nw := h * r
					x, w = x-(nw-w)/2, nw
				} else {
					nh := w / r
					y, h = y-(nh-h)/2, nh
				}
			} else if r > w/h { // écart d'arrondi : on ne déforme jamais
				nh := w / r
				y, h = y+(h-nh)/2, nh
			} else {
				nw := h * r
				x, w = x+(w-nw)/2, nw
			}
			fmt.Fprintf(&c, "%s /I%d Do Q\n", matrix(im.orient, x, y, w, h), im.obj)
			res += fmt.Sprintf("/I%d %d 0 R", im.obj, im.obj)
		}
		if pg.Shade {
			for i := 0; i < 24; i++ { // voile progressif
				fmt.Fprintf(&c, "q /G gs 0 0 0 rg 0 0 %.2f %.2f re f Q\n", pg.W, pg.H*0.46*float64(24-i)/24)
			}
		}
		for _, t := range pg.Texts {
			col := map[bool][2]string{false: {"0.08 0.10 0.16 rg", "0.36 0.40 0.48 rg"}, true: {"0.91 0.93 0.96 rg", "0.60 0.64 0.74 rg"}}[pg.Dark][min(t.Tone, 1)]
			if t.Tone == 2 {
				col = "1 1 1 rg"
			}
			fn := "F1"
			if t.Bold {
				fn = "F2"
			}
			fmt.Fprintf(&c, "BT %s /%s %.2f Tf %.2f %.2f Td %s Tj ET\n", col, fn, t.Size, t.X, pg.H-t.Y, pdfStr(t.S))
		}
		n, k := p.reserve(), p.reserve()
		p.stream(n, "/Filter/FlateDecode", deflate(c.Bytes()))
		p.begin(k)
		extra := ""
		if o.Slides {
			extra = "/Dur 6/Trans<</Type/Trans/S/Fade/D 0.8>>"
		}
		p.printf("<</Type/Page/Parent %d 0 R/MediaBox[0 0 %.2f %.2f]/Contents %d 0 R/Resources<</Font<</F1 %d 0 R/F2 %d 0 R>>/ExtGState<</G %d 0 R>>/XObject<<%s>>>>%s>>\nendobj\n", tree, pg.W, pg.H, n, f1, f2, gs, res, extra)
		kids = append(kids, k)
	}
	for n, s := range map[int]string{f1: "Helvetica", f2: "Helvetica-Bold"} {
		p.begin(n)
		p.printf("<</Type/Font/Subtype/Type1/BaseFont/%s/Encoding/WinAnsiEncoding>>\nendobj\n", s)
	}
	p.begin(gs)
	p.printf("<</Type/ExtGState/ca 0.055>>\nendobj\n")
	p.begin(tree)
	p.printf("<</Type/Pages/Count %d/Kids[", len(kids))
	for _, k := range kids {
		p.printf("%d 0 R ", k)
	}
	p.printf("]>>\nendobj\n")
	p.begin(cat)
	view := "/PageLayout/TwoPageRight/PageMode/UseNone"
	if o.Slides {
		view = "/PageLayout/SinglePage/PageMode/FullScreen/ViewerPreferences<</NonFullScreenPageMode/UseNone>>"
	}
	p.printf("<</Type/Catalog/Pages %d 0 R%s>>\nendobj\n", tree, view)
	info := p.reserve()
	p.begin(info)
	p.printf("<</Title%s/Producer(ChronoClasseur)>>\nendobj\n", utf16Str(o.Title))
	at := p.pos
	p.printf("xref\n0 %d\n0000000000 65535 f \n", len(p.off)+1)
	for _, x := range p.off {
		p.printf("%010d 00000 n \n", x)
	}
	p.printf("trailer\n<</Size %d/Root %d 0 R/Info %d 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(p.off)+1, cat, info, at)
	if p.err == nil {
		p.err = p.w.Flush()
	}
	return converted, missing, p.err
}

func magItems(ids []int) ([]*Item, map[int]*Item) {
	want := map[int]bool{}
	for _, i := range ids {
		want[i] = true
	}
	app.RLock()
	defer app.RUnlock()
	var l []*Item
	by := map[int]*Item{}
	dup := map[int]bool{}
	for _, it := range app.items {
		if it.Dup > 0 && want[it.ID] {
			if dup[it.Dup] {
				continue // une copie identique ne paraît qu'une fois
			}
			dup[it.Dup] = true
		}
		if want[it.ID] && it.Kind == "photo" && !it.Cloud && it.Size > 0 && !strings.EqualFold(filepath.Ext(it.Name), ".svg") {
			l = append(l, it)
			by[it.ID] = it
		}
	}
	sort.SliceStable(l, func(a, b int) bool { return l[a].CU < l[b].CU })
	return l, by
}

// magDir : sur le disque des photos, jamais ailleurs, et ignoré par les analyses suivantes.
func magDir() (string, error) {
	base := picturesDir()
	app.RLock()
	fs := app.src.folders
	app.RUnlock()
	for _, f := range fs {
		if !systemVolume(f) {
			base = filepath.VolumeName(f) + string(filepath.Separator)
			if filepath.VolumeName(f) == "" {
				base = f
			}
			break
		}
	}
	d := filepath.Join(base, "ChronoClasseur - magazines")
	if e := os.MkdirAll(d, 0o755); e != nil {
		return "", fmt.Errorf("Impossible d'écrire sur ce disque : %v", e)
	}
	return d, saveJSON(d, marker, map[string]string{"app": "magazines"})
}

func makeMagazine(o magOpts) {
	defer app.busy.Store(false)
	app.stop.Store(false)
	const txt = "Création du magazine"
	l, by := magItems(o.IDs)
	setProg("mag", txt, 0, int64(len(l)))
	fail := func(e error) { setProg("error", e.Error(), 0, 0) }
	if len(l) == 0 {
		fail(errors.New("Aucune photo à mettre dans le magazine."))
		return
	}
	dir, e := magDir()
	if e != nil {
		fail(e)
		return
	}
	pages := layout(l, o)
	name := clean(o.Title)
	if strings.TrimSpace(o.Title) == "" {
		name = clean(spanFR(l))
	}
	p := filepath.Join(dir, name+".pdf")
	for i := 2; fileExists(p); i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (%d).pdf", name, i))
	}
	conv, miss, e := writePDF(p+".tmp", pages, by, o, func(n int) { setProg("mag", txt, int64(n), int64(len(l))) })
	if e == nil {
		e = os.Rename(p+".tmp", p)
	}
	if e != nil {
		os.Remove(p + ".tmp")
		fail(e)
		return
	}
	st, _ := os.Stat(p)
	msg := fmt.Sprintf("Magazine créé : %d photos, %d pages, %s", len(l)-miss, len(pages), human(st.Size()))
	if conv > 0 {
		msg += fmt.Sprintf(" · %d photos HEIC ou RAW converties", conv)
	}
	if miss > 0 {
		msg += fmt.Sprintf(" · %d photos illisibles laissées de côté", miss)
	}
	app.Lock()
	app.magPath = p
	app.mags++
	app.Unlock()
	logEvent("magazine", filepath.Base(p)+" : "+msg)
	setProg("done", msg, 0, 0)
}
