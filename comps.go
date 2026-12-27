package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Comp est une compilation : une suite d'extraits, dans l'ordre choisi. Rien n'est copié.
type Comp struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Clips []int  `json:"clips"`
	When  string `json:"when"`
}

func saveComps() {
	if storeDir == "" {
		return
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	saveJSON(storeDir, "compilations.json", app.comps)
}

func putComp(c Comp) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errors.New("Donnez un nom à la compilation.")
	}
	if len(c.Clips) == 0 {
		return errors.New("Choisissez au moins un extrait.")
	}
	c.Name, c.When = clean(c.Name), nowText()
	cacheMu.Lock()
	top, done := 0, false
	for i, o := range app.comps {
		top = max(top, o.ID)
		if c.ID != 0 && o.ID == c.ID {
			app.comps[i], done = c, true
		}
	}
	if !done {
		c.ID = top + 1
		app.comps = append(app.comps, c)
	}
	cacheMu.Unlock()
	saveComps()
	return nil
}

func dropComp(id int) {
	cacheMu.Lock()
	out := []Comp{}
	for _, c := range app.comps {
		if c.ID != id {
			out = append(out, c)
		}
	}
	app.comps = out
	cacheMu.Unlock()
	saveComps()
}

func compsNow() []Comp {
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	return append([]Comp{}, app.comps...)
}

// compPlay prépare une compilation demandée par un raccourci, à partir des notes gardées sur le disque.
func compPlay(dir string, id int) ([]playReq, string, error) {
	try := []string{dir}
	for _, v := range volumes() {
		try = append(try, v+pkey(dir))
	}
	for _, d := range try {
		var cs []Comp
		var cl []Clip
		if loadJSON(d, "compilations.json", &cs) != nil || loadJSON(d, "extraits.json", &cl) != nil {
			continue
		}
		by := map[int]Clip{}
		for _, c := range cl {
			by[c.ID] = c
		}
		for _, c := range cs {
			if c.ID != id {
				continue
			}
			var out []playReq
			for _, n := range c.Clips {
				if x, ok := by[n]; ok {
					out = append(out, playReq{Path: filepath.VolumeName(d) + x.Key, S: x.S, E: x.E, Name: x.Name})
				}
			}
			if len(out) > 0 {
				return out, c.Name, nil
			}
		}
	}
	return nil, "", errors.New("Compilation introuvable. Si le disque est chiffré ou débranché, déverrouillez-le d'abord.")
}

func parseComp(a []string) (string, int, bool) {
	if len(a) < 3 || a[0] != "--compilation" {
		return "", 0, false
	}
	n, e := strconv.Atoi(a[2])
	return a[1], n, e == nil
}

func fileExists(p string) bool { _, e := os.Stat(p); return e == nil }
