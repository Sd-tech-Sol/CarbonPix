package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	appName   = "CarbonPix"
	oldName   = "ChronoClasseur" // nom jusqu'à la version 1.3
	oldMarker = ".chronoclasseur.json"
)

// adopt reprend un dossier créé sous l'ancien nom de l'application.
func adopt(old, now string) {
	if old == now {
		return
	}
	if _, e := os.Stat(now); e == nil {
		return
	}
	if st, e := os.Stat(old); e == nil && st.IsDir() {
		os.Rename(old, now)
	}
}

// marked reconnaît un dossier créé par l'application, sous l'un ou l'autre nom.
func marked(dir string) bool {
	return fileExists(filepath.Join(dir, marker)) || fileExists(filepath.Join(dir, oldMarker))
}

// ---------- Mise à jour toute seule ----------

// Pendant que la fenêtre est ouverte, les dossiers analysés sont surveillés. Un changement
// relance une analyse légère, puis met à jour les raccourcis déjà créés pour cette source.
var follower struct {
	sync.Mutex
	quit chan struct{}
}

func unfollow() {
	follower.Lock()
	defer follower.Unlock()
	if follower.quit != nil {
		close(follower.quit)
		follower.quit = nil
	}
}

func follow(folders []string, catchUp bool) {
	unfollow()
	confMu.Lock()
	off := conf.Auto == "off"
	confMu.Unlock()
	if off || len(folders) == 0 {
		return
	}
	quit, ch := make(chan struct{}), make(chan struct{}, 1)
	follower.Lock()
	follower.quit = quit
	follower.Unlock()
	poke := func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	for _, f := range folders {
		go watchDir(f, quit, poke)
	}
	go func() {
		var t <-chan time.Time
		wait := 4 * time.Second
		if os.Getenv("CARBON_TEST") != "" {
			wait = time.Second
		}
		if catchUp {
			t = time.After(1500 * time.Millisecond)
		}
		for {
			select {
			case <-quit:
				return
			case <-ch:
				t = time.After(wait) // une copie en cours repousse la mise à jour
			case <-t:
				t = nil
				start := time.Now()
				if !autoRun(folders) {
					t = time.After(5 * time.Second)
					continue
				}
				wait = min(max(wait, 3*time.Since(start)), 5*time.Minute)
			}
		}
	}()
}

// autoRun retourne false s'il faut réessayer plus tard.
func autoRun(folders []string) bool {
	for _, f := range folders {
		if st, e := os.Stat(f); e != nil || !st.IsDir() {
			return true // disque débranché ou verrouillé : on ne touche à rien
		}
	}
	if !app.busy.CompareAndSwap(false, true) {
		return false
	}
	app.RLock()
	s, rev := app.src, app.rev
	app.RUnlock()
	scan(folders, s.all, s.visual, modeAuto)
	app.RLock()
	c, now := app.chg, app.rev
	app.RUnlock()
	if now == rev {
		return true
	}
	recordDups()
	msg := "Mis à jour : " + c.brief()
	if conf.Dest != "" && linksOf(conf.Dest, folders) && app.busy.CompareAndSwap(false, true) {
		buildLinks(linkOpts{Dest: conf.Dest, Trees: conf.Trees, Gap: conf.Gap, Strict: conf.Strict, quiet: true})
		if progress().Phase == "error" {
			return true
		}
		msg += " · raccourcis à jour"
	}
	setProg("done", msg, 0, 0)
	return true
}

func srcKey(folders []string) string {
	l := make([]string, len(folders))
	for i, f := range folders {
		l[i] = strings.ToLower(pkey(f))
	}
	sort.Strings(l)
	return strings.Join(l, "|")
}

// linksOf dit si ce répertoire de raccourcis a été créé à partir de ces dossiers.
func linksOf(dest string, folders []string) bool {
	m := readManifest(dest)
	if m == nil {
		return false
	}
	if m.Src != "" {
		return m.Src == srcKey(folders)
	}
	for _, l := range m.Links { // registre d'avant la version 1.4
		if strings.HasPrefix(l.To, "compilation\x00") {
			continue
		}
		in := false
		to, _, _ := strings.Cut(l.To, "\x00")
		for _, f := range folders {
			r, e := filepath.Rel(pkey(f), to)
			in = in || e == nil && filepath.IsLocal(r)
		}
		if !in {
			return false
		}
	}
	return len(m.Links) > 0
}

// suspicious repère une disparition massive : mieux vaut attendre une confirmation que tout effacer.
func suspicious(old *index, c changes, unread []place) string {
	if old == nil || len(c.Gone) == 0 {
		return ""
	}
	const ask = " Rien n'a été changé. Vérifiez le disque, puis cliquez sur « Chercher les changements »."
	if len(c.Gone) > 20 && len(c.Gone)*2 > len(old.Files) {
		return fmt.Sprintf("%d fichiers ont disparu d'un coup.", len(c.Gone)) + ask
	}
	for _, u := range unread {
		for _, g := range c.Gone {
			if r, e := filepath.Rel(u.Path, g); e == nil && filepath.IsLocal(r) {
				return "Un dossier n'est plus lisible." + ask
			}
		}
	}
	return ""
}

// relevant écarte ce que l'application écrit elle-même et ce qu'elle n'analyse pas.
func relevant(root, p string) bool {
	for _, d := range []string{storeDir, conf.Dest} {
		if d != "" {
			if r, e := filepath.Rel(d, p); e == nil && filepath.IsLocal(r) {
				return false
			}
		}
	}
	r, e := filepath.Rel(root, p)
	if e != nil {
		return false
	}
	for _, s := range strings.Split(strings.ToLower(filepath.ToSlash(r)), "/") {
		if s != "." && (skipDirs[s] || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "~$") || strings.HasPrefix(s, strings.ToLower(appName)+" - ") || strings.HasPrefix(s, strings.ToLower(oldName)+" - ")) {
			return false
		}
	}
	x := strings.ToLower(filepath.Ext(p))
	if x == "" || x == ".json" || kinds[x] != "" {
		return true
	}
	if x == ".tmp" || x == ".lnk" || x == ".part" || x == ".crdownload" {
		return false
	}
	st, e := os.Stat(p)
	return e != nil || st.IsDir() || app.src.all
}
