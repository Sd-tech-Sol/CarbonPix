// CarbonPix : classe photos, vidéos et documents par vraie date de création.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"
)

//go:embed ui/index.html
var page []byte

const version = "1.5.0"

type place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type settings struct {
	Folders   []string        `json:"folders"`
	AllTypes  bool            `json:"allTypes"`
	Visual    bool            `json:"visual"`
	Dest      string          `json:"dest"`
	Trees     map[string]bool `json:"trees"`
	Gap       int             `json:"gap"`
	Strict    bool            `json:"strict"`
	Only      bool            `json:"only"`
	Auto      string          `json:"auto"`    // "" ou "on" : se tient à jour, "off"
	Updates   string          `json:"updates"` // "" pas encore demandé, "on", "off"
	LastCheck string          `json:"lastCheck"`
	Lang      string          `json:"lang"`
	Theme     string          `json:"theme"`
	Zoom      int             `json:"zoom"`
}

var (
	dataDir  string // réglages et outils, sur l'ordinateur
	storeDir string // informations tirées des fichiers, sur le disque analysé
	conf     settings
	confMu   sync.Mutex // préférences modifiées pendant la vérification des mises à jour
	token    string
	clients  atomic.Int32
	seen     atomic.Int32 // fenêtres déjà connectées
	lastSeen atomic.Int64
)

func loadJSON(dir, name string, v any) error {
	b, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}

func saveJSON(dir, name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	p := filepath.Join(dir, name)
	if e = os.WriteFile(p+".tmp", b, 0o644); e != nil {
		return e
	}
	return os.Rename(p+".tmp", p)
}

// openStore choisit où garder les informations : sur le disque analysé s'il est externe,
// pour que rien ne sorte d'un disque chiffré.
func openStore(folders []string) {
	storeDir = storeFor(folders)
	if os.MkdirAll(storeDir, 0o755) != nil {
		storeDir = "" // disque en lecture seule : on travaille en mémoire, sans rien écrire ailleurs
		return
	}
	saveJSON(storeDir, marker, map[string]string{"app": "données"})
}

func storeFor(folders []string) string {
	for _, f := range folders {
		if !systemVolume(f) {
			root := filepath.VolumeName(f) + string(filepath.Separator)
			if filepath.VolumeName(f) == "" {
				root = f // développement hors Windows
			}
			d := filepath.Join(root, appName+" - données")
			adopt(filepath.Join(root, oldName+" - données"), d)
			return d
		}
	}
	return filepath.Join(dataDir, "analyse")
}

