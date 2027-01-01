package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type linkRec struct {
	Rel string `json:"r"`
	To  string `json:"t"` // cible, sans lettre de lecteur
	At  int64  `json:"a"`
}
type manifest struct {
	App   string    `json:"app"`
	Src   string    `json:"src,omitempty"` // dossiers analysés
	Vol   string    `json:"vol"`           // lettre du disque au moment de la création
	Links []linkRec `json:"links"`
}

var moisFR = []string{"", "janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}

var english = map[string]string{"0 - Dates à vérifier": "0 - Dates to check", "1 - Par date de création": "1 - By creation date", "2 - Créés en même temps": "2 - Created together", "3 - Modifiés en même temps": "3 - Modified together",
	"4 - Par appareil": "4 - By device", "5 - Par lieu": "5 - By place", "6 - Par auteur": "6 - By author", "00 - Mes albums": "00 - My albums", "0 - Dates déduites": "0 - Deduced dates", "(déduite)": "(deduced)", "(placé ici)": "(placed here)", "Fiable": "Reliable", "Déduite": "Deduced", "À vérifier": "To check", "(à vérifier)": "(to check)", "7 - Doublons": "7 - Duplicates", "8 - Même série": "8 - Same series", "9 - Même source": "9 - Same source", "Probablement ": "Probably ", "10 - Presque pareilles": "10 - Nearly identical", "Même image": "Same image", "Prises semblables": "Similar shots", "À garder": "Keep", "11 - Extraits vidéo": "11 - Video clips", "12 - Compilations": "12 - Compilations", "Pays inconnu": "Unknown country", "Liste complète.csv": "Full list.csv",
	" au ": " to ", " à ": " to ", "%s (%d fichiers)": "%s (%d files)", "Copie %d": "Copy %d", "Créé le ": "Created ", "Classement par date (raccourcis)": "Sorted by date (shortcuts)",
	"janvier": "January", "février": "February", "mars": "March", "avril": "April", "mai": "May", "juin": "June", "juillet": "July", "août": "August", "septembre": "September", "octobre": "October", "novembre": "November", "décembre": "December"}

// L traduit les noms écrits sur le disque selon la langue choisie.
func L(s string) string {
	if v := english[s]; conf.Lang == "en" && v != "" {
		return v
	}
	return s
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, s)
	s = strings.Trim(s, " .")
	if r := []rune(s); len(r) > 70 {
		s = strings.TrimSpace(string(r[:70]))
	}
	if s == "" {
		s = "Sans nom"
	}
	return s
}

// stamp : la date en tête du nom, suivie d'une mention quand elle n'est pas fiable.
func stamp(it *Item, t time.Time, prec int) string {
	s := dateText(t, prec)
	switch it.Level {
	case lvDeduced:
		s += " " + L("(déduite)")
	case lvCheck:
		s += " " + L("(à vérifier)")
	}
	return s
}

// placeStamp : un fichier placé à la main se range à côté de son voisin, et son nom le dit.
func placeStamp(it *Item) string {
	if it.Pos != 0 {
		if t, e := time.Parse("2006-01-02T15:04:05", it.PC); e == nil {
			return dateText(t, pSec) + " " + L("(placé ici)")
		}
	}
	return stamp(it, it.created, it.Prec)
}

func dateText(t time.Time, prec int) string {
	switch prec {
	case pSec:
		return t.Format("2006-01-02 15h04m05")
	case pMin:
		return t.Format("2006-01-02 15h04")
	case pDay:
		return t.Format("2006-01-02")
	case pMonth:
		return t.Format("2006-01")
	}
	return t.Format("2006")
}

func srcName(it *Item) string {
	if s, ok := strings.CutPrefix(it.Source, "Probablement "); ok {
		return L("Probablement ") + s
	}
	return it.Source
}

func linkName(it *Item, pre string) string {
	n := clean(it.Name)
	if r := []rune(it.Name); len(r) > 70 {
		e := filepath.Ext(it.Name)
		n = clean(string(r[:60])) + "…" + clean(e)
		n = strings.Replace(n, "…-", "…", 1)
	}
	return pre + " - " + n + ".lnk"
}

