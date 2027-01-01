package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Une place choisie à la main : le fichier est montré et classé à côté d'un autre,
// dans un autre groupe. Sa vraie date et le fichier original ne changent pas.
type placeRec struct {
	Pos float64 `json:"pos"`           // même échelle que CU, en millisecondes
	PC  string  `json:"pc"`            // heure du voisin, pour le nom des raccourcis
	Was string  `json:"was,omitempty"` // album d'avant, pour pouvoir revenir
}

func (it *Item) at() float64 {
	if it.Pos != 0 {
		return it.Pos
	}
	return float64(it.CU)
}

func byPlace(items []*Item) []*Item {
	s := append([]*Item{}, items...)
	sort.SliceStable(s, func(a, b int) bool { return s[a].at() < s[b].at() })
	return s
}

// ownDates : les fichiers qui sont là par leur date. Ils donnent ses dates au groupe.
func ownDates(g []*Item) []*Item {
	var o []*Item
	for _, it := range g {
		if it.Pos == 0 {
			o = append(o, it)
		}
	}
	if len(o) == 0 {
		return g
	}
	return o
}

type placeAsk struct {
	ID    int
	Pos   float64 // 0 : revenir à sa date
	PC    string
	Title string
}

func setPlaces(l []placeAsk) int {
	want := map[int]placeAsk{}
	for _, a := range l {
		if a.Title = strings.TrimSpace(a.Title); a.Title != "" {
			a.Title = clean(a.Title)
		}
		if len(a.PC) != 19 || math.IsNaN(a.Pos) || math.IsInf(a.Pos, 0) {
			a.Pos = 0
		}
		want[a.ID] = a
	}
	n := 0
	app.Lock()
	cacheMu.Lock()
	for _, it := range app.items {
		a, ok := want[it.ID]
		if !ok {
			continue
		}
		k := pkey(it.path)
		if a.Pos == 0 {
			delete(app.places, k)
			it.Pos, it.PC, it.Was = 0, "", ""
		} else {
			r, had := app.places[k]
			if !had {
				r.Was = it.Title
			}
			r.Pos, r.PC = a.Pos, a.PC
			app.places[k] = r
			it.Pos, it.PC, it.Was = r.Pos, r.PC, r.Was
		}
		if it.Title = a.Title; a.Title == "" {
			delete(app.titles, k)
		} else {
			app.titles[k] = a.Title
		}
		n++
	}
	cacheMu.Unlock()
	app.rev++
	app.Unlock()
	saveTitles()
	savePlaces()
	logEvent("place", fmt.Sprintf("%d fichiers changés de groupe", n))
	return n
}

func savePlaces() {
	if storeDir == "" {
		return
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	saveJSON(storeDir, "places.json", app.places)
}

// shiftPlaces : quand la date d'un fichier est corrigée, ceux qu'on avait placés à côté le suivent.
// Appelée avec app verrouillé.
func shiftPlaces(was map[*Item]int64) (moved bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	for _, p := range app.items {
		if p.Pos == 0 {
			continue
		}
		var near *Item
		best := 1000.0
		for it, cu := range was {
			if d := math.Abs(p.Pos - float64(cu)); it != p && it.Pos == 0 && d < best {
				near, best = it, d
			}
		}
		if near == nil || near.CU == was[near] {
			continue
		}
		p.Pos += float64(near.CU - was[near])
		p.PC = near.C
		app.places[pkey(p.path)] = placeRec{p.Pos, p.PC, p.Was}
		moved = true
	}
	return
}

var soon struct {
	sync.Mutex
	t *time.Timer
}

// linkSoon refait les raccourcis déjà créés, quelques secondes après le dernier changement.
func linkSoon() {
	soon.Lock()
	defer soon.Unlock()
	if soon.t != nil {
		soon.t.Stop()
	}
	soon.t = time.AfterFunc(2500*time.Millisecond, func() {
		if conf.Dest == "" || readManifest(conf.Dest) == nil {
			return
		}
		if !app.busy.CompareAndSwap(false, true) {
			linkSoon()
			return
		}
		buildLinks(linkOpts{Dest: conf.Dest, Trees: conf.Trees, Gap: conf.Gap, Strict: conf.Strict, quiet: true})
	})
}
