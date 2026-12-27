package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Clip est un extrait virtuel : un début et une fin notés à côté de la vidéo, sans rien copier.
type Clip struct {
	ID   int     `json:"id"`
	Key  string  `json:"key"` // vidéo, sans lettre de lecteur
	S    float64 `json:"s"`
	E    float64 `json:"e"`
	Name string  `json:"name"`
	When string  `json:"when"`
	Item int     `json:"item"` // fichier correspondant dans l'analyse ouverte
}

func saveClips() {
	if storeDir == "" {
		return
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	saveJSON(storeDir, "extraits.json", app.clips)
}

// clipsNow relie chaque extrait à sa vidéo dans l'analyse ouverte.
func clipsNow(items []*Item) []Clip {
	by := map[string]int{}
	for _, it := range items {
		if it.Kind == "video" || it.Kind == "audio" {
			by[pkey(it.path)] = it.ID
		}
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	out := []Clip{}
	for _, c := range app.clips {
		if c.Item = by[c.Key]; c.Item != 0 {
			out = append(out, c)
		}
	}
	return out
}

func putClip(c Clip) (int, error) {
	it := byID(c.Item)
	if it == nil || it.Kind != "video" && it.Kind != "audio" {
		return 0, errors.New("Vidéo introuvable.")
	}
	if c.S < 0 || c.E-c.S < 0.2 || c.E > 1e6 {
		return 0, errors.New("La fin de l'extrait doit être après son début.")
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = stemOf(it.Name)
		if it.Title != "" {
			c.Name = it.Title
		}
	}
	c.Name, c.Key, c.When = clean(c.Name), pkey(it.path), nowText()
	cacheMu.Lock()
	top := 0
	for i, o := range app.clips {
		top = max(top, o.ID)
		if c.ID != 0 && o.ID == c.ID {
			app.clips[i] = c
			cacheMu.Unlock()
			saveClips()
			return c.ID, nil
		}
	}
	c.ID = top + 1
	app.clips = append(app.clips, c)
	cacheMu.Unlock()
	saveClips()
	return c.ID, nil
}

func dropClip(id int) {
	cacheMu.Lock()
	out := []Clip{}
	for _, c := range app.clips {
		if c.ID != id {
			out = append(out, c)
		}
	}
	app.clips = out
	cacheMu.Unlock()
	saveClips()
}

func clock(s float64) string {
	n := int(s + 0.5)
	if n >= 3600 {
		return fmt.Sprintf("%dh%02dm%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%dm%02d", n/60, n%60)
}

type clipLink struct {
	name string
	it   *Item
	c    Clip
}

func clipLinks(items []*Item) (out []clipLink) {
	by := map[int]*Item{}
	for _, it := range items {
		by[it.ID] = it
	}
	l := clipsNow(items)
	sort.SliceStable(l, func(a, b int) bool {
		x, y := by[l[a].Item], by[l[b].Item]
		return x.CU < y.CU || x.CU == y.CU && l[a].S < l[b].S
	})
	for _, c := range l {
		it := by[c.Item]
		out = append(out, clipLink{fmt.Sprintf("%s - %s (%s à %s).lnk", stamp(it, it.created, it.Prec), c.Name, clock(c.S), clock(c.E)), it, c})
	}
	return
}

// ---------- Ouverture d'un raccourci d'extrait ----------

type playReq struct {
	Path string  `json:"path"`
	S    float64 `json:"s"`
	E    float64 `json:"e"`
	Name string  `json:"name"`
}

func parsePlay(a []string) (p playReq, ok bool) {
	if len(a) < 4 || a[0] != "--extrait" {
		return
	}
	p.Path = a[1]
	var e1, e2 error
	p.S, e1 = strconv.ParseFloat(a[2], 64)
	p.E, e2 = strconv.ParseFloat(a[3], 64)
	if len(a) > 4 {
		p.Name = a[4]
	}
	return p, e1 == nil && e2 == nil && p.E > p.S
}

// setPlay prépare la lecture ; si la lettre du disque a changé, la vidéo est cherchée sur les autres disques.
func setPlay(name string, l []playReq) error {
	var its []*Item
	var ps []playReq
	var last error
	for _, p := range l {
		it, e := openPlay(&p)
		if e != nil {
			last = e
			continue
		}
		it.ID = -1 - len(its)
		its = append(its, it)
		ps = append(ps, p)
	}
	if len(its) == 0 {
		return last
	}
	app.Lock()
	app.play, app.playList, app.playName = its, ps, name
	app.playN++
	app.Unlock()
	return nil
}

func openPlay(p *playReq) (*Item, error) {
	k := kinds[strings.ToLower(filepath.Ext(p.Path))]
	if k != "video" && k != "audio" {
		return nil, errors.New("Ce fichier n'est pas une vidéo.")
	}
	st, e := os.Stat(p.Path)
	if e != nil {
		for _, v := range volumes() {
			if s, e2 := os.Stat(v + pkey(p.Path)); e2 == nil {
				p.Path, st, e = v+pkey(p.Path), s, nil
				break
			}
		}
	}
	if e != nil {
		return nil, errors.New("Vidéo introuvable. Si le disque est chiffré ou débranché, déverrouillez-le d'abord.")
	}
	if p.Name == "" {
		p.Name = stemOf(p.Path)
	}
	it := &Item{Name: filepath.Base(p.Path), Dir: filepath.Dir(p.Path), Kind: k, Size: st.Size(), path: p.Path, mtime: st.ModTime(), created: st.ModTime(), loc: time.Local, Title: p.Name, Level: lvSure}
	it.C = wall(it.created)
	return it, nil
}

// forwardPlay confie la lecture à la fenêtre déjà ouverte.
type playMsg struct {
	Name string    `json:"name"`
	List []playReq `json:"list"`
}

// askedPlay lit la demande d'un raccourci d'extrait ou de compilation.
func askedPlay(a []string) (m playMsg, asked bool, err error) {
	if p, ok := parsePlay(a); ok {
		return playMsg{p.Name, []playReq{p}}, true, nil
	}
	if d, n, ok := parseComp(a); ok {
		m.List, m.Name, err = compPlay(d, n)
		return m, true, err
	}
	return
}

func forwardPlay(host, tok string, p playMsg) string {
	b, _ := json.Marshal(p)
	q, _ := http.NewRequest("POST", "http://"+host+"/api/play", bytes.NewReader(b))
	q.Header.Set("X-Cle", tok)
	c := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	r, e := c.Do(q)
	if e != nil {
		return e.Error()
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		var j struct{ Error string }
		json.NewDecoder(r.Body).Decode(&j)
		return j.Error
	}
	return ""
}

func (l *linker) makeClip(link, target string, c *Clip, desc string, t time.Time) error {
	return l.makeApp(link, []string{"--extrait", target, fmt.Sprintf("%.2f", c.S), fmt.Sprintf("%.2f", c.E), c.Name}, desc, t)
}