func placeName(it *Item) string {
	if it.City != "" {
		return it.City
	}
	return it.Country
}

// chunks regroupe les fichiers dont l'écart avec le précédent ne dépasse pas gap.
func chunks(items []*Item, key func(*Item) int64, gap time.Duration) (out [][]*Item) {
	s := append([]*Item{}, items...)
	sort.SliceStable(s, func(a, b int) bool { return key(s[a]) < key(s[b]) })
	for i, it := range s {
		if i == 0 || key(it)-key(s[i-1]) > gap.Milliseconds() {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], it)
	}
	return
}

// groupTitle : g donne les dates et le lieu, n est le nombre total de fichiers du groupe.
func groupTitle(g []*Item, wallOf func(*Item) string, n int) string {
	t := sameTitle(g)
	if t == "" {
		return groupDates(g, wallOf, n)
	}
	a, _ := time.Parse("2006-01-02T15:04:05", wallOf(g[0]))
	return clean(a.Format("2006-01-02 15h04")) + " - " + t
}

func groupDates(g []*Item, wallOf func(*Item) string, n int) string {
	a, _ := time.Parse("2006-01-02T15:04:05", wallOf(g[0]))
	b, _ := time.Parse("2006-01-02T15:04:05", wallOf(g[len(g)-1]))
	s := a.Format("2006-01-02 15h04")
	if b.Format("2006-01-02") != a.Format("2006-01-02") {
		s += L(" au ") + b.Format("2006-01-02 15h04")
	} else if b.Format("1504") != a.Format("1504") {
		s += L(" à ") + b.Format("15h04")
	}
	cnt := map[string]int{}
	best := ""
	for _, it := range g {
		if p := placeName(it); p != "" {
			cnt[p]++
			if cnt[p] > cnt[best] || best == "" {
				best = p
			}
		}
	}
	if best != "" {
		s += " - " + best
	}
	return clean(fmt.Sprintf(L("%s (%d fichiers)"), s, n))
}

type linkOpts struct {
	Dest   string          `json:"dest"`
	Trees  map[string]bool `json:"trees"`
	Gap    int             `json:"gap"`
	Strict bool            `json:"strict"` // seules les dates fiables entrent dans les classements par date
	quiet  bool
}

