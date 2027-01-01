package main

import (
	"errors"
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"
)

// Look résume l'apparence d'une image ; il est gardé en mémoire d'une analyse à l'autre.
type Look struct {
	Hash  [4]uint64 // contours
	Color [48]uint8 // couleurs moyennes, grille 4 × 4
	Sharp float64   // netteté
	Ratio float64
	OK    bool // assez de détails pour être comparée
	Done  bool
}

func lookAt(im image.Image) Look {
	l := Look{Done: true, Ratio: float64(im.Bounds().Dx()) / float64(max(im.Bounds().Dy(), 1))}
	l.Hash, l.OK = dhash(im)
	c := image.NewRGBA(image.Rect(0, 0, 4, 4))
	draw.BiLinear.Scale(c, c.Bounds(), im, im.Bounds(), draw.Src, nil)
	for i := 0; i < 16; i++ {
		copy(l.Color[i*3:], c.Pix[i*4:i*4+3])
	}
	const n = 200
	g := image.NewGray(image.Rect(0, 0, n, n))
	draw.ApproxBiLinear.Scale(g, g.Bounds(), im, im.Bounds(), draw.Src, nil)
	var s, s2 float64
	for y := 1; y < n-1; y++ {
		for x := 1; x < n-1; x++ {
			i := y*n + x
			v := float64(4*int(g.Pix[i]) - int(g.Pix[i-1]) - int(g.Pix[i+1]) - int(g.Pix[i-n]) - int(g.Pix[i+n]))
			s += v
			s2 += v * v
		}
	}
	k := float64((n - 2) * (n - 2))
	l.Sharp = s2/k - (s/k)*(s/k)
	return l
}

func colorGap(a, b *Look) float64 {
	d := 0
	for i := range a.Color {
		x := int(a.Color[i]) - int(b.Color[i])
		if x < 0 {
			x = -x
		}
		d += x
	}
	return float64(d) / float64(len(a.Color))
}

// lookAll examine chaque photo une seule fois ; les résultats sont réutilisés ensuite.
func lookAll(items []*Item, known bool) {
	var todo []*Item
	for _, it := range items {
		if it.Kind != "photo" && it.Kind != "video" || it.Cloud || it.Size == 0 {
			continue
		}
		if e, ok := cacheGet(pkey(it.path)); ok && e.Look.Done && fresh(e, it) {
			it.look = e.Look
			continue
		}
		if !known {
			todo = append(todo, it)
		}
	}
	const txt = "Comparaison des images"
	if len(todo) > 0 {
		setProg("visual", txt, 0, int64(len(todo)))
	}
	var n atomic.Int64
	parallel(len(todo), func(i int) {
		if app.stop.Load() || app.skipV.Load() {
			return
		}
		it := todo[i]
		im, err := makeThumb(it)
		if err != nil {
			err = errors.New("sans aperçu")
			if b := thumbFor(it, 320); b != nil {
				im, err = decodeOriented(b)
			}
		}
		l := Look{Done: true}
		if err == nil {
			l = lookAt(im)
		}
		it.look = l
		if e, ok := cacheGet(pkey(it.path)); ok && fresh(e, it) {
			cacheEdit(pkey(it.path), func(e *cacheEnt) { e.Look = l })
		}
		if k := n.Add(1); k%20 == 0 {
			setProg("visual", txt, k, int64(len(todo)))
		}
	})
}

const (
	nearVersion = "v" // même image : autre taille, autre qualité, copie sans métadonnées
	nearShot    = "s" // prises très semblables, à quelques instants d'intervalle
)

const maxHash = 18 // sur 256 : deux images sans rapport sont vers 128

// sameLength : deux versions d'une vidéo ont la même durée, à une poussière près.
func sameLength(a, b *Item) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind != "video" {
		return true
	}
	x, y := seconds(a.Dur), seconds(b.Dur)
	return x >= 1 && y >= 1 && math.Abs(x-y) <= 0.4+0.01*max(x, y)
}

