package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// setTitle donne un nom d'album à des fichiers ; un nom vide l'enlève. Les originaux ne changent pas.
func setTitle(ids []int, title string) {
	title = strings.TrimSpace(title)
	if title != "" {
		title = clean(title)
	}
	want := map[int]bool{}
	for _, i := range ids {
		want[i] = true
	}
	app.Lock()
	n := 0
	cacheMu.Lock()
	for _, it := range app.items {
		if !want[it.ID] {
			continue
		}
		it.Title = title
		n++
		if title == "" {
			delete(app.titles, pkey(it.path))
		} else {
			app.titles[pkey(it.path)] = title
		}
	}
	cacheMu.Unlock()
	app.rev++
	app.Unlock()
	saveTitles()
	if title == "" {
		logEvent("album", fmt.Sprintf("Nom retiré de %d fichiers", n))
	} else {
		logEvent("album", fmt.Sprintf("« %s » : %d fichiers", title, n))
	}
}

func saveTitles() {
	if storeDir == "" {
		return
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	saveJSON(storeDir, "albums.json", app.titles)
}

// numberTitles numérote les fichiers de chaque album dans l'ordre de création.
func numberTitles(items []*Item) map[int]string {
	total := map[string]int{}
	for _, it := range items {
		if it.Title != "" {
			total[strings.ToLower(it.Title)]++
		}
	}
	out, at := map[int]string{}, map[string]int{}
	for _, it := range items { // déjà triés par date de création
		if it.Title == "" {
			continue
		}
		k := strings.ToLower(it.Title)
		at[k]++
		w := max(len(fmt.Sprint(total[k])), 2)
		out[it.ID] = fmt.Sprintf("%s %0*d%s", it.Title, w, at[k], strings.ToLower(filepath.Ext(it.Name)))
	}
	return out
}

// sameTitle : le nom commun à tout un groupe, s'il y en a un.
func sameTitle(g []*Item) string {
	t := g[0].Title
	for _, it := range g {
		if it.Title != t {
			return ""
		}
	}
	return t
}

var (
	reFolderDate  = regexp.MustCompile(`^\s*\d{4}-\d{2}-\d{2}(?: \d{2}h\d{2})?(?: (?:à|to|au) (?:\d{4}-\d{2}-\d{2} )?\d{2}h\d{2})?\s*(?:-\s*)?`)
	reFolderCount = regexp.MustCompile(`\s*\(\d+ (?:fichiers|files)\)\s*$`)
)

// adoptRenames repère les dossiers renommés à la main dans l'Explorateur : leur nouveau nom
// devient le nom d'album de leurs fichiers. Seuls des raccourcis créés par l'application sont retirés.
func adoptRenames(dest string, m *manifest, items []*Item) int {
	byKey := map[string]*Item{}
	for _, it := range items {
		byKey[pkey(it.path)] = it
	}
	dirs := map[string][]linkRec{}
	known := map[string]bool{}
	for _, l := range m.Links {
		d := filepath.Dir(l.Rel)
		dirs[d] = append(dirs[d], l)
		for p := d; p != "."; p = filepath.Dir(p) {
			known[strings.ToLower(p)] = true
		}
	}
	n := 0
	for d, ls := range dirs {
		top := strings.SplitN(filepath.ToSlash(d), "/", 2)[0]
		if !strings.HasPrefix(top, "2 - ") && !strings.HasPrefix(top, "8 - ") && !strings.HasPrefix(top, "00 - ") || !strings.ContainsRune(filepath.ToSlash(d), '/') {
			continue
		}
		if _, e := os.Stat(filepath.Join(dest, d)); e == nil {
			continue
		}
		names := map[string]linkRec{}
		for _, l := range ls {
			names[strings.ToLower(filepath.Base(l.Rel))] = l
		}
		parent := filepath.Dir(d)
		subs, _ := os.ReadDir(filepath.Join(dest, parent))
		for _, s := range subs {
			rel := filepath.Join(parent, s.Name())
			if !s.IsDir() || known[strings.ToLower(rel)] {
				continue
			}
			in, _ := os.ReadDir(filepath.Join(dest, rel))
			var hit []string
			for _, f := range in {
				if _, ok := names[strings.ToLower(f.Name())]; ok {
					hit = append(hit, f.Name())
				}
			}
			if len(hit)*10 < len(ls)*8 {
				continue
			}
			t := reFolderCount.ReplaceAllString(reFolderDate.ReplaceAllString(s.Name(), ""), "")
			if t = strings.TrimSpace(t); t == "" {
				continue
			}
			t = clean(t)
			cacheMu.Lock()
			for _, f := range hit {
				if it := byKey[names[strings.ToLower(f)].To]; it != nil {
					app.titles[pkey(it.path)] = t
					it.Title = t
				}
			}
			cacheMu.Unlock()
			for _, f := range hit {
				dropLink(dest, filepath.Join(rel, f))
			}
			known[strings.ToLower(rel)] = true
			n++
			break
		}
	}
	if n > 0 {
		saveTitles()
		logEvent("album", fmt.Sprintf("%d dossiers renommés dans l'Explorateur, repris comme noms d'album", n))
		app.Lock()
		app.rev++
		app.Unlock()
	}
	return n
}