func buildLinks(o linkOpts) {
	defer app.busy.Store(false)
	app.stop.Store(false)
	fail := func(e error) { setProg("error", e.Error(), 0, 0) }
	app.RLock()
	items := append([]*Item{}, app.items...)
	from := app.src.folders
	app.RUnlock()
	if !filepath.IsAbs(o.Dest) || filepath.Dir(o.Dest) == filepath.Clean(o.Dest) {
		fail(errors.New("Choisissez un répertoire, pas la racine d'un disque."))
		return
	}
	if e := os.MkdirAll(o.Dest, 0o755); e != nil {
		fail(fmt.Errorf("Impossible de créer le répertoire : %v", e))
		return
	}
	old := readManifest(o.Dest)
	if old == nil {
		if l, _ := os.ReadDir(o.Dest); len(l) > 0 {
			fail(errors.New("Ce répertoire contient déjà d'autres fichiers. Choisissez un répertoire vide ou nouveau."))
			return
		}
		old = &manifest{}
	}
	adopted := adoptRenames(o.Dest, old, items)
	titled := numberTitles(items)
	name := func(it *Item, pre string) string {
		if t := titled[it.ID]; t != "" {
			return pre + " - " + t + ".lnk"
		}
		return linkName(it, pre)
	}
	gap := time.Duration(max(o.Gap, 1)) * time.Minute
	type job struct {
		rel  string
		it   *Item
		at   time.Time
		clip *Clip
		comp *Comp
	}
	var jobs []job
	used := map[string]bool{}
	add := func(dir, name string, it *Item, at time.Time) {
		rel := filepath.Join(dir, name)
		for i := 2; used[strings.ToLower(rel)]; i++ {
			rel = filepath.Join(dir, strings.TrimSuffix(name, ".lnk")+fmt.Sprintf(" (%d).lnk", i))
		}
		used[strings.ToLower(rel)] = true
		jobs = append(jobs, job{rel, it, at, nil, nil})
	}
	var sure []*Item
	floor := lvDeduced
	if o.Strict {
		floor = lvSure
	}
	for _, it := range items {
		if it.Level >= floor {
			sure = append(sure, it)
		}
	}
	for _, it := range items {
		nm := name(it, stamp(it, it.created, it.Prec))
		if o.Trees["date"] && it.Level >= floor {
			y := it.created.Format("2006")
			d := filepath.Join(L("1 - Par date de création"), y)
			if it.Prec < pYear {
				d = filepath.Join(d, fmt.Sprintf("%s-%02d %s", y, it.created.Month(), L(moisFR[it.created.Month()])))
			}
			add(d, nm, it, it.created)
		}
		if it.Title != "" {
			add(filepath.Join(L("00 - Mes albums"), it.Title), name(it, placeStamp(it)), it, it.created)
		}
		if o.Trees["check"] && o.Strict && it.Level == lvDeduced {
			add(filepath.Join(L("0 - Dates déduites"), it.created.Format("2006")), nm, it, it.created)
		}
		if o.Trees["check"] && it.Level == lvCheck {
			add(L("0 - Dates à vérifier"), nm, it, it.created)
		}
		if o.Trees["device"] && it.Device != "" {
			add(filepath.Join(L("4 - Par appareil"), clean(it.Device)), nm, it, it.created)
		}
		if o.Trees["place"] && placeName(it) != "" {
			c := it.Country
			if c == "" {
				c = L("Pays inconnu")
			}
			add(filepath.Join(L("5 - Par lieu"), clean(c), clean(placeName(it))), nm, it, it.created)
		}
		if o.Trees["author"] && it.Author != "" {
			add(filepath.Join(L("6 - Par auteur"), clean(it.Author)), nm, it, it.created)
		}
	}
	if o.Trees["moments"] {
		var s []*Item
		for _, it := range items {
			if it.Pos != 0 || it.Level >= floor && it.Prec <= pMin {
				s = append(s, it)
			}
		}
		for _, g := range chunks(byPlace(s), func(i *Item) int64 { return int64(i.at()) }, gap) {
			if len(g) < 2 {
				continue
			}
			own := ownDates(g)
			when := func(i *Item) string {
				if i.Pos != 0 {
					return i.PC
				}
				return i.C
			}
			d := filepath.Join(L("2 - Créés en même temps"), when(own[0])[:4], groupTitle(own, when, len(g)))
			for _, it := range g {
				add(d, name(it, placeStamp(it)), it, it.created)
			}
		}
	}
	if o.Trees["modified"] {
		for _, g := range chunks(items, func(i *Item) int64 { return i.MU }, gap) {
			if len(g) < 2 {
				continue
			}
			m0 := time.UnixMilli(g[0].MU)
			d := filepath.Join(L("3 - Modifiés en même temps"), m0.Format("2006"), groupTitle(g, func(i *Item) string { return i.M }, len(g)))
			for _, it := range g {
				t := time.UnixMilli(it.MU)
				add(d, name(it, strings.Replace(it.M, "T", " ", 1)[:10]+" "+t.In(it.loc).Format("15h04m05")), it, t)
			}
		}
	}
	if o.Trees["dups"] {
		gs := map[int][]*Item{}
		for _, it := range items {
			if it.Dup > 0 {
				gs[it.Dup] = append(gs[it.Dup], it)
			}
		}
		for n, g := range gs {
			for i, it := range g {
				add(filepath.Join(L("7 - Doublons"), fmt.Sprintf("%05d - %s", n, clean(g[0].Name))), name(it, fmt.Sprintf(L("Copie %d"), i+1)), it, it.created)
			}
		}
	}
	if o.Trees["source"] {
		for _, it := range items {
			if it.Source != "" {
				add(filepath.Join(L("9 - Même source"), clean(srcName(it))), name(it, stamp(it, it.created, it.Prec)), it, it.created)
			}
		}
	}
	if o.Trees["series"] {
		gs := map[int][]*Item{}
		var order []int
		for _, it := range items {
			if it.Series > 0 && it.Level >= floor {
				if gs[it.Series] == nil {
					order = append(order, it.Series)
				}
				gs[it.Series] = append(gs[it.Series], it)
			}
		}
		for _, n := range order {
			g := gs[n]
			if len(g) < 2 {
				continue
			}
			d := filepath.Join(L("8 - Même série"), g[0].created.Format("2006"), seriesTitle(g))
			for _, it := range g {
				add(d, name(it, stamp(it, it.created, it.Prec)), it, it.created)
			}
		}
	}
	if o.Trees["near"] {
		gs := map[int][]*Item{}
		for _, it := range items {
			if it.Near > 0 {
				gs[it.Near] = append(gs[it.Near], it)
			}
		}
		for n, g := range gs {
			k := L("Même image")
			if g[0].NearKind == nearShot {
				k = L("Prises semblables")
			}
			title := g[0].Name
			for _, it := range g {
				if it.Best {
					title = it.Name
				}
			}
			for _, it := range g {
				pre := stamp(it, it.created, it.Prec)
				if it.Best {
					pre = L("À garder") + " - " + pre
				}
				add(filepath.Join(L("10 - Presque pareilles"), k, fmt.Sprintf("%05d - %s", n, clean(title))), name(it, pre), it, it.created)
			}
		}
	}
	if o.Trees["clips"] {
		for _, x := range clipLinks(items) {
			add(L("11 - Extraits vidéo"), x.name, x.it, x.it.created)
			c := x.c
			jobs[len(jobs)-1].clip = &c
		}
		have := map[int]*Item{}
		by := map[int]*Item{}
		for _, it := range items {
			by[it.ID] = it
		}
		for _, c := range clipsNow(items) {
			have[c.ID] = by[c.Item]
		}
		for _, c := range compsNow() {
			for _, n := range c.Clips {
				if it := have[n]; it != nil {
					add(L("12 - Compilations"), c.Name+".lnk", it, it.created)
					jobs[len(jobs)-1].comp = &c
					break
				}
			}
		}
	}
	have := map[string]linkRec{}
	for _, l := range old.Links {
		have[strings.ToLower(l.Rel)] = l
	}
	// Retire d'abord les anciens raccourcis qui n'ont plus leur place (seulement ceux créés par l'application).
	var keep []linkRec
	want := map[string]bool{}
	for _, j := range jobs {
		want[strings.ToLower(j.rel)] = true
	}
	for _, l := range old.Links {
		if !want[strings.ToLower(l.Rel)] {
			dropLink(o.Dest, l.Rel)
		}
	}
	const txt = "Création des raccourcis"
	setProg("links", txt, 0, int64(len(jobs)))
	var n, bad atomic.Int64
	var mu sync.Mutex
	var firstErr error
	ch := make(chan job, 64)
	var wg sync.WaitGroup
	for w := 0; w < max(1, min(4, runtime.NumCPU())); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lk, le := newLinker()
			if le == nil {
				defer lk.close()
			}
			for j := range ch {
				if app.stop.Load() {
					continue
				}
				rec := linkRec{j.rel, pkey(j.it.path), j.at.UnixMilli()}
				if j.comp != nil {
					rec.To = fmt.Sprintf("compilation\x00%d", j.comp.ID)
				} else if j.clip != nil {
					rec.To += fmt.Sprintf("\x00%.2f\x00%.2f", j.clip.S, j.clip.E)
				}
				if j.comp != nil || j.clip != nil {
					rec.To += "\x00" + appName // ces raccourcis ouvrent l'application : ils changent avec son nom
				}
				full := filepath.Join(o.Dest, j.rel)
				h, ok := have[strings.ToLower(j.rel)]
				if ok && old.Vol == filepath.VolumeName(o.Dest) && h.To == rec.To && h.At == rec.At {
					if _, e := os.Lstat(full); e == nil && sameVolumeAsBefore(o.Dest, j.it.path) {
						mu.Lock()
						keep = append(keep, rec)
						mu.Unlock()
						n.Add(1)
						continue
					}
				}
				e := le
				if e == nil {
					e = os.MkdirAll(filepath.Dir(full), 0o755)
				}
				if e == nil {
					if j.comp != nil {
						e = lk.makeApp(full, []string{"--compilation", storeDir, strconv.Itoa(j.comp.ID)}, j.comp.Name, j.at)
					} else if j.clip != nil {
						e = lk.makeClip(full, j.it.path, j.clip, describe(j.it), j.at)
					} else {
						e = lk.make(full, j.it.path, describe(j.it), j.at)
					}
				}
				mu.Lock()
				if e != nil {
					bad.Add(1)
					if firstErr == nil {
						firstErr = e
					}
				} else {
					keep = append(keep, rec)
				}
				mu.Unlock()
				if k := n.Add(1); k%50 == 0 {
					setProg("links", txt, k, int64(len(jobs)))
				}
			}
		}()
	}
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	wg.Wait()
	sort.Slice(keep, func(a, b int) bool { return keep[a].Rel < keep[b].Rel })
	if e := writeManifest(o.Dest, &manifest{App: appName, Src: srcKey(from), Vol: filepath.VolumeName(o.Dest), Links: keep}); e != nil {
		fail(fmt.Errorf("Raccourcis créés, mais le registre n'a pas pu être enregistré : %v", e))
		return
	}
	writeCSV(filepath.Join(o.Dest, L("Liste complète.csv")), items)
	msg := fmt.Sprintf("%d raccourcis en place dans « %s »", len(keep), o.Dest)
	if app.stop.Load() {
		msg = "Arrêté : " + msg
	}
	if adopted > 0 {
		msg += fmt.Sprintf(" · %d dossiers renommés repris", adopted)
	}
	if !o.quiet {
		app.Lock()
		app.links++
		app.Unlock()
		logEvent("raccourcis", msg)
	}
	if bad.Load() > 0 {
		msg += fmt.Sprintf(" · %d n'ont pas pu être créés (%v)", bad.Load(), firstErr)
	}
	setProg("done", msg, 0, 0)
}

