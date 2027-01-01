package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- Mémoire des métadonnées, protégée entre l'analyse et l'interface ----------

var cacheMu sync.RWMutex

func cacheGet(k string) (cacheEnt, bool) {
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	e, ok := app.cache[k]
	return e, ok
}

func cacheEdit(k string, f func(*cacheEnt)) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	e := app.cache[k]
	f(&e)
	app.cache[k] = e
}

func fresh(e cacheEnt, it *Item) bool { return e.Size == it.Size && e.MT == it.mtime.UnixNano() }

// ---------- Index : la liste des fichiers de la dernière analyse d'une source ----------

type fileRec struct {
	Root   int
	Rel    string
	Size   int64
	MT, BT int64
	Cloud  bool
	Kind   string
}

type index struct {
	When   time.Time
	Visual bool
	All    bool
	Files  []fileRec
	Side   map[string][3]float64 // fiches Google : racine|dossier|nom -> secondes, latitude, longitude
}

// sourceKey désigne un ensemble de dossiers, sans tenir compte de la lettre du disque analysé.
func sourceKey(folders []string) string {
	vol := filepath.VolumeName(storeFor(folders))
	var k []string
	for _, f := range folders {
		f = filepath.Clean(f)
		if strings.EqualFold(filepath.VolumeName(f), vol) {
			f = pkey(f)
		}
		k = append(k, strings.ToLower(f))
	}
	sort.Strings(k)
	return strings.Join(k, "|")
}

func indexPath(dir string, folders []string) string {
	h := sha256.Sum256([]byte(sourceKey(folders)))
	return filepath.Join(dir, "index-"+hex.EncodeToString(h[:6])+".gob.gz")
}

func sortedFolders(f []string) []string {
	o := append([]string{}, f...)
	sort.Slice(o, func(a, b int) bool { return strings.ToLower(pkey(o[a])) < strings.ToLower(pkey(o[b])) })
	return o
}

func loadIndex(dir string, folders []string) *index {
	f, e := os.Open(indexPath(dir, folders))
	if e != nil {
		return nil
	}
	defer f.Close()
	z, e := gzip.NewReader(f)
	if e != nil {
		return nil
	}
	var x index
	if gob.NewDecoder(z).Decode(&x) != nil {
		return nil
	}
	return &x
}

func rootOf(roots []string, p string) (int, string) {
	best, rel := -1, ""
	for i, r := range roots {
		if q, e := filepath.Rel(r, p); e == nil && filepath.IsLocal(q) && (best < 0 || len(q) < len(rel)) {
			best, rel = i, q
		}
	}
	return best, rel
}

// saveIndex enregistre l'état courant, pour pouvoir le rouvrir sans relire le disque.
func saveIndex() {
	app.RLock()
	s := app.src
	items := app.items
	app.RUnlock()
	if storeDir == "" || len(s.folders) == 0 {
		return
	}
	roots := sortedFolders(s.folders)
	x := index{When: s.when, Visual: s.visual, All: s.all, Side: map[string][3]float64{}}
	for _, it := range items {
		i, rel := rootOf(roots, it.path)
		if i < 0 {
			continue
		}
		var bt int64
		if !it.btime.IsZero() {
			bt = it.btime.UnixNano()
		}
		x.Files = append(x.Files, fileRec{i, rel, it.Size, it.mtime.UnixNano(), bt, it.Cloud, it.Kind})
	}
	for k, t := range s.side {
		d, n, _ := strings.Cut(k, "\x00")
		if i, rel := rootOf(roots, d); i >= 0 {
			x.Side[fmt.Sprintf("%d\x00%s\x00%s", i, rel, n)] = [3]float64{float64(t.t.Unix()), t.lat, t.lon}
		}
	}
	p := indexPath(storeDir, s.folders)
	f, e := os.Create(p + ".tmp")
	if e != nil {
		return
	}
	z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	e = gob.NewEncoder(z).Encode(x)
	if e2 := z.Close(); e == nil {
		e = e2
	}
	if e2 := f.Close(); e == nil {
		e = e2
	}
	if e == nil {
		os.Rename(p+".tmp", p)
	}
}