func defaultDest() string {
	n := L("Classement par date (raccourcis)")
	for _, f := range conf.Folders {
		if !systemVolume(f) {
			if v := filepath.VolumeName(f); v != "" {
				return filepath.Join(v+string(filepath.Separator), n)
			}
			return filepath.Join(f, n)
		}
	}
	return filepath.Join(picturesDir(), n)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func bad(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(400)
	json.NewEncoder(w).Encode(map[string]string{"error": s})
}

func find(r *http.Request) *Item {
	id, _ := strconv.Atoi(r.URL.Query().Get("id"))
	return byID(id)
}

func byID(id int) *Item {
	app.RLock()
	defer app.RUnlock()
	if id < 0 {
		if -id <= len(app.play) {
			return app.play[-id-1]
		}
		return nil
	}
	for _, it := range app.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func progress() Progress {
	app.RLock()
	defer app.RUnlock()
	p := app.prog
	p.Rev, p.Count, p.Links, p.Unread = app.rev, len(app.items), app.links, len(app.unread)
	p.Play, p.Mags, p.Sheets = app.playN, app.mags, app.sheets
	p.Chg = app.chg.Added + app.chg.Changed + app.chg.Moved + len(app.chg.Gone)
	return p
}

func routes(host string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'")
		w.Write(page)
	})
	m.HandleFunc("GET /api/hello", func(w http.ResponseWriter, r *http.Request) { reply(w, "CarbonPix") })
	m.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		clients.Add(1)
		seen.Add(1)
		defer func() { clients.Add(-1); lastSeen.Store(time.Now().UnixNano()) }()
		fl := w.(http.Flusher)
		last := ""
		for i := 0; ; i++ {
			b, _ := json.Marshal(progress())
			if s := string(b); s != last || i%60 == 0 {
				last = s
				if _, e := fmt.Fprintf(w, "data: %s\n\n", s); e != nil {
					return
				}
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
	})
	m.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		c := conf
		if c.Dest == "" {
			c.Dest = defaultDest()
		}
		reply(w, struct {
			settings
			HasLinks bool `json:"hasLinks"`
		}{c, conf.Dest != "" && readManifest(conf.Dest) != nil})
	})
	m.HandleFunc("GET /api/items", func(w http.ResponseWriter, r *http.Request) {
		app.RLock()
		defer app.RUnlock()
		its := app.items
		if its == nil {
			its = []*Item{}
		}
		reply(w, map[string]any{"rev": app.rev, "items": its, "store": storeDir})
	})
	m.HandleFunc("POST /api/source", func(w http.ResponseWriter, r *http.Request) {
		var q []string
		json.NewDecoder(r.Body).Decode(&q)
		reply(w, lookup(q))
	})
	m.HandleFunc("GET /api/changes", func(w http.ResponseWriter, r *http.Request) {
		app.RLock()
		defer app.RUnlock()
		c := app.chg
		c.Gone = append([]string{}, c.Gone[:min(len(c.Gone), 3000)]...)
		reply(w, c)
	})
	m.HandleFunc("POST /api/title", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			IDs   []int
			Title string
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.IDs) == 0 {
			bad(w, "Demande invalide.")
			return
		}
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		setTitle(q.IDs, q.Title)
		if conf.Dest != "" && readManifest(conf.Dest) != nil {
			go buildLinks(linkOpts{Dest: conf.Dest, Trees: conf.Trees, Gap: conf.Gap, Strict: conf.Strict, quiet: true})
			reply(w, map[string]bool{"links": true})
			return
		}
		app.busy.Store(false)
		reply(w, map[string]bool{"links": false})
	})
	relink := func(w http.ResponseWriter) {
		// Les raccourcis déjà créés suivent aussitôt.
		if conf.Dest != "" && readManifest(conf.Dest) != nil && app.busy.CompareAndSwap(false, true) {
			go buildLinks(linkOpts{Dest: conf.Dest, Trees: conf.Trees, Gap: conf.Gap, Strict: conf.Strict, quiet: true})
			reply(w, map[string]bool{"links": true})
			return
		}
		reply(w, map[string]bool{"links": false})
	}
	m.HandleFunc("POST /api/place", func(w http.ResponseWriter, r *http.Request) {
		var l []placeAsk
		if json.NewDecoder(r.Body).Decode(&l) != nil || len(l) == 0 {
			bad(w, "Demande invalide.")
			return
		}
		// On déplace souvent plusieurs photos de suite : les raccourcis suivent une fois les gestes finis.
		free := false
		for i := 0; i < 150 && !free; i++ {
			if free = app.busy.CompareAndSwap(false, true); !free {
				time.Sleep(100 * time.Millisecond)
			}
		}
		if !free {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		setPlaces(l)
		app.busy.Store(false)
		linkSoon()
		reply(w, "ok")
	})
	m.HandleFunc("GET /api/clips", func(w http.ResponseWriter, r *http.Request) {
		app.RLock()
		its := app.items
		app.RUnlock()
		reply(w, clipsNow(its))
	})
	m.HandleFunc("POST /api/clip", func(w http.ResponseWriter, r *http.Request) {
		var c Clip
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			bad(w, "Demande invalide.")
			return
		}
		if _, e := putClip(c); e != nil {
			bad(w, e.Error())
			return
		}
		relink(w)
	})
	m.HandleFunc("POST /api/clip/delete", func(w http.ResponseWriter, r *http.Request) {
		var c Clip
		json.NewDecoder(r.Body).Decode(&c)
		dropClip(c.ID)
		relink(w)
	})
	m.HandleFunc("GET /api/comps", func(w http.ResponseWriter, r *http.Request) { reply(w, compsNow()) })
	m.HandleFunc("POST /api/comp", func(w http.ResponseWriter, r *http.Request) {
		var c Comp
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			bad(w, "Demande invalide.")
			return
		}
		if e := putComp(c); e != nil {
			bad(w, e.Error())
			return
		}
		relink(w)
	})
	m.HandleFunc("POST /api/comp/delete", func(w http.ResponseWriter, r *http.Request) {
		var c Comp
		json.NewDecoder(r.Body).Decode(&c)
		dropComp(c.ID)
		relink(w)
	})
	m.HandleFunc("POST /api/magazine/pages", func(w http.ResponseWriter, r *http.Request) {
		var o magOpts
		if json.NewDecoder(r.Body).Decode(&o) != nil {
			bad(w, "Demande invalide.")
			return
		}
		l, _ := magItems(o.IDs)
		if len(l) == 0 {
			bad(w, "Aucune photo à mettre dans le magazine.")
			return
		}
		var sz int64
		for _, it := range l {
			sz += it.Size
		}
		reply(w, map[string]any{"pages": layout(l, o), "photos": len(l), "size": sz})
	})
	m.HandleFunc("POST /api/magazine", func(w http.ResponseWriter, r *http.Request) {
		var o magOpts
		if json.NewDecoder(r.Body).Decode(&o) != nil {
			bad(w, "Demande invalide.")
			return
		}
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		go makeMagazine(o)
		reply(w, "ok")
	})
	m.HandleFunc("POST /api/play", func(w http.ResponseWriter, r *http.Request) {
		var p playMsg
		if json.NewDecoder(r.Body).Decode(&p) != nil {
			bad(w, "Demande invalide.")
			return
		}
		if e := setPlay(p.Name, p.List); e != nil {
			bad(w, e.Error())
			return
		}
		reply(w, "ok")
	})
	m.HandleFunc("GET /api/play", func(w http.ResponseWriter, r *http.Request) {
		app.RLock()
		defer app.RUnlock()
		reply(w, map[string]any{"items": app.play, "list": app.playList, "name": app.playName})
	})
	m.HandleFunc("GET /api/busy", func(w http.ResponseWriter, r *http.Request) { reply(w, app.busy.Load()) })
	m.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) { reply(w, updView()) })
	m.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		if e := checkUpdate(); e != nil {
			bad(w, e.Error())
			return
		}
		reply(w, updView())
	})
	m.HandleFunc("POST /api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if app.busy.Load() {
			bad(w, "Une opération est en cours. Attendez qu'elle soit terminée.")
			return
		}
		if p := updView().Phase; p == "download" || p == "ready" {
			reply(w, "ok")
			return
		}
		updEdit(func(u *updState) { u.Phase, u.Error, u.Done = "download", "", 0 })
		go func() {
			p, e := downloadUpdate(filepath.Join(dataDir, "maj"))
			if e == nil {
				e = runInstaller(p)
			}
			if e != nil {
				updEdit(func(u *updState) { u.Phase, u.Error = "error", e.Error() })
				return
			}
			updEdit(func(u *updState) { u.Phase = "ready" })
		}()
		reply(w, "ok")
	})
	m.HandleFunc("GET /api/unread", func(w http.ResponseWriter, r *http.Request) {
		app.RLock()
		defer app.RUnlock()
		reply(w, app.unread[:min(len(app.unread), 2000)])
	})
	m.HandleFunc("GET /api/browse", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		if p == "" {
			reply(w, map[string]any{"path": "", "dirs": roots()})
			return
		}
		l, e := os.ReadDir(p)
		if e != nil {
			bad(w, "Dossier inaccessible. Si le disque est chiffré, déverrouillez-le d'abord.")
			return
		}
		out := []place{}
		for _, d := range l {
			n := d.Name()
			if d.IsDir() && !strings.HasPrefix(n, ".") && !strings.HasPrefix(n, "$") && n != "System Volume Information" {
				out = append(out, place{n, filepath.Join(p, n)})
			}
		}
		sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
		up := filepath.Dir(p)
		if up == p {
			up = ""
		}
		reply(w, map[string]any{"path": p, "up": up, "dirs": out})
	})
	m.HandleFunc("POST /api/scan", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			settings
			Mode string
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Folders) == 0 {
			bad(w, "Ajoutez au moins un dossier.")
			return
		}
		for i, f := range q.Folders {
			q.Folders[i] = filepath.Clean(f)
			if st, e := os.Stat(f); e != nil || !st.IsDir() {
				bad(w, "Dossier introuvable : "+f+". Si le disque est chiffré, déverrouillez-le d'abord.")
				return
			}
		}
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		conf.Folders, conf.AllTypes, conf.Visual = q.Folders, q.AllTypes, q.Visual
		saveJSON(dataDir, "reglages.json", conf)
		unfollow()
		go func() {
			scan(q.Folders, q.AllTypes, q.Visual, q.Mode)
			if q.Mode != modeOpen {
				recordDups()
			}
			if !app.stop.Load() {
				follow(q.Folders, q.Mode == modeOpen)
			}
		}()
		reply(w, "ok")
	})
	m.HandleFunc("POST /api/prefs", func(w http.ResponseWriter, r *http.Request) {
		var q settings
		if json.NewDecoder(r.Body).Decode(&q) == nil {
			confMu.Lock()
			defer confMu.Unlock()
			if q.Updates == "on" || q.Updates == "off" {
				conf.Updates = q.Updates
			}
			was := conf.Auto
			if q.Auto == "on" || q.Auto == "off" {
				conf.Auto = q.Auto
			}
			if was != conf.Auto {
				app.RLock()
				fs := app.src.folders
				app.RUnlock()
				go follow(fs, true)
			}
			conf.Lang, conf.Theme, conf.Zoom, conf.Only = q.Lang, q.Theme, q.Zoom, q.Only
			saveJSON(dataDir, "reglages.json", conf)
		}
		reply(w, "ok")
	})
	m.HandleFunc("POST /api/stop", func(w http.ResponseWriter, r *http.Request) {
		if progress().Phase == "visual" {
			app.skipV.Store(true)
		} else {
			app.stop.Store(true)
		}
		reply(w, "ok")
	})
	m.HandleFunc("POST /api/links", func(w http.ResponseWriter, r *http.Request) {
		var o linkOpts
		if json.NewDecoder(r.Body).Decode(&o) != nil || strings.TrimSpace(o.Dest) == "" {
			bad(w, "Indiquez le répertoire de destination.")
			return
		}
		o.Dest = filepath.Clean(strings.TrimSpace(o.Dest))
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		conf.Dest, conf.Trees, conf.Gap, conf.Strict = o.Dest, o.Trees, o.Gap, o.Strict
		saveJSON(dataDir, "reglages.json", conf)
		go buildLinks(o)
		reply(w, "ok")
	})
	m.HandleFunc("POST /api/delete", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			IDs       []int
			Permanent bool
			Near      bool
			Any       bool // choix fait à la main, sans exiger qu'une copie reste
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.IDs) == 0 {
			bad(w, "Aucun fichier choisi.")
			return
		}
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		go deleteDups(q.IDs, q.Near, q.Permanent, q.Any, conf.Dest)
		reply(w, "ok")
	})
	m.HandleFunc("POST /api/setdate", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			IDs  []int
			Date string // "" : revenir à la date trouvée
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			bad(w, "Demande invalide.")
			return
		}
		if len(q.Date) == 16 {
			q.Date += ":00"
		}
		if q.Date != "" {
			if _, e := time.Parse("2006-01-02T15:04:05", q.Date); e != nil {
				bad(w, "Date invalide.")
				return
			}
		}
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		defer app.busy.Store(false)
		app.Lock()
		was := map[*Item]int64{}
		ids := map[int]bool{}
		for _, i := range q.IDs {
			ids[i] = true
		}
		for _, it := range app.items {
			if !ids[it.ID] {
				continue
			}
			was[it] = it.CU
			k := pkey(it.path)
			var cs []Cand
			for _, c := range it.cands {
				if c.Conf != 100 {
					cs = append(cs, c)
				}
			}
			it.cands = cs
			if q.Date == "" {
				cacheMu.Lock()
				delete(app.manual, k)
				cacheMu.Unlock()
			} else {
				cacheMu.Lock()
				app.manual[k] = q.Date
				cacheMu.Unlock()
			}
			m, mu, ms, ed := it.M, it.MU, it.MSrc, it.Edited
			finish(it, Tags{})
			it.M, it.MU, it.MSrc, it.Edited = m, mu, ms, ed
		}
		moved := shiftPlaces(was)
		linkAll(app.items)
		judgeAll(app.items)
		sort.SliceStable(app.items, func(a, b int) bool { return app.items[a].CU < app.items[b].CU })
		app.rev++
		app.Unlock()
		if storeDir != "" {
			saveJSON(storeDir, "corrections.json", app.manual)
			if moved {
				savePlaces()
			}
			logEvent("correction", fmt.Sprintf("Date corrigée sur %d fichiers", len(q.IDs)))
		}
		reply(w, "ok")
	})
	m.HandleFunc("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil {
			bad(w, "Fichier introuvable.")
			return
		}
		type c struct {
			Label, Date, Note string
			Conf, Prec        int
		}
		var cs []c
		for _, x := range it.cands {
			cs = append(cs, c{x.Label, wall(x.T), x.Note, x.Conf, x.Prec})
		}
		ent, _ := cacheGet(pkey(it.path))
		tg := ent.Tags
		win := map[string]string{"owner": fileOwner(it.path), "mtime": wall(it.mtime.Local())}
		if !it.btime.IsZero() {
			win["btime"] = wall(it.btime.Local())
		}
		reply(w, map[string]any{"checks": it.checks, "cands": cs, "win": win, "path": it.path, "story": story(it, tg)})
	})
	m.HandleFunc("GET /api/related", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil {
			bad(w, "Fichier introuvable.")
			return
		}
		app.RLock()
		defer app.RUnlock()
		reply(w, relatedTo(it, app.items))
	})
	m.HandleFunc("GET /api/sha", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil || it.Cloud {
			bad(w, "Fichier introuvable.")
			return
		}
		f, e := os.Open(it.path)
		if e != nil {
			bad(w, "Lecture impossible")
			return
		}
		defer f.Close()
		h := sha256.New()
		if _, e = io.Copy(h, f); e != nil {
			bad(w, "Lecture impossible")
			return
		}
		reply(w, hex.EncodeToString(h.Sum(nil)))
	})
	m.HandleFunc("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil || it.Cloud {
			bad(w, "Métadonnées non disponibles.")
			return
		}
		deep := []string{}
		if r.URL.Query().Get("deep") != "" {
			deep = []string{"-ee", "-u", "-JPEGDigest", "-JPEGQualityEstimate", "-all"}
		}
		b, e := uiExif(append(append(append([]string{"-j", "-l", "-a", "-G1", "-lang", "fr", "-api", "geolocation"}, commonArgs...), deep...), it.path))
		if e != nil {
			bad(w, "Lecture impossible : "+e.Error())
			return
		}
		reply(w, orderedTags(b))
	})
	m.HandleFunc("GET /api/spec", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil || it.Cloud {
			bad(w, "Métadonnées non disponibles.")
			return
		}
		o, e := specOf(it, lang(r.URL.Query().Get("lang")))
		if e != nil {
			bad(w, "Lecture impossible : "+e.Error())
			return
		}
		reply(w, o)
	})
	m.HandleFunc("POST /api/sheets", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			IDs  []int
			Lang string
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.IDs) == 0 {
			bad(w, "Aucun fichier à documenter.")
			return
		}
		if !app.busy.CompareAndSwap(false, true) {
			bad(w, "Une opération est déjà en cours.")
			return
		}
		go makeSheets(q.IDs, lang(q.Lang))
		reply(w, "ok")
	})
	m.HandleFunc("GET /thumb", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil {
			http.NotFound(w, r)
			return
		}
		sz := 320
		if r.URL.Query().Get("big") != "" {
			sz = 1400
		}
		b := thumbFor(it, sz)
		if b == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(b)
	})
	m.HandleFunc("GET /file", func(w http.ResponseWriter, r *http.Request) {
		it := find(r)
		if it == nil || it.Cloud || (it.Kind != "photo" && it.Kind != "video" && it.Kind != "audio") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		if strings.EqualFold(filepath.Ext(it.Name), ".mov") {
			w.Header().Set("Content-Type", "video/mp4")
		}
		http.ServeFile(w, r, it.path)
	})
	m.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     int
			Reveal bool
			Dest   bool
			Link   bool // montrer le raccourci de ce fichier
			Mag    bool
			Sheet  bool
		}
		json.NewDecoder(r.Body).Decode(&q)
		p := conf.Dest
		if q.Mag {
			app.RLock()
			p = app.magPath
			app.RUnlock()
		} else if q.Sheet {
			app.RLock()
			p = app.sheetPath
			app.RUnlock()
		} else if q.Dest {
			if readManifest(p) == nil {
				bad(w, "Répertoire des raccourcis introuvable. Si le disque est chiffré, déverrouillez-le d'abord.")
				return
			}
		} else if q.Link {
			if p = linkTo(byID(q.ID), conf.Dest); p == "" {
				bad(w, "Ce fichier n'a pas encore de raccourci. Cliquez d'abord sur « Créer les raccourcis ».")
				return
			}
			q.Reveal = true
		} else {
			it := byID(q.ID)
			if it == nil || it.Kind == "autre" && !q.Reveal {
				bad(w, "Utilisez « Montrer dans le dossier » pour ce type de fichier.")
				return
			}
			p = it.path
		}
		if e := openFile(p, q.Reveal); e != nil {
			bad(w, "Ouverture impossible : "+e.Error())
			return
		}
		reply(w, "ok")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if r.Host != host {
			http.Error(w, "refusé", 403)
			return
		}
		if r.URL.Query().Get("cle") == token && r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "cle", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", 303)
			return
		}
		if c, e := r.Cookie("cle"); (e != nil || c.Value != token) && r.Header.Get("X-Cle") != token {
			http.Error(w, "Accès refusé. Relancez CarbonPix.", 403)
			return
		}
		m.ServeHTTP(w, r)
	})
}