// Si la cible est sur le même disque, le chemin relatif du raccourci suffit.
func sameVolumeAsBefore(dest, target string) bool {
	return strings.EqualFold(filepath.VolumeName(dest), filepath.VolumeName(target))
}

func describe(it *Item) string {
	s := L("Créé le ") + strings.Replace(it.C, "T", " ", 1)
	for _, x := range []string{it.Device, placeName(it), it.Author} {
		if x != "" {
			s += " · " + x
		}
	}
	if r := []rune(s); len(r) > 250 {
		s = string(r[:250])
	}
	return s
}

func dropLink(dest, rel string) {
	p := filepath.Join(dest, rel)
	if filepath.Ext(p) != ".lnk" || !filepath.IsLocal(rel) {
		return
	}
	os.Remove(p)
	for d := filepath.Dir(p); len(d) > len(filepath.Clean(dest)); d = filepath.Dir(d) {
		if os.Remove(d) != nil { // échoue si le dossier n'est pas vide
			break
		}
	}
}

func readManifest(dest string) *manifest {
	var m manifest
	if loadJSON(dest, marker, &m) != nil && loadJSON(dest, oldMarker, &m) != nil || m.App != appName && m.App != oldName {
		return nil
	}
	return &m
}
func writeManifest(dest string, m *manifest) error {
	e := saveJSON(dest, marker, m)
	if e == nil {
		os.Remove(filepath.Join(dest, oldMarker))
	}
	return e
}