// listFromIndex reconstruit la liste des fichiers sans parcourir le disque.
func listFromIndex(x *index, folders []string) ([]*Item, map[string]*takeout) {
	roots := sortedFolders(folders)
	var items []*Item
	for _, r := range x.Files {
		if r.Root >= len(roots) || !filepath.IsLocal(r.Rel) {
			continue
		}
		p := filepath.Join(roots[r.Root], r.Rel)
		it := &Item{ID: len(items) + 1, Name: filepath.Base(p), Dir: filepath.Dir(p), Size: r.Size, Kind: r.Kind, Cloud: r.Cloud, path: p, mtime: time.Unix(0, r.MT), loc: time.Local}
		if r.BT != 0 {
			it.btime = time.Unix(0, r.BT)
		}
		items = append(items, it)
	}
	side := map[string]*takeout{}
	for k, v := range x.Side {
		q := strings.SplitN(k, "\x00", 3)
		if i := atoi(q[0]); len(q) == 3 && i < len(roots) {
			side[filepath.Join(roots[i], q[1])+"\x00"+q[2]] = &takeout{t: time.Unix(int64(v[0]), 0), lat: v[1], lon: v[2]}
		}
	}
	return items, side
}

// compare marque ce qui a changé depuis la dernière analyse.
func compare(old *index, items []*Item, folders []string) (c changes) {
	if old == nil {
		return
	}
	roots := sortedFolders(folders)
	was := map[string]fileRec{}
	for _, r := range old.Files {
		if r.Root < len(roots) {
			was[filepath.Join(roots[r.Root], r.Rel)] = r
		}
	}
	type id struct {
		n  string
		s  int64
		mt int64
	}
	var fresh []*Item
	for _, it := range items {
		it.Chg = ""
		r, ok := was[it.path]
		switch {
		case !ok:
			fresh = append(fresh, it)
		case r.Size != it.Size || r.MT != it.mtime.UnixNano():
			it.Chg = "c"
			c.Changed++
		}
		delete(was, it.path)
	}
	fresh = c.renamed(fresh, was)
	gone := map[id][]string{}
	for p, r := range was {
		k := id{strings.ToLower(filepath.Base(p)), r.Size, r.MT}
		gone[k] = append(gone[k], p)
	}
	for _, it := range fresh {
		k := id{strings.ToLower(it.Name), it.Size, it.mtime.UnixNano()}
		if l := gone[k]; len(l) > 0 {
			it.Chg = "m"
			it.From = l[0]
			gone[k] = l[1:]
			c.Moved++
			followFile(l[0], it.path)
			continue
		}
		it.Chg = "n"
		c.Added++
	}
	for _, l := range gone {
		c.Gone = append(c.Gone, l...)
	}
	sort.Strings(c.Gone)
	c.Since = old.When.Format("2006-01-02T15:04:05")
	return
}

type changes struct {
	Since   string   `json:"since"`
	Added   int      `json:"added"`
	Changed int      `json:"changed"`
	Moved   int      `json:"moved"`
	Gone    []string `json:"gone"`
}

// followFile fait suivre au nouveau chemin ce qui avait été inscrit à la main : date, album, extraits.
func followFile(from, to string) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	a, b := pkey(from), pkey(to)
	if d := app.manual[a]; d != "" && app.manual[b] == "" {
		app.manual[b] = d
	}
	if t := app.titles[a]; t != "" && app.titles[b] == "" {
		app.titles[b] = t
	}
	if r, ok := app.places[a]; ok {
		if _, has := app.places[b]; !has {
			app.places[b] = r
		}
	}
	for j := range app.clips {
		if app.clips[j].Key == a {
			app.clips[j].Key = b
		}
	}
}

// renamed reconnaît un fichier renommé : même taille et même date au centième de microseconde, sans ambiguïté.
func (c *changes) renamed(fresh []*Item, was map[string]fileRec) (rest []*Item) {
	type id struct{ s, mt int64 }
	lost, found := map[id][]string{}, map[id]int{}
	for p, r := range was {
		k := id{r.Size, r.MT}
		lost[k] = append(lost[k], p)
	}
	for _, it := range fresh {
		found[id{it.Size, it.mtime.UnixNano()}]++
	}
	for _, it := range fresh {
		k := id{it.Size, it.mtime.UnixNano()}
		if l := lost[k]; len(l) == 1 && found[k] == 1 && it.Size > 0 && strings.EqualFold(filepath.Ext(l[0]), filepath.Ext(it.path)) {
			it.Chg, it.From = "m", l[0]
			c.Moved++
			followFile(l[0], it.path)
			delete(was, l[0])
			continue
		}
		rest = append(rest, it)
	}
	return
}

// brief dit ce qui vient de changer, sans les zéros.
func (c changes) brief() string {
	var p []string
	for _, x := range []struct {
		n    int
		a, b string
	}{{c.Added, "nouveau", "nouveaux"}, {c.Changed, "modifié", "modifiés"}, {c.Moved, "renommé ou déplacé", "renommés ou déplacés"}, {len(c.Gone), "disparu", "disparus"}} {
		if x.n == 1 {
			p = append(p, "1 "+x.a)
		} else if x.n > 1 {
			p = append(p, fmt.Sprintf("%d %s", x.n, x.b))
		}
	}
	return strings.Join(p, ", ")
}