func orderedTags(b []byte) [][3]string {
	out := [][3]string{}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	d.Token()
	d.Token() // [ {
	for d.More() {
		k, e := d.Token()
		if e != nil {
			break
		}
		var v any
		if d.Decode(&v) != nil {
			break
		}
		g, n, ok := strings.Cut(fmt.Sprint(k), ":")
		if !ok || n == "ExifToolVersion" || g == "ExifTool" && !strings.HasPrefix(n, "Geo") {
			continue
		}
		s := ""
		if o, is := v.(map[string]any); is {
			if x, _ := o["desc"].(string); x != "" {
				n = x
			}
			v = o["val"]
		}
		if a, is := v.([]any); is {
			var p []string
			for _, x := range a {
				p = append(p, fmt.Sprint(x))
			}
			s = strings.Join(p, ", ")
		} else {
			s = fmt.Sprint(v)
		}
		if r := []rune(s); len(r) > 600 {
			s = string(r[:600]) + "…"
		}
		out = append(out, [3]string{g, n, s})
	}
	return out
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--miniatures" {
		helperMain()
		return
	}
	if special() {
		return
	}
	dataDir = appData()
	adopt(filepath.Join(filepath.Dir(dataDir), oldName), dataDir)
	os.MkdirAll(dataDir, 0o755)
	// Déjà ouvert ? On rouvre simplement la fenêtre.
	var inst struct{ Host, Token string }
	if loadJSON(dataDir, "instance.json", &inst) == nil && inst.Host != "" {
		q, _ := http.NewRequest("GET", "http://"+inst.Host+"/api/hello", nil)
		q.Header.Set("X-Cle", inst.Token)
		c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
		if r, e := c.Do(q); e == nil && r.StatusCode == 200 {
			if p, ok, e := askedPlay(os.Args[1:]); ok {
				if e != nil {
					alert(e.Error())
					return
				}
				if s := forwardPlay(inst.Host, inst.Token, p); s != "" {
					alert(s)
					return
				}
			}
			openWindow("http://" + inst.Host + "/?cle=" + inst.Token)
			return
		}
	}
	if e := setupExif(); e != nil {
		alert("Impossible de préparer le lecteur de métadonnées :\n" + e.Error())
		os.Exit(1)
	}
	conf = settings{Visual: true, Strict: true, Gap: 60, Trees: map[string]bool{"date": true, "moments": true, "modified": true, "device": true, "place": true, "author": true, "dups": true, "series": true, "source": true, "near": true, "clips": true, "check": true}}
	loadJSON(dataDir, "reglages.json", &conf)
	app.cache, app.manual = map[string]cacheEnt{}, map[string]string{}

	if p, ok, e := askedPlay(os.Args[1:]); ok {
		if e == nil {
			e = setPlay(p.Name, p.List)
		}
		if e != nil {
			alert(e.Error())
			return
		}
	}
	b := make([]byte, 24)
	rand.Read(b)
	token = hex.EncodeToString(b)
	addr := "127.0.0.1:0"
	if v := os.Getenv("CARBON_TEST"); v != "" {
		addr, token = v, "test"
	}
	ln, e := net.Listen("tcp4", addr)
	if e != nil {
		alert("Démarrage impossible : " + e.Error())
		os.Exit(1)
	}
	host := ln.Addr().String()
	saveJSON(dataDir, "instance.json", map[string]string{"Host": host, "Token": token})
	lastSeen.Store(time.Now().Add(120 * time.Second).UnixNano())
	go autoCheck()
	go http.Serve(ln, routes(host))
	if os.Getenv("CARBON_TEST") == "" {
		if e := openWindow("http://" + host + "/?cle=" + token); e != nil {
			alert("Aucun navigateur trouvé pour afficher la fenêtre .")
			os.Exit(1)
		}
	}
	// Fenêtre fermée : on quitte, sauf si un travail est en cours.
	for {
		time.Sleep(time.Second)
		if os.Getenv("CARBON_TEST") != "" || clients.Load() > 0 || app.busy.Load() {
			continue
		}
		if time.Since(time.Unix(0, lastSeen.Load())) > 8*time.Second {
			break
		}
	}
	os.Remove(filepath.Join(dataDir, "instance.json"))
	ui.Lock()
	ui.p.close()
	helper.Lock()
	if helper.c != nil {
		helper.c.Process.Kill()
	}
}