// ---------- Export ----------

func writeCSV(p string, items []*Item) error {
	f, e := os.Create(p)
	if e != nil {
		return e
	}
	defer f.Close()
	f.WriteString("\ufeff")
	w := csv.NewWriter(f)
	w.Comma = ';'
	w.UseCRLF = true
	safe := func(s string) string {
		if s != "" && strings.ContainsRune("=+-@\t", rune(s[0])) {
			return "'" + s
		}
		return s
	}
	head := []string{"Créé le", "Fiabilité", "D'après", "Modifié le", "Nom", "Dossier", "Type", "Appareil", "Numéro de série", "Objectif", "Ville", "Région", "Pays", "Latitude", "Longitude", "Auteur", "Personnes", "Logiciel", "Provenance", "Dimensions", "Durée", "Taille (octets)", "Groupe de doublons", "Album", "Remarques"}
	if conf.Lang == "en" {
		head = strings.Split("Created;Reliability;Based on;Modified;Name;Folder;Type;Device;Serial number;Lens;City;Region;Country;Latitude;Longitude;Author;People;Software;Origin;Dimensions;Duration;Size (bytes);Duplicate group;Album;Notes", ";")
	}
	w.Write(head)
	for _, it := range items {
		dup := ""
		if it.Dup > 0 {
			dup = strconv.Itoa(it.Dup)
		}
		r := []string{strings.Replace(it.C, "T", " ", 1), L(levelName(it.Level)), it.Src, strings.Replace(it.M, "T", " ", 1), safe(it.Name), it.Dir, it.Kind, safe(it.Device), safe(it.Serial), safe(it.Lens), safe(it.City), safe(it.Region), safe(it.Country), it.Lat, it.Lon, safe(it.Author), safe(it.People), safe(it.Soft), it.Origin, it.Dims, it.Dur, strconv.FormatInt(it.Size, 10), dup, safe(it.Title), strings.Join(it.Warn, " | ")}
		w.Write(r)
	}
	w.Flush()
	return w.Error()
}