func (c changes) text() string {
	if c.Since == "" {
		return ""
	}
	if c.Added+c.Changed+c.Moved+len(c.Gone) == 0 {
		return " · aucun changement depuis la dernière fois"
	}
	return fmt.Sprintf(" · depuis la dernière fois : %d nouveaux, %d modifiés, %d déplacés, %d disparus", c.Added, c.Changed, c.Moved, len(c.Gone))
}

// ---------- Registre des sources et historique ----------

type srcRec struct {
	Key     string   `json:"key"`
	Folders []string `json:"folders"` // tels que choisis, sans lettre pour le disque analysé
	When    string   `json:"when"`
	Files   int      `json:"files"`
	Sure    int      `json:"sure"`
	Check   int      `json:"check"`
	Dups    int      `json:"dups"`
	Size    int64    `json:"size"`
}
type event struct {
	When string `json:"when"`
	Kind string `json:"kind"` // analyse, raccourcis, suppression, correction
	Text string `json:"text"`
}
type registry_ struct {
	Sources []srcRec `json:"sources"`
	Events  []event  `json:"events"`
}

var regMu sync.Mutex

func nowText() string { return time.Now().Format("2006-01-02T15:04:05") }

func editRegistry(f func(*registry_)) {
	if storeDir == "" {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	var r registry_
	loadJSON(storeDir, "historique.json", &r)
	f(&r)
	if n := len(r.Events); n > 1000 {
		r.Events = r.Events[n-1000:]
	}
	saveJSON(storeDir, "historique.json", r)
}

func logEvent(kind, text string) {
	editRegistry(func(r *registry_) { r.Events = append(r.Events, event{nowText(), kind, text}) })
}

func recordSource(folders []string, items []*Item, text string) {
	s := srcRec{Key: sourceKey(folders), When: nowText(), Files: len(items)}
	for _, f := range sortedFolders(folders) {
		s.Folders = append(s.Folders, pkey(filepath.Clean(f)))
	}
	seen := map[int]bool{}
	for _, it := range items {
		s.Size += it.Size
		if it.Level == lvSure {
			s.Sure++
		} else if it.Level == lvCheck {
			s.Check++
		}
		if it.Dup > 0 {
			if seen[it.Dup] {
				s.Dups++
			}
			seen[it.Dup] = true
		}
	}
	editRegistry(func(r *registry_) {
		out := r.Sources[:0]
		for _, o := range r.Sources {
			if o.Key != s.Key {
				out = append(out, o)
			}
		}
		r.Sources = append(out, s)
		r.Events = append(r.Events, event{s.When, "analyse", strings.Join(s.Folders, ", ") + " : " + text})
	})
}

type knownSrc struct {
	Reachable bool     `json:"reachable"`
	Exact     *srcRec  `json:"exact"`
	Parent    *srcRec  `json:"parent"` // une analyse plus large qui contient déjà ce dossier
	Use       []string `json:"use"`    // dossiers à employer pour cette analyse plus large
	Store     string   `json:"store"`
	Events    []event  `json:"events"`
}

// lookup dit si une source a déjà été analysée, d'après ce qui est écrit sur son propre disque.
func lookup(folders []string) knownSrc {
	k := knownSrc{Reachable: true, Events: []event{}}
	for _, f := range folders {
		if st, e := os.Stat(f); e != nil || !st.IsDir() {
			k.Reachable = false
			return k
		}
	}
	if len(folders) == 0 {
		return k
	}
	dir := storeFor(folders)
	var r registry_
	if loadJSON(dir, "historique.json", &r) != nil {
		return k
	}
	k.Store = dir
	for i := len(r.Events) - 1; i >= 0 && len(k.Events) < 200; i-- {
		k.Events = append(k.Events, r.Events[i])
	}
	key := sourceKey(folders)
	for i := range r.Sources {
		if s := &r.Sources[i]; s.Key == key {
			if _, e := os.Stat(indexPath(dir, folders)); e == nil {
				k.Exact = s
			}
		}
	}
	if k.Exact == nil && len(folders) == 1 {
		p := pkey(filepath.Clean(folders[0]))
		for i := range r.Sources {
			s := &r.Sources[i]
			if len(s.Folders) != 1 {
				continue
			}
			if q, e := filepath.Rel(strings.ToLower(s.Folders[0]), strings.ToLower(p)); e == nil && q != "." && filepath.IsLocal(q) && (k.Parent == nil || s.When > k.Parent.When) {
				full := filepath.VolumeName(folders[0]) + s.Folders[0]
				if _, e := os.Stat(indexPath(dir, []string{full})); e == nil {
					k.Parent, k.Use = s, []string{full}
				}
			}
		}
	}
	return k
}
