package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestRenameAndMassLoss(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	app.manual, app.titles = map[string]string{pkey(filepath.Join(root, "a.jpg")): "2020-01-02T03:04:05"}, map[string]string{}
	old := &index{When: now}
	for i, n := range []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg"} {
		old.Files = append(old.Files, fileRec{Rel: n, Size: int64(100 + i/2*2), MT: now.Add(time.Duration(i/2) * time.Hour).UnixNano()})
	}
	old.Files[0].Size = 77 // a est unique ; c et d sont jumeaux
	mk := func(n string, s int64, h int) *Item {
		return &Item{Name: n, path: filepath.Join(root, n), Size: s, mtime: now.Add(time.Duration(h) * time.Hour)}
	}
	l := []*Item{mk("vacances.jpg", 77, 0), mk("b.jpg", 100, 0), mk("x.jpg", 102, 1)}
	c := compare(old, l, []string{root})
	if l[0].Chg != "m" || l[0].From == "" || app.manual[pkey(l[0].path)] == "" {
		t.Error("un fichier renommé doit garder ce qui a été inscrit à la main", l[0].Chg)
	}
	if l[2].Chg != "n" || c.Added != 1 || c.Moved != 1 || len(c.Gone) != 2 {
		t.Error("deux jumeaux possibles : on ne devine pas", l[2].Chg, c)
	}
	if suspicious(old, c, nil) != "" {
		t.Error("petite disparition signalée à tort")
	}
	if suspicious(old, c, []place{{"Accès refusé", root}}) == "" {
		t.Error("dossier illisible : il faut attendre")
	}
	big := &index{}
	for i := 0; i < 60; i++ {
		big.Files = append(big.Files, fileRec{Rel: fmt.Sprint(i, ".jpg"), Size: int64(i + 1)})
	}
	if c = compare(big, nil, []string{root}); suspicious(big, c, nil) == "" {
		t.Error("disparition massive non signalée")
	}
}

func TestSpecWords(t *testing.T) {
	for _, x := range []struct {
		w, h int
		r, d string
	}{{4032, 3024, "4:3", "4K UHD"}, {3024, 4032, "3:4", "4K UHD"}, {1920, 1080, "16:9", "1080p (Full HD)"}, {1080, 1920, "9:16", "1080p (Full HD)"}, {1280, 720, "16:9", "720p (HD)"}, {640, 480, "4:3", "480p (SD)"}, {7680, 4320, "16:9", "8K"}} {
		if r := ratioName(x.w, x.h); r != x.r {
			t.Error(x, r)
		}
		if d := defName(x.w, x.h); d != x.d {
			t.Error(x, d)
		}
	}
	if s := lang("en").num(12.5, 1) + lang("fr").num(12.5, 1) + lang("en").grp(1234567); s != "12.512,51,234,567" {
		t.Error(s)
	}
	if len(dictEN) < 400 {
		t.Error("dictionnaire anglais illisible", len(dictEN))
	}
	// Un fichier abîmé ne doit jamais faire planter la lecture.
	b := []byte("\x00\x00\x00\x20trak\x00\x00\x00\x18mdia\x00\x00\x00\x10stbl\xff\xff\xff\xffstsd")
	for i := range b {
		parseMoov(b[:i])
	}
}