// ---------- Suppression des doublons ----------

// sameBytes compare deux fichiers en entier, octet par octet.
func sameBytes(a, b string) (bool, error) {
	fa, e := os.Open(a)
	if e != nil {
		return false, e
	}
	defer fa.Close()
	fb, e := os.Open(b)
	if e != nil {
		return false, e
	}
	defer fb.Close()
	sa, e1 := fa.Stat()
	sb, e2 := fb.Stat()
	if e1 != nil || e2 != nil {
		return false, errors.New("fichier illisible")
	}
	if os.SameFile(sa, sb) {
		return false, errors.New("les deux chemins mènent au même fichier")
	}
	if sa.Size() != sb.Size() {
		return false, nil
	}
	ba, bb := make([]byte, 1<<20), make([]byte, 1<<20)
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		if ea == io.EOF || ea == io.ErrUnexpectedEOF {
			if eb != io.EOF && eb != io.ErrUnexpectedEOF {
				return false, nil
			}
			return true, nil
		}
		if ea != nil {
			return false, ea
		}
		if eb != nil {
			return false, eb
		}
	}
}

// linkTo trouve le raccourci d'un fichier dans le répertoire créé ; un album passe avant les autres dossiers.
func linkTo(it *Item, dest string) string {
	m := readManifest(dest)
	if it == nil || m == nil {
		return ""
	}
	best, k := "", pkey(it.path)
	for _, l := range m.Links {
		if l.To == k && (best == "" || l.Rel < best) && fileExists(filepath.Join(dest, l.Rel)) {
			best = l.Rel
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(dest, best)
}

// deleteDups supprime des fichiers choisis. Sauf choix fait à la main (free), une copie vérifiée doit rester.
func deleteDups(ids []int, near, permanent, free bool, dest string) {
	grp := func(it *Item) int {
		if near {
			return it.Near
		}
		return it.Dup
	}
	defer app.busy.Store(false)
	app.stop.Store(false)
	kill := map[int]bool{}
	for _, i := range ids {
		kill[i] = true
	}
	app.RLock()
	groups := map[int][]*Item{}
	var todo []*Item
	for _, it := range app.items {
		if free {
			if kill[it.ID] {
				todo = append(todo, it)
			}
		} else if grp(it) > 0 {
			groups[grp(it)] = append(groups[grp(it)], it)
			if kill[it.ID] {
				todo = append(todo, it)
			}
		}
	}
	app.RUnlock()
	const txt = "Vérification puis suppression"
	setProg("delete", txt, 0, int64(len(todo)))
	gone := map[int]bool{}
	goneKey := map[string]bool{}
	var freed int64
	var errs []string
	var log [][]string
	for n, it := range todo {
		if app.stop.Load() {
			break
		}
		// Il faut une copie conservée, encore présente et rigoureusement identique.
		var kept *Item
		var why error = errors.New("aucune copie à conserver dans ce groupe")
		if free {
			if why = stillThere(it); why == nil {
				kept = &Item{}
			}
		}
		for _, o := range groups[grp(it)] {
			if kill[o.ID] {
				continue
			}
			if near {
				if e := stillThere(o); e != nil {
					why = e
					continue
				}
				kept = o
				break
			}
			same, e := sameBytes(it.path, o.path)
			if e != nil {
				why = e
			} else if !same {
				why = errors.New("le contenu n'est plus identique")
			} else {
				kept = o
				break
			}
		}
		if kept == nil {
			errs = append(errs, it.Name+" : "+why.Error())
		} else {
			var e error
			if permanent {
				e = os.Remove(it.path)
			} else {
				e = recycle(it.path)
			}
			if e != nil {
				errs = append(errs, it.Name+" : "+e.Error())
			} else {
				gone[it.ID] = true
				goneKey[pkey(it.path)] = true
				freed += it.Size
				how := "Corbeille"
				if permanent {
					how = "Définitive"
				}
				log = append(log, []string{time.Now().Format("2006-01-02 15:04:05"), how, it.path, kept.path})
			}
		}
		setProg("delete", txt, int64(n+1), int64(len(todo)))
	}
	// Retire aussi leurs raccourcis dans le répertoire de destination.
	links := 0
	if m := readManifest(dest); dest != "" && m != nil {
		var keep []linkRec
		for _, l := range m.Links {
			if v, _, _ := strings.Cut(l.To, "\x00"); goneKey[v] {
				dropLink(dest, l.Rel)
				links++
			} else {
				keep = append(keep, l)
			}
		}
		m.Links = keep
		if e := writeManifest(dest, m); e != nil {
			errs = append(errs, "registre des raccourcis : "+e.Error())
		}
	}
	app.Lock()
	var rest []*Item
	cnt := map[int]int{}
	for _, it := range app.items {
		if !gone[it.ID] {
			rest = append(rest, it)
			cnt[it.Dup]++
		}
	}
	for _, it := range rest {
		if it.Dup > 0 && cnt[it.Dup] < 2 {
			c := *it
			c.Dup = 0
			*it = c
		}
	}
	regroup(rest)
	app.items = rest
	app.rev++
	app.Unlock()
	appendLog(log)
	saveIndex()
	if len(gone) > 0 {
		logEvent("suppression", fmt.Sprintf("%d fichiers supprimés (%s)", len(gone), human(freed)))
	}
	if readManifest(dest) != nil {
		writeCSV(filepath.Join(dest, L("Liste complète.csv")), rest)
	}
	recordDups()
	msg := fmt.Sprintf("%d fichiers supprimés (%s libérés), avec %d raccourcis", len(gone), human(freed), links)
	if len(gone) == 1 {
		msg = fmt.Sprintf("1 fichier supprimé (%s libérés), avec %d raccourcis", human(freed), links)
	}
	if len(errs) > 0 {
		msg += fmt.Sprintf(" · %d conservés par prudence — %s", len(errs), strings.Join(errs[:min(3, len(errs))], " ; "))
	}
	setProg("done", msg, 0, 0)
}

func human(n int64) string {
	f := float64(n)
	for _, u := range []string{"o", "Ko", "Mo", "Go"} {
		if f < 1024 {
			return strings.Replace(fmt.Sprintf("%.1f %s", f, u), ".", ",", 1)
		}
		f /= 1024
	}
	return strings.Replace(fmt.Sprintf("%.1f To", f), ".", ",", 1)
}

// recordDups garde la liste des doublons sur le disque analysé.
func recordDups() {
	if storeDir == "" {
		return
	}
	app.RLock()
	var d []*Item
	for _, it := range app.items {
		if it.Dup > 0 {
			d = append(d, it)
		}
	}
	app.RUnlock()
	sort.SliceStable(d, func(a, b int) bool { return d[a].Dup < d[b].Dup })
	writeCSV(filepath.Join(storeDir, "Doublons.csv"), d)
}

func appendLog(rows [][]string) {
	if storeDir == "" || len(rows) == 0 {
		return
	}
	p := filepath.Join(storeDir, "Suppressions.csv")
	_, e := os.Stat(p)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Comma = ';'
	if e != nil {
		f.WriteString("\ufeff")
		w.Write([]string{"Date", "Suppression", "Fichier supprimé", "Copie conservée"})
	}
	w.WriteAll(rows)
}