// seconds lit une durée telle qu'ExifTool l'écrit : « 24.00 s » ou « 0:01:24 ».
func seconds(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "(approx)"))
	if v, ok := strings.CutSuffix(s, " s"); ok {
		f, _ := strconv.ParseFloat(v, 64)
		return f
	}
	t := 0.0
	for _, p := range strings.Split(s, ":") {
		f, e := strconv.ParseFloat(p, 64)
		if e != nil {
			return 0
		}
		t = t*60 + f
	}
	return t
}

func sameImage(a, b *Look) bool {
	r := a.Ratio / b.Ratio
	return r > 0.97 && r < 1.03 && hamming(a.Hash, b.Hash) <= maxHash && colorGap(a, b) <= 7
}

func sameShot(a, b *Item) bool {
	x, y := &a.look, &b.look
	r := x.Ratio / y.Ratio
	return r > 0.97 && r < 1.03 && absD(a.created.Sub(b.created)) <= 2*time.Minute && hamming(x.Hash, y.Hash) <= 60 && colorGap(x, y) <= 16
}

// findNear forme les groupes de photos presque pareilles. Les copies identiques sont
// traitées à part : une seule de chaque participe ici.
func findNear(items []*Item) {
	var l []*Item
	dup := map[int]bool{}
	for _, it := range items {
		it.Near, it.NearKind, it.Best = 0, "", false
		if !it.look.OK || it.Dup > 0 && dup[it.Dup] {
			continue
		}
		if it.Dup > 0 {
			dup[it.Dup] = true
		}
		l = append(l, it)
	}
	// 1. Versions d'une même image, où qu'elles soient.
	up := make([]int, len(l))
	for i := range up {
		up[i] = i
	}
	var mu sync.Mutex
	root := func(i int) int {
		for up[i] != i {
			up[i] = up[up[i]]
			i = up[i]
		}
		return i
	}
	type edge struct {
		a, b int
		d    float64
	}
	var edges []edge
	parallel(len(l), func(i int) {
		if app.stop.Load() {
			return
		}
		a := &l[i].look
		for j := i + 1; j < len(l); j++ {
			if h := hamming(a.Hash, l[j].look.Hash); h <= maxHash && sameLength(l[i], l[j]) && sameImage(a, &l[j].look) && !distinctShots(l[i], l[j]) {
				mu.Lock()
				edges = append(edges, edge{i, j, float64(h) + colorGap(a, &l[j].look)})
				mu.Unlock()
			}
		}
	})
	sort.Slice(edges, func(x, y int) bool {
		if edges[x].d != edges[y].d {
			return edges[x].d < edges[y].d
		}
		return edges[x].a < edges[y].a || edges[x].a == edges[y].a && edges[x].b < edges[y].b
	})
	// Un groupe ne contient jamais deux déclenchements différents, même reliés par une copie :
	// chaque copie rejoint d'abord la prise qui lui ressemble le plus.
	shot := map[int]*Item{}
	for i, it := range l {
		if captured(it) {
			shot[i] = it
		}
	}
	for _, e := range edges {
		x, y := root(e.a), root(e.b)
		if x == y || shot[x] != nil && shot[y] != nil && distinctShots(shot[x], shot[y]) {
			continue
		}
		if x > y {
			x, y = y, x
		}
		up[y] = x
		if shot[x] == nil {
			shot[x] = shot[y]
		}
	}
	sets := map[int][]*Item{}
	for i, it := range l {
		sets[root(i)] = append(sets[root(i)], it)
	}
	n := 0
	mark := func(g []*Item, k string) {
		n++
		for _, it := range g {
			it.Near, it.NearKind = n, k
		}
		pickBest(g)
	}
	var single []*Item
	for i := range l {
		g := sets[i]
		if len(g) > 1 {
			mark(g, nearVersion)
		} else if len(g) == 1 {
			if it := g[0]; it.Kind == "photo" && it.Conf >= 60 && it.Prec <= pSec {
				single = append(single, it)
			}
		}
	}
	// 2. Prises semblables : comparées à la première du groupe, pour ne pas dériver.
	sort.SliceStable(single, func(a, b int) bool { return single[a].created.Before(single[b].created) })
	used := map[*Item]bool{}
	for i, a := range single {
		if used[a] {
			continue
		}
		g := []*Item{a}
		for _, b := range single[i+1:] {
			if b.created.Sub(a.created) > 2*time.Minute {
				break
			}
			if !used[b] && sameShot(a, b) {
				g = append(g, b)
			}
		}
		if len(g) > 1 {
			for _, x := range g {
				used[x] = true
			}
			mark(g, nearShot)
		}
	}
}

