package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Item struct {
	ID      int      `json:"id"`
	Name    string   `json:"n"`
	Dir     string   `json:"d"`
	Size    int64    `json:"s"`
	Kind    string   `json:"k"` // photo video audio doc autre
	C       string   `json:"c"` // création, heure du lieu
	CU      int64    `json:"cu"`
	Prec    int      `json:"p"`
	Conf    int      `json:"q"`
	Src     string   `json:"src"`
	Warn    []string `json:"w,omitempty"`
	M       string   `json:"m"`
	MU      int64    `json:"mu"`
	MSrc    string   `json:"msrc"`
	Edited  bool     `json:"ed,omitempty"`
	Device  string   `json:"dev,omitempty"`
	Serial  string   `json:"ser,omitempty"`
	Lens    string   `json:"lens,omitempty"`
	Soft    string   `json:"soft,omitempty"`
	Author  string   `json:"by,omitempty"`
	People  string   `json:"ppl,omitempty"`
	City    string   `json:"city,omitempty"`
	Region  string   `json:"reg,omitempty"`
	Country string   `json:"ctry,omitempty"`
	CtryEN  string   `json:"ce,omitempty"`
	Lat     string   `json:"lat,omitempty"`
	Lon     string   `json:"lon,omitempty"`
	Origin  string   `json:"org,omitempty"`
	Dims    string   `json:"dim,omitempty"`
	Expo    string   `json:"expo,omitempty"`
	Dur     string   `json:"dur,omitempty"`
	Dup     int      `json:"dup,omitempty"`
	Cloud   bool     `json:"cloud,omitempty"`

	Guess    string  `json:"guess,omitempty"`
	Source   string  `json:"srcd,omitempty"`
	Series   int     `json:"ser2,omitempty"`
	Level    int     `json:"lv"`
	Chg      string  `json:"chg,omitempty"` // n nouveau, c modifié, m déplacé
	From     string  `json:"from,omitempty"`
	Title    string  `json:"ti,omitempty"`
	Pos      float64 `json:"pos,omitempty"` // place choisie à la main dans un autre groupe
	PC       string  `json:"pc,omitempty"`
	Was      string  `json:"was,omitempty"`
	Near     int     `json:"near,omitempty"`
	NearKind string  `json:"nk,omitempty"`
	Best     bool    `json:"best,omitempty"`

	checks       []check
	seq, yes, no int
	rewritten    bool

	ids          [][2]string
	enc, artist  string
	path         string
	mtime, btime time.Time
	created      time.Time
	loc          *time.Location
	cands        []Cand
	look         Look
	scanned      bool
}

