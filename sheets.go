package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ownDir donne un dossier de l'application, sur le disque des photos et ignoré par les analyses.
func ownDir(name, kind string) (string, error) {
	base := picturesDir()
	app.RLock()
	fs := app.src.folders
	app.RUnlock()
	for _, f := range fs {
		if !systemVolume(f) {
			base = filepath.VolumeName(f) + string(filepath.Separator)
			if filepath.VolumeName(f) == "" {
				base = f
			}
			break
		}
	}
	d := filepath.Join(base, name)
	adopt(filepath.Join(base, strings.Replace(name, appName, oldName, 1)), d)
	if e := os.MkdirAll(d, 0o755); e != nil {
		return "", fmt.Errorf("Impossible d'écrire sur ce disque : %v", e)
	}
	return d, saveJSON(d, marker, map[string]string{"app": kind})
}

// sheetText écrit la fiche complète d'un fichier.
func sheetText(it *Item, l lang) (string, *specOut, error) {
	ts, e := readRaw(it, l, false)
	if e != nil {
		return "", nil, e
	}
	o := buildSpec(it, ts, measure(it), l)
	var b strings.Builder
	head := func(s string) { fmt.Fprintf(&b, "\r\n%s\r\n%s\r\n", s, strings.Repeat("-", len([]rune(s)))) }
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%-34s %s\r\n", k, v)
		}
	}
	fmt.Fprintf(&b, "\ufeff%s\r\n%s\r\n", it.Name, strings.Repeat("=", len([]rune(it.Name))))
	row(l.w("Dossier"), it.Dir)
	row(l.w("Résumé"), strings.Join(o.Chips, " · "))
	head(l.w("Date et origine"))
	row(l.w("Créé"), strings.Replace(it.C, "T", " ", 1))
	row(l.w("Fiabilité"), l.w([]string{"", "À vérifier", "Déduite", "Fiable"}[min(max(it.Level, 0), 3)]))
	row(l.w("D'après"), l.w(it.Src))
	for _, c := range it.checks {
		row("", "- "+l.w(c.T))
	}
	row(l.w("Modification"), strings.Replace(it.M, "T", " ", 1))
	row(l.w("Lieu"), strings.Trim(strings.Join([]string{it.City, it.Region, it.Country}, ", "), ", "))
	row("GPS", strings.Trim(it.Lat+", "+it.Lon, ", "))
	row(l.w("Auteur"), it.Author)
	row(l.w("Personnes"), it.People)
	row("Album", it.Title)
	row(l.w("Provenance"), l.w(it.Origin))
	for _, s := range o.Secs {
		head(s.T)
		for _, r := range s.Rows {
			v := r.V
			if r.N != "" {
				v += " (" + r.N + ")"
			}
			row(r.L, v)
		}
	}
	head(l.w("Toutes les métadonnées"))
	g := ""
	for _, t := range o.Raw {
		if t[0] != g {
			g = t[0]
			fmt.Fprintf(&b, "\r\n[%s]\r\n", g)
		}
		row(t[1], strings.NewReplacer("\r", " ", "\n", " ").Replace(t[2]))
	}
	fmt.Fprintf(&b, "\r\n%s %s, %s\r\n", appName, version, time.Now().Format("2006-01-02 15:04"))
	return b.String(), o, nil
}

func makeSheets(ids []int, l lang) {
	defer app.busy.Store(false)
	app.stop.Store(false)
	const txt = "Écriture des fiches"
	fail := func(e error) { setProg("error", e.Error(), 0, 0) }
	want := map[int]bool{}
	for _, i := range ids {
		want[i] = true
	}
	var its []*Item
	app.RLock()
	for _, it := range app.items {
		if want[it.ID] && !it.Cloud {
			its = append(its, it)
		}
	}
	app.RUnlock()
	if len(its) == 0 {
		fail(errors.New("Aucun fichier à documenter."))
		return
	}
	dir, e := ownDir(appName+" - fiches", "fiches")
	if e != nil {
		fail(e)
		return
	}
	many := len(its) > 1
	if many {
		dir = filepath.Join(dir, time.Now().Format("2006-01-02 15h04m05"))
		if e = os.MkdirAll(dir, 0o755); e != nil {
			fail(e)
			return
		}
	}
	setProg("sheets", txt, 0, int64(len(its)))
	used := map[string]bool{}
	var cols []string
	at := map[string]int{}
	var table []map[string]string
	bad, last := 0, dir
	for n, it := range its {
		if app.stop.Load() {
			break
		}
		s, o, e := sheetText(it, l)
		if e != nil {
			bad++
			continue
		}
		nm := it.Name
		for i := 2; used[strings.ToLower(nm)]; i++ {
			nm = fmt.Sprintf("%s (%d)", it.Name, i)
		}
		used[strings.ToLower(nm)] = true
		last = filepath.Join(dir, nm+".txt")
		if e = os.WriteFile(last, []byte(s), 0o644); e != nil {
			fail(fmt.Errorf("Impossible d'écrire sur ce disque : %v", e))
			return
		}
		if many {
			r := map[string]string{}
			set := func(k, v string) {
				if v == "" {
					return
				}
				if _, ok := at[k]; !ok {
					at[k] = len(cols)
					cols = append(cols, k)
				}
				r[k] = v
			}
			set(l.w("Nom"), it.Name)
			set(l.w("Dossier"), it.Dir)
			set(l.w("Créé"), strings.Replace(it.C, "T", " ", 1))
			set(l.w("Fiabilité"), l.w([]string{"", "À vérifier", "Déduite", "Fiable"}[min(max(it.Level, 0), 3)]))
			set(l.w("Lieu"), strings.Trim(strings.Join([]string{it.City, it.Country}, ", "), ", "))
			for _, c := range o.Secs {
				for _, x := range c.Rows {
					v := x.V
					if x.N != "" {
						v += " (" + x.N + ")"
					}
					set(c.T+" : "+x.L, v)
				}
			}
			table = append(table, r)
		}
		setProg("sheets", txt, int64(n+1), int64(len(its)))
	}
	if many {
		if e = writeTable(filepath.Join(dir, l.w("Tableau de toutes les fiches")+".csv"), cols, table); e != nil {
			fail(e)
			return
		}
		last = dir
	}
	app.Lock()
	app.sheetPath = last
	app.sheets++
	app.Unlock()
	msg := fmt.Sprintf("%d fiches enregistrées dans « %s »", len(used), dir)
	if len(used) == 1 {
		msg = fmt.Sprintf("Fiche enregistrée dans « %s »", dir)
	}
	if bad > 0 {
		msg += fmt.Sprintf(" · %d fichiers illisibles laissés de côté", bad)
	}
	logEvent("fiches", msg)
	setProg("done", msg, 0, 0)
}

func writeTable(p string, cols []string, table []map[string]string) error {
	f, e := os.Create(p)
	if e != nil {
		return e
	}
	defer f.Close()
	f.WriteString("\ufeff")
	w := csv.NewWriter(f)
	w.Comma, w.UseCRLF = ';', true
	w.Write(cols)
	for _, r := range table {
		row := make([]string, len(cols))
		for i, c := range cols {
			s := r[c]
			if s != "" && strings.ContainsRune("=+-@\t", rune(s[0])) {
				s = "'" + s
			}
			row[i] = s
		}
		w.Write(row)
	}
	w.Flush()
	return w.Error()
}