// distinctShots : deux déclenchements séparés du même sujet ne sont pas deux versions d'une image.
func distinctShots(a, b *Item) bool {
	if a.Kind == "video" && (a.Device == "") != (b.Device == "") {
		return false // une copie convertie perd souvent l'appareil et reçoit la date de conversion
	}
	return captured(a) && captured(b) && absD(a.created.Sub(b.created)) >= time.Second
}

func captured(x *Item) bool {
	if x.Kind == "video" { // une caméra fixe filme des vidéos semblables : la date les distingue
		return x.Conf >= 40 && x.Prec <= pSec
	}
	return x.Device != "" && len(x.cands) > 0 && strings.HasPrefix(x.cands[0].Label, "EXIF : date de prise de vue")
}

func pixels(it *Item) int {
	w, h, _ := strings.Cut(it.Dims, " × ")
	a, _ := strconv.Atoi(w)
	b, _ := strconv.Atoi(h)
	return a * b
}

// pickBest propose le fichier à garder : le plus grand et le mieux documenté pour des versions,
// le plus net pour des prises semblables.
func pickBest(g []*Item) {
	score := func(it *Item) float64 {
		s := 0.0
		if it.Device != "" {
			s += 3
		}
		s += float64(it.Level) * 0.5
		if reShared.MatchString(it.Origin) {
			s -= 1
		}
		if it.NearKind == nearShot {
			return s + math.Log2(it.look.Sharp+1)*2 + math.Log2(float64(pixels(it)+1))
		}
		// Une conversion en PNG ou en BMP pèse plus lourd sans contenir plus de détails.
		if x := strings.ToLower(filepath.Ext(it.Name)); x == ".png" || x == ".bmp" || x == ".tif" || x == ".tiff" {
			s -= 0.5
		} else {
			s += math.Log2(float64(it.Size)/float64(pixels(it)+1)+1) * 0.8
		}
		return s + math.Log2(float64(pixels(it)+1))*4
	}
	best := g[0]
	for _, it := range g {
		it.Best = false
		if score(it) > score(best) {
			best = it
		}
	}
	best.Best = true
}

// regroup met les groupes à jour après une suppression.
func regroup(items []*Item) {
	m := map[int][]*Item{}
	for _, it := range items {
		if it.Near > 0 {
			m[it.Near] = append(m[it.Near], it)
		}
	}
	for _, g := range m {
		if len(g) < 2 {
			g[0].Near, g[0].NearKind, g[0].Best = 0, "", false
			continue
		}
		pickBest(g)
	}
}

// stillThere : le fichier à garder existe toujours, inchangé depuis l'analyse, et se laisse lire.
func stillThere(it *Item) error {
	st, e := os.Stat(it.path)
	if e != nil {
		return errors.New("la photo à garder est introuvable")
	}
	if st.Size() != it.Size || !st.ModTime().Equal(it.mtime) {
		return errors.New("la photo à garder a changé depuis l'analyse")
	}
	f, e := os.Open(it.path)
	if e != nil {
		return errors.New("la photo à garder est illisible")
	}
	defer f.Close()
	b := make([]byte, 1)
	if _, e = f.Read(b); e != nil {
		return errors.New("la photo à garder est illisible")
	}
	return nil
}