type Progress struct {
	Phase  string `json:"phase"` // "", walk, meta, dup, visual, links, done, error
	Text   string `json:"text"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Rev    int    `json:"rev"`
	Count  int    `json:"count"`
	Links  int    `json:"links"` // nombre de classements terminés depuis l'ouverture
	Chg    int    `json:"chg"`
	Play   int    `json:"play"`
	Mags   int    `json:"mags"`
	Sheets int    `json:"sheets"`
	Unread int    `json:"unread"` // éléments illisibles
}

var app struct {
	sync.RWMutex
	items     []*Item
	rev       int
	prog      Progress
	busy      atomic.Bool
	stop      atomic.Bool
	skipV     atomic.Bool
	cache     map[string]cacheEnt
	links     int
	unread    []place // nom : raison, path : emplacement
	chg       changes
	clips     []Clip
	play      []*Item // extraits demandés par un raccourci
	playN     int
	playList  []playReq
	playName  string
	comps     []Comp
	magPath   string
	mags      int
	sheetPath string
	sheets    int
	good      string // dernier bilan d'analyse
	warned    bool
	ids       map[string]int // chemin -> numéro, stable pendant toute la session
	lastID    int
	src       session
	titles    map[string]string   // chemin -> nom d'album
	manual    map[string]string   // chemin -> date corrigée à la main
	places    map[string]placeRec // chemin -> place choisie à la main
}

type session struct {
	folders     []string
	when        time.Time
	visual, all bool
	side        map[string]*takeout
}

type cacheEnt struct {
	Size, MT int64
	Tags     Tags
	Look     Look
	Sum      string
}

func setProg(ph, txt string, d, t int64) {
	app.Lock()
	app.prog = Progress{Phase: ph, Text: txt, Done: d, Total: t}
	app.Unlock()
}

var kinds = map[string]string{}

func init() {
	for k, v := range map[string]string{
		"photo": "jpg jpeg jpe jfif png gif bmp webp tif tiff heic heif hif avif jxl jp2 psd psb svg cr2 cr3 crw nef nrw arw srf sr2 raf orf rw2 dng pef raw rwl srw x3f 3fr erf kdc dcr mrw mef mos iiq gpr insp",
		"video": "mp4 mov m4v avi mkv webm wmv asf mpg mpeg mpe m2v mts m2ts ts 3gp 3g2 flv f4v vob mod tod dv ogv insv lrv braw r3d mxf",
		"audio": "mp3 wav m4a aac flac ogg oga opus wma aif aiff amr caf m4b",
		"doc":   "pdf doc docx xls xlsx ppt pptx odt ods odp rtf txt md csv pages numbers key epub indd ai eps",
	} {
		for _, e := range strings.Fields(v) {
			kinds["."+e] = k
		}
	}
}

var skipDirs = map[string]bool{"$recycle.bin": true, "system volume information": true, "windows": true, "program files": true, "program files (x86)": true, "programdata": true, "appdata": true, "node_modules": true, "recovery": true, "$windows.~bt": true}

const marker = ".carbonpix.json"

// walk parcourt les dossiers et tous leurs sous-dossiers.
func walk(folders []string, allTypes bool) ([]*Item, map[string]*takeout, []place) {
	var items []*Item
	side := map[string]*takeout{} // dossier\nom -> fiche Google
	seen := map[string]bool{}
	var unread []place
	for _, root := range folders {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if app.stop.Load() {
				return fs.SkipAll
			}
			if err != nil {
				unread = append(unread, place{reason(err), p})
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				n := strings.ToLower(d.Name())
				if p != root && (skipDirs[n] || strings.HasPrefix(n, ".")) {
					return fs.SkipDir
				}
				if marked(p) {
					return fs.SkipDir // répertoire de raccourcis créé par l'application
				}
				return nil
			}
			if !d.Type().IsRegular() || seen[p] {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			nm := d.Name()
			if ext == ".json" {
				readTakeout(p, side)
			}
			k := kinds[ext]
			if k == "" {
				if !allTypes || ext == ".lnk" || ext == ".json" || strings.EqualFold(nm, "desktop.ini") || strings.EqualFold(nm, "thumbs.db") {
					return nil
				}
				k = "autre"
			}
			if strings.HasPrefix(nm, "._") || strings.HasPrefix(nm, "~$") {
				return nil
			}
			st, e := d.Info()
			if e != nil {
				unread = append(unread, place{reason(e), p})
				return nil
			}
			seen[p] = true
			it := &Item{ID: len(items) + 1, Name: nm, Dir: filepath.Dir(p), Size: st.Size(), Kind: k, path: p, mtime: st.ModTime(), loc: time.Local}
			it.btime, it.Cloud = fileExtra(st)
			items = append(items, it)
			if len(items)%500 == 0 {
				setProg("walk", fmt.Sprintf("Recherche des fichiers… %d trouvés", len(items)), int64(len(items)), 0)
			}
			return nil
		})
	}
	return items, side, unread
}

// Façons d'analyser une source.
const (
	modeUpdate = "update" // cherche les changements, réutilise ce qui est connu
	modeOpen   = "open"   // rouvre les derniers résultats sans relire le disque
	modeFresh  = "fresh"  // oublie ce qui est connu et relit tout
	modeAuto   = "auto"   // déclenché par un changement sur le disque
)

func scan(folders []string, allTypes, visual bool, mode string) {
	defer app.busy.Store(false)
	app.stop.Store(false)
	app.skipV.Store(false)
	before := progress()
	setProg("walk", "Recherche des fichiers…", 0, 0)
	start := time.Now()
	openStore(folders)
	loadCache()
	old := loadIndex(storeDir, folders)
	when := start
	var items []*Item
	var side map[string]*takeout
	var unread []place
	if mode == modeOpen && old == nil {
		mode = modeUpdate
	}
	if mode == modeOpen {
		setProg("open", "Ouverture des derniers résultats", 0, 0)
		items, side = listFromIndex(old, folders)
		when, visual, allTypes = old.When, old.Visual, old.All
	} else {
		items, side, unread = walk(folders, allTypes)
	}
	if mode == modeFresh {
		cacheMu.Lock()
		for _, it := range items {
			delete(app.cache, pkey(it.path))
		}
		cacheMu.Unlock()
	}
	var chg changes
	if mode != modeOpen {
		chg = compare(old, items, folders)
	}
	if mode == modeAuto {
		if app.stop.Load() || chg.Added+chg.Changed+chg.Moved+len(chg.Gone) == 0 {
			if app.warned && app.good != "" {
				before.Text, app.warned = app.good, false
			}
			setProg("done", before.Text, 0, 0)
			return
		}
		if s := suspicious(old, chg, unread); s != "" {
			app.warned = true
			setProg("done", s, 0, 0)
			return
		}
	}
	// --- Métadonnées
	total := int64(len(items))
	var done atomic.Int64
	tags := make([]Tags, len(items))
	var todo []int
	for i, it := range items {
		if c, ok := cacheGet(pkey(it.path)); ok && c.Tags != nil && fresh(c, it) {
			tags[i] = c.Tags
			done.Add(1)
		} else if it.Cloud || mode == modeOpen {
			done.Add(1)
		} else {
			todo = append(todo, i)
		}
	}
	setProg("meta", "Lecture des métadonnées", done.Load(), total)
	jobs := make(chan []int)
	var wg sync.WaitGroup
	nw := max(1, min(3, runtime.NumCPU()/2+1))
	for w := 0; w < nw; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var p *exifProc
			defer func() { p.close() }()
			for b := range jobs {
				fsn := make([]string, len(b))
				for i, x := range b {
					fsn[i] = items[x].path
				}
				r := readBatch(&p, fsn)
				for _, x := range b {
					if t, ok := r[normPath(items[x].path)]; ok {
						tags[x] = t
						cacheEdit(pkey(items[x].path), func(e *cacheEnt) {
							*e = cacheEnt{Size: items[x].Size, MT: items[x].mtime.UnixNano(), Tags: t}
						})
					}
				}
				setProg("meta", "Lecture des métadonnées", done.Add(int64(len(b))), total)
			}
		}()
	}
	for i := 0; i < len(todo) && !app.stop.Load(); i += 25 {
		jobs <- todo[i:min(i+25, len(todo))]
	}
	close(jobs)
	wg.Wait()
	if len(todo) > 0 {
		saveCache()
	}
	if app.stop.Load() {
		setProg("done", "Analyse arrêtée", 0, 0)
		return
	}
	nometa := 0
	for i, it := range items {
		if tags[i] == nil {
			tags[i] = Tags{}
			if !it.Cloud {
				nometa++
				unread = append(unread, place{"Contenu illisible, classé autrement", it.path})
			}
		}
		if e := tags[i]["ExifTool:Error"]; e != "" {
			nometa++
			unread = append(unread, place{"Contenu illisible, classé autrement", it.path})
		}
		analyse(it, tags[i], side)
		readLinks(it, tags[i])
	}
	// --- Copies identiques
	setProg("dup", "Recherche des copies identiques", 0, 0)
	findDups(items, mode == modeOpen)
	refine(items)
	if visual {
		lookAll(items, mode == modeOpen)
		visualMatch(items)
	}
	neighbours(items)
	for _, it := range items {
		finish(it, tagsOf(tags, it))
	}
	linkAll(items)
	judgeAll(items)
	if visual {
		findNear(items)
	}
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].CU != items[b].CU {
			return items[a].CU < items[b].CU
		}
		return items[a].path < items[b].path
	})
	app.Lock()
	if app.ids == nil {
		app.ids = map[string]int{}
	}
	for _, it := range items { // un fichier garde son numéro, même déplacé : la fenêtre ne perd pas sa place
		n := app.ids[it.path]
		if n == 0 && it.From != "" {
			n = app.ids[it.From]
			delete(app.ids, it.From)
		}
		if n == 0 {
			app.lastID++
			n = app.lastID
		}
		it.ID, app.ids[it.path] = n, n
	}
	app.items = items
	app.unread = unread
	app.chg = chg
	app.src = session{folders, when, visual, allTypes, side}
	app.rev++
	app.Unlock()
	txt := fmt.Sprintf("%d fichiers analysés · %s", len(items), trustSummary(items))
	if n := len(unread) - nometa; n > 0 {
		txt += fmt.Sprintf(" · %d emplacements inaccessibles", n)
	}
	if nometa > 0 {
		txt += fmt.Sprintf(" · %d fichiers illisibles, classés autrement", nometa)
	}
	if mode == modeOpen {
		txt = fmt.Sprintf("Résultats du %s · ", when.Format("2006-01-02 15:04")) + txt
	} else {
		txt += chg.text()
		forget(old, items, folders)
		if chg.Moved > 0 {
			saveTitles()
			saveClips()
			cacheMu.RLock()
			saveJSON(storeDir, "corrections.json", app.manual)
			cacheMu.RUnlock()
		}
		saveCache()
		saveIndex()
		recordSource(folders, items, txt)
	}
	app.good = strings.Split(txt, " · depuis la dernière")[0]
	if mode == modeAuto {
		txt = "Mis à jour : " + chg.brief()
	}
	setProg("done", txt, total, total)
}

// forget retire de la mémoire les fichiers disparus de cette source.
func forget(old *index, items []*Item, folders []string) {
	if old == nil {
		return
	}
	here := map[string]bool{}
	for _, it := range items {
		here[pkey(it.path)] = true
	}
	roots := sortedFolders(folders)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	for _, r := range old.Files {
		if r.Root < len(roots) {
			if k := pkey(filepath.Join(roots[r.Root], r.Rel)); !here[k] {
				delete(app.cache, k)
			}
		}
	}
}

func reason(e error) string {
	if errors.Is(e, fs.ErrPermission) {
		return "Accès refusé"
	}
	if errors.Is(e, fs.ErrNotExist) {
		return "Introuvable"
	}
	return "Lecture impossible"
}

func tagsOf(t []Tags, it *Item) Tags { return t[it.ID-1] }

func analyse(it *Item, tg Tags, side map[string]*takeout) {
	// Appareil
	mk := tg.any("Make", "AndroidMake", "DeviceManufacturer")
	mo := tg.any("Model", "AndroidModel", "UniqueCameraModel", "CameraModelName", "DeviceModelName")
	mk = tidyMake(mk)
	switch {
	case mo == "":
		it.Device = mk
	case mk == "" || strings.HasPrefix(strings.ToLower(mo), strings.ToLower(strings.Fields(mk)[0])):
		it.Device = mo
	default:
		it.Device = mk + " " + mo
	}
	it.Serial = tg.any("SerialNumber", "InternalSerialNumber")
	it.Lens = tg.any("LensModel", "LensID")
	it.Soft = tg.any("Software", "CreatorTool", "Producer", "Encoder")
	it.Author = tg.any("Artist", "Creator", "By-line", "Author", "CameraOwnerName", "OwnerName", "LastModifiedBy", "Copyright")
	it.People = tg.any("PersonInImage", "RegionName")
	it.City = tg.get("ExifTool:GeolocationCity")
	it.Region = tg.get("ExifTool:GeolocationRegion")
	it.Country = country(tg.get("ExifTool:GeolocationCountryCode"), tg.get("ExifTool:GeolocationCountry"))
	it.CtryEN = tg.get("ExifTool:GeolocationCountry")
	if it.City == "" {
		it.City, it.Region, it.Country = tg.any("City"), tg.any("State"), tg.any("Country")
	}
	it.Lat, it.Lon = tg.get("Composite:GPSLatitude"), tg.get("Composite:GPSLongitude")
	if z := tg.get("ExifTool:GeolocationTimeZone"); z != "" {
		if l, e := time.LoadLocation(z); e == nil {
			it.loc = l
		}
	}
	if w, h := tg.any("ImageWidth"), tg.any("ImageHeight"); w != "" && h != "" {
		it.Dims = w + " × " + h
	}
	it.Dur = tg.any("Duration")
	var ex []string
	if v := tg.any("FNumber"); v != "" {
		ex = append(ex, "f/"+v)
	}
	if v := tg.any("ExposureTime"); v != "" {
		ex = append(ex, v+" s")
	}
	if v := tg.any("ISO"); v != "" {
		ex = append(ex, "ISO "+v)
	}
	if v := tg.any("FocalLength"); v != "" {
		ex = append(ex, v)
	}
	it.Expo = strings.Join(ex, " · ")
	it.Origin = origin(it, tg)

	stem := stemOf(it.Name)
	nc, okn := fromName(stem, it.loc)
	var np *Cand
	if okn {
		np = &nc
	}
	it.cands, it.scanned = metaCands(tg, np, it.loc, it.Device+" "+it.Soft)
	if okn {
		it.cands = append(it.cands, nc)
	}
	if s := findTakeout(it, side); s != nil {
		it.cands = append(it.cands, Cand{Label: "Fiche Google Photos (.json)", T: s.t.In(it.loc), Conf: 91})
		if it.Lat == "" && s.lat != 0 {
			it.Lat, it.Lon = fmt.Sprintf("%.6f", s.lat), fmt.Sprintf("%.6f", s.lon)
		}
	}
	fsT, lab := it.mtime, "Date de modification Windows"
	note := "Conservée lors des copies, mais change si le fichier est modifié"
	if !it.btime.IsZero() && it.btime.Before(fsT) {
		fsT, lab, note = it.btime, "Date de création Windows", "Peut être la date de copie sur ce disque"
	}
	fsT = fsT.In(it.loc)
	if fc, ok := fromFolders(it.Dir, fsT, it.loc); ok {
		if it.scanned && fc.Prec >= pMonth {
			fc.Conf = 62
		}
		it.cands = append(it.cands, fc)
	}
	if plausible(fsT) {
		it.cands = append(it.cands, Cand{Label: lab, T: fsT, Conf: 28, Note: note})
	}
	// Horloge d'appareil jamais réglée : 1er janvier à minuit, contredit par un autre indice
	for i := range it.cands {
		c := &it.cands[i]
		if c.Conf > 80 && c.T.Month() == 1 && c.T.Day() == 1 && c.T.Hour() == 0 {
			for j := range it.cands {
				if o := it.cands[j]; o.Conf < 80 && absD(o.T.Sub(c.T)) > 48*time.Hour {
					c.Conf, c.Note = 22, "Horloge de l'appareil probablement jamais réglée"
					break
				}
			}
		}
	}
	it.pick()
}

func absD(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func (it *Item) pick() {
	sort.SliceStable(it.cands, func(a, b int) bool { return it.cands[a].Conf > it.cands[b].Conf })
	if len(it.cands) == 0 {
		it.cands = []Cand{{Label: "Aucune date exploitable", T: it.mtime, Conf: 0}}
	}
	b := it.cands[0]
	it.created, it.Prec, it.Conf, it.Src = b.T, b.Prec, b.Conf, b.Label
}

func finish(it *Item, tg Tags) {
	cacheMu.RLock()
	s := app.manual[pkey(it.path)]
	it.Title = app.titles[pkey(it.path)]
	p := app.places[pkey(it.path)]
	it.Pos, it.PC, it.Was = p.Pos, p.PC, p.Was
	cacheMu.RUnlock()
	if s != "" {
		if t, e := time.ParseInLocation("2006-01-02T15:04:05", s, it.loc); e == nil {
			it.cands = append(it.cands, Cand{Label: "Corrigée par vous", T: t, Conf: 100})
		}
	}
	it.pick()
	it.C, it.CU = wall(it.created), it.created.UnixMilli()
	m, ms, ed := modified(tg, it.created, it.mtime, it.loc)
	it.M, it.MU, it.MSrc, it.Edited = wall(m), m.UnixMilli(), ms, ed
}

// ---------- Copies identiques ----------

func sum(p string, size int64) (string, bool) {
	f, e := os.Open(p)
	if e != nil {
		return "", false
	}
	defer f.Close()
	h := sha256.New()
	if size <= 64<<20 {
		if _, e = io.Copy(h, f); e != nil {
			return "", false
		}
	} else {
		b := make([]byte, 4<<20)
		for _, off := range []int64{0, size/2 - 2<<20, size - 4<<20} {
			if n, _ := f.ReadAt(b, off); n > 0 {
				h.Write(b[:n])
			}
		}
	}
	return string(h.Sum(nil)), true
}

func findDups(items []*Item, known bool) {
	by := map[int64][]*Item{}
	for _, it := range items {
		if it.Size > 0 && !it.Cloud {
			by[it.Size] = append(by[it.Size], it)
		}
	}
	var list []*Item
	for _, g := range by {
		if len(g) > 1 {
			list = append(list, g...)
		}
	}
	var mu sync.Mutex
	hs := map[string][]*Item{}
	var n atomic.Int64
	parallel(len(list), func(i int) {
		if app.stop.Load() {
			return
		}
		s, ok := "", false
		if e, in := cacheGet(pkey(list[i].path)); in && e.Sum != "" && fresh(e, list[i]) {
			s, ok = e.Sum, true
		} else if !known {
			if s, ok = sum(list[i].path, list[i].Size); ok {
				it := list[i]
				cacheEdit(pkey(it.path), func(e *cacheEnt) {
					if e.Size == 0 { // fichier sans métadonnées lisibles
						e.Size, e.MT = it.Size, it.mtime.UnixNano()
					}
					e.Sum = s
				})
			}
		}
		if ok {
			mu.Lock()
			hs[s] = append(hs[s], list[i])
			mu.Unlock()
		}
		if k := n.Add(1); k%50 == 0 {
			setProg("dup", "Recherche des copies identiques", k, int64(len(list)))
		}
	})
	var gs [][]*Item
	for _, g := range hs {
		if len(g) > 1 {
			sort.Slice(g, func(a, b int) bool { return g[a].ID < g[b].ID })
			gs = append(gs, g)
		}
	}
	sort.Slice(gs, func(a, b int) bool { return gs[a][0].ID < gs[b][0].ID })
	for i, g := range gs {
		best := g[0]
		for _, it := range g {
			it.Dup = i + 1
			if it.Conf > best.Conf {
				best = it
			}
		}
		for _, it := range g {
			if it != best && best.Conf-4 > it.Conf && best.Conf >= 50 {
				inherit(it, best, best.Conf-4, "Copie identique de « "+best.Name+" »")
			}
		}
	}
}

func inherit(it, from *Item, conf int, label string) {
	it.cands = append(it.cands, Cand{Label: label, T: from.created, Prec: from.Prec, Conf: conf})
	it.pick()
	if it.Device == "" {
		it.Device = from.Device
	}
	if it.City == "" && it.Lat == "" {
		it.City, it.Region, it.Country, it.Lat, it.Lon = from.City, from.Region, from.Country, from.Lat, from.Lon
		it.CtryEN = from.CtryEN
	}
}

func parallel(n int, f func(int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < min(n, max(2, runtime.NumCPU())); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				f(i)
			}
		}()
	}
	wg.Wait()
}

// ---------- Fichiers jumeaux : IMG_1234.JPG / IMG_1234.MOV / IMG_1234-modifié.jpg ----------

var reEdit = regexp.MustCompile(`(?i)(?:[-_ ]*(?:edited|edit|modifie|modifié|copie|copy|retouche|collage|effects|small|resized|web)|\s*\(\d+\)|[-_ ]+\d)$`)

func baseStem(n string) string {
	s := stemOf(n)
	for i := 0; i < 3; i++ {
		t := reEdit.ReplaceAllString(s, "")
		if t == s || len(t) < 4 {
			break
		}
		s = t
	}
	u := strings.ToUpper(s)
	if strings.HasPrefix(u, "IMG_E") {
		u = "IMG_" + u[5:]
	}
	return u
}

func refine(items []*Item) {
	// Même identifiant unique : la version sans date reprend celle de son original.
	best := map[string]*Item{}
	uses := map[string]int{}
	for _, it := range items {
		for _, d := range it.ids {
			uses[d[0]]++
			if b := best[d[0]]; it.Conf >= 75 && (b == nil || it.Conf > b.Conf) {
				best[d[0]] = it
			}
		}
	}
	for _, it := range items {
		for _, d := range it.ids {
			if b := best[d[0]]; it.Conf < 72 && b != nil && b != it && uses[d[0]] <= 500 {
				inherit(it, b, 82, "Même identifiant unique que « "+b.Name+" »")
			}
		}
	}
	by := map[string][]*Item{}
	for _, it := range items {
		k := it.Dir + "\x00" + baseStem(it.Name)
		by[k] = append(by[k], it)
	}
	for _, g := range by {
		if len(g) < 2 {
			continue
		}
		var best *Item
		for _, it := range g {
			if it.Conf >= 75 && (best == nil || it.Conf > best.Conf) {
				best = it
			}
		}
		if best == nil {
			continue
		}
		for _, it := range g {
			if it.Conf < 72 {
				inherit(it, best, 74, "Fichier jumeau « "+best.Name+" »")
			}
		}
	}
}

// ---------- Photos voisines dans la numérotation ----------

var reNum = regexp.MustCompile(`^(.*?)(\d{3,6})$`)

func neighbours(items []*Item) {
	type el struct {
		n  int
		it *Item
	}
	by := map[string][]el{}
	for _, it := range items {
		if m := reNum.FindStringSubmatch(baseStem(it.Name)); m != nil {
			k := it.Dir + "\x00" + m[1]
			by[k] = append(by[k], el{atoi(m[2]), it})
		}
	}
	for _, g := range by {
		sort.SliceStable(g, func(a, b int) bool { return g[a].n < g[b].n })
		type fix struct {
			it *Item
			c  Cand
		}
		var fx []fix
		for i, e := range g {
			if e.it.Conf >= 50 {
				continue
			}
			var pv, nx *el
			for j := i - 1; j >= 0 && e.n-g[j].n <= 50; j-- {
				if g[j].it.Conf >= 70 && g[j].it.Prec <= pMin {
					pv = &g[j]
					break
				}
			}
			for j := i + 1; j < len(g) && g[j].n-e.n <= 50; j++ {
				if g[j].it.Conf >= 70 && g[j].it.Prec <= pMin {
					nx = &g[j]
					break
				}
			}
			switch {
			case pv != nil && nx != nil:
				gap := nx.it.created.Sub(pv.it.created)
				if gap < 0 || gap > 10*24*time.Hour {
					continue
				}
				t := pv.it.created
				if nx.n > pv.n {
					t = t.Add(time.Duration(float64(gap) * float64(e.n-pv.n) / float64(nx.n-pv.n)))
				}
				cf := 54
				if gap < 24*time.Hour {
					cf = 64
				}
				fx = append(fx, fix{e.it, Cand{Label: fmt.Sprintf("Numérotation : entre « %s » et « %s »", pv.it.Name, nx.it.Name), T: t.Truncate(time.Second), Prec: pMin, Conf: cf, Note: "Heure estimée"}})
			case pv != nil && e.n-pv.n <= 5:
				fx = append(fx, fix{e.it, Cand{Label: "Numérotation : juste après « " + pv.it.Name + " »", T: pv.it.created.Add(time.Second), Prec: pDay, Conf: 44, Note: "Date estimée"}})
			case nx != nil && nx.n-e.n <= 5:
				fx = append(fx, fix{e.it, Cand{Label: "Numérotation : juste avant « " + nx.it.Name + " »", T: nx.it.created.Add(-time.Second), Prec: pDay, Conf: 44, Note: "Date estimée"}})
			}
		}
		for _, f := range fx {
			f.it.cands = append(f.it.cands, f.c)
			f.it.pick()
		}
	}
}

// ---------- Même image, métadonnées effacées ----------

func visualMatch(items []*Item) {
	var lost, imgs []*Item
	for _, it := range items {
		if it.look.OK {
			imgs = append(imgs, it)
			if it.Conf < 72 {
				lost = append(lost, it)
			}
		}
	}
	for _, l := range lost {
		if !l.look.OK {
			continue
		}
		var best *Item
		bd := 21
		for _, o := range imgs {
			if o == l || !o.look.OK || o.Conf < 75 {
				continue
			}
			if r := o.look.Ratio / l.look.Ratio; r < 0.97 || r > 1.03 {
				continue
			}
			d := hamming(l.look.Hash, o.look.Hash)
			if d < bd {
				bd, best = d, o
			}
		}
		if best != nil {
			inherit(l, best, 76, "Même image que « "+best.Name+" »")
		}
	}
}

func hamming(a, b [4]uint64) (d int) {
	for i := range a {
		d += bits.OnesCount64(a[i] ^ b[i])
	}
	return
}

// ---------- Google Takeout ----------

type takeout struct {
	t        time.Time
	lat, lon float64
	used     bool
}

var reTkNum = regexp.MustCompile(`^(.*)(\.[A-Za-z0-9]+)(?:\.[a-z\-]*)?(\(\d+\))$`)
var reTkSuf = regexp.MustCompile(`(?i)\.s[a-z\-]*$`)

func readTakeout(p string, m map[string]*takeout) {
	st, e := os.Stat(p)
	if e != nil || st.Size() > 300<<10 {
		return
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return
	}
	var j struct {
		Title          string
		PhotoTakenTime struct{ Timestamp string }
		GeoData        struct{ Latitude, Longitude float64 }
	}
	if json.Unmarshal(b, &j) != nil || j.PhotoTakenTime.Timestamp == "" {
		return
	}
	v, e := strconv.ParseInt(j.PhotoTakenTime.Timestamp, 10, 64)
	if e != nil || !plausible(time.Unix(v, 0)) {
		return
	}
	tk := &takeout{t: time.Unix(v, 0), lat: j.GeoData.Latitude, lon: j.GeoData.Longitude}
	d := filepath.Dir(p) + "\x00"
	n := stemOf(filepath.Base(p)) // IMG.jpg, IMG.jpg.supplemental-metadata, IMG.jpg(1)
	if x := reTkNum.FindStringSubmatch(n); x != nil {
		m[d+strings.ToLower(x[1]+x[3]+x[2])] = tk
		return
	}
	n2 := reTkSuf.ReplaceAllString(n, "")
	m[d+strings.ToLower(n)] = tk
	m[d+strings.ToLower(n2)] = tk
	if _, ok := m[d+strings.ToLower(j.Title)]; !ok {
		m[d+strings.ToLower(j.Title)] = tk
	}
}

func findTakeout(it *Item, m map[string]*takeout) *takeout {
	if len(m) == 0 {
		return nil
	}
	d := it.Dir + "\x00"
	n := strings.ToLower(it.Name)
	ext := filepath.Ext(n)
	s := stemOf(n)
	for _, k := range []string{n, s, strings.TrimSuffix(s, "-edited") + ext, strings.TrimSuffix(s, "-modifié") + ext} {
		if t := m[d+k]; t != nil {
			return t
		}
	}
	if r := []rune(s); len(r) >= 40 {
		for k, t := range m {
			if strings.HasPrefix(k, d+string(r[:40])) {
				return t
			}
		}
	}
	return nil
}

// ---------- Divers ----------

func tidyMake(s string) string {
	s = strings.TrimSpace(s)
	for _, x := range []string{" CORPORATION", " Corporation", " COMPANY", " IMAGING CORP.", " OPTICAL CO.,LTD", " Co.,Ltd.", " Inc."} {
		s = strings.TrimSuffix(s, x)
	}
	switch strings.ToUpper(s) {
	case "SAMSUNG", "NIKON", "OLYMPUS", "PANASONIC", "GOOGLE", "FUJIFILM", "HUAWEI", "XIAOMI", "MOTOROLA", "SAMSUNG TECHWIN", "KODAK", "CANON":
		s = strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
	}
	return s
}

var reWA = regexp.MustCompile(`(?i)^(?:IMG|VID|PTT|AUD|STK)-\d{8}-WA\d+|^WhatsApp (?:Image|Video|Vidéo|Audio)`)
var reFB = regexp.MustCompile(`(?i)^FB_(?:IMG|VID)_|^\d{5,}_\d{8,}_\d{8,}_[no]\b`)
var reShot = regexp.MustCompile(`(?i)^(?:Screen ?shot|Capture d.?[ée]cran|Capture)[ _\-]`)
var reRec = regexp.MustCompile(`(?i)^(?:Screen_?Recording|Enregistrement de l.?[ée]cran|RPReplay)`)

func origin(it *Item, tg Tags) string {
	n := it.Name
	switch {
	case reWA.MatchString(n):
		return "WhatsApp"
	case reFB.MatchString(n) || strings.HasPrefix(tg.any("SpecialInstructions"), "FBMD"):
		return "Facebook ou Instagram"
	case reShot.MatchString(n):
		return "Capture d'écran"
	case reRec.MatchString(n):
		return "Enregistrement d'écran"
	case strings.HasPrefix(strings.ToLower(n), "signal-"):
		return "Signal"
	case strings.HasPrefix(n, "Snapchat-"):
		return "Snapchat"
	case strings.Contains(strings.ToLower(tg.any("DigitalSourceType")), "trainedalgorithmic"):
		return "Image générée par IA"
	case reScanner.MatchString(it.Device + " " + it.Soft):
		return "Numériseur"
	case it.Device == "" && strings.HasPrefix(n, "PXL_"):
		return "Téléphone Google Pixel (d'après le nom)"
	case it.Device == "" && strings.HasPrefix(n, "DJI_"):
		return "Drone ou caméra DJI (d'après le nom)"
	case it.Device == "" && regexp.MustCompile(`^G[HXO]\d{6}|^GOPR\d{4}`).MatchString(n):
		return "GoPro (d'après le nom)"
	}
	return ""
}

var ctry = map[string]string{"US": "États-Unis", "GB": "Royaume-Uni", "ES": "Espagne", "IT": "Italie", "DE": "Allemagne", "BE": "Belgique", "CH": "Suisse", "NL": "Pays-Bas", "AT": "Autriche", "IE": "Irlande", "GR": "Grèce", "PL": "Pologne", "CZ": "Tchéquie", "HU": "Hongrie", "HR": "Croatie", "SE": "Suède", "NO": "Norvège", "DK": "Danemark", "FI": "Finlande", "IS": "Islande", "RU": "Russie", "UA": "Ukraine", "RO": "Roumanie", "BG": "Bulgarie", "TR": "Turquie", "MA": "Maroc", "DZ": "Algérie", "TN": "Tunisie", "EG": "Égypte", "SN": "Sénégal", "CM": "Cameroun", "ZA": "Afrique du Sud", "MX": "Mexique", "BR": "Brésil", "AR": "Argentine", "CL": "Chili", "PE": "Pérou", "CO": "Colombie", "DO": "République dominicaine", "HT": "Haïti", "JM": "Jamaïque", "BS": "Bahamas", "BB": "Barbade", "CN": "Chine", "JP": "Japon", "KR": "Corée du Sud", "IN": "Inde", "TH": "Thaïlande", "VN": "Viêt Nam", "KH": "Cambodge", "MY": "Malaisie", "SG": "Singapour", "ID": "Indonésie", "AU": "Australie", "NZ": "Nouvelle-Zélande", "LB": "Liban", "IL": "Israël", "JO": "Jordanie", "AE": "Émirats arabes unis", "EC": "Équateur", "BO": "Bolivie", "SK": "Slovaquie", "SI": "Slovénie", "MT": "Malte", "CY": "Chypre", "TW": "Taïwan", "NP": "Népal"}

func country(code, name string) string {
	if v := ctry[code]; v != "" {
		return v
	}
	return name
}

func cachePath() string { return filepath.Join(storeDir, "cache2.gob.gz") }

// pkey ignore la lettre du lecteur : un disque externe peut en changer.
func pkey(p string) string { return p[len(filepath.VolumeName(p)):] }

func saveCache() {
	if storeDir == "" {
		return
	}
	tmp := cachePath() + ".tmp"
	f, e := os.Create(tmp)
	if e != nil {
		return
	}
	z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	cacheMu.RLock()
	e = gob.NewEncoder(z).Encode(app.cache)
	cacheMu.RUnlock()
	z.Close()
	f.Close()
	if e == nil {
		os.Rename(tmp, cachePath())
	}
}

func loadCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	app.titles = map[string]string{}
	app.places = map[string]placeRec{}
	app.clips, app.comps = nil, nil
	app.cache = map[string]cacheEnt{}
	app.manual = map[string]string{}
	if storeDir == "" {
		return
	}
	if f, e := os.Open(cachePath()); e == nil {
		defer f.Close()
		if z, e := gzip.NewReader(f); e == nil {
			if gob.NewDecoder(z).Decode(&app.cache) != nil {
				app.cache = map[string]cacheEnt{}
			}
		}
	}
	os.Remove(filepath.Join(storeDir, "cache.gob.gz")) // ancien format
	loadJSON(storeDir, "corrections.json", &app.manual)
	loadJSON(storeDir, "albums.json", &app.titles)
	loadJSON(storeDir, "places.json", &app.places)
	loadJSON(storeDir, "extraits.json", &app.clips)
	loadJSON(storeDir, "compilations.json", &app.comps)
}
