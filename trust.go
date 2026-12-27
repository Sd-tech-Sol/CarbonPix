package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Niveaux de confiance d'une date.
const (
	lvCheck   = 1 // à vérifier : indice faible, ou contradiction
	lvDeduced = 2 // déduite : plausible, mais non prouvée
	lvSure    = 3 // fiable : inscrite par l'appareil ou recoupée, et jamais contredite
)

type check struct {
	OK int    `json:"ok"` // 1 confirme, -1 contredit, 0 réserve
	T  string `json:"t"`
}

var reShared = regexp.MustCompile(`WhatsApp|Facebook|Signal|Snapchat`)
var reRewrite = regexp.MustCompile(`(?i)exiftool`)

// family range les indices par origine : seuls des indices d'origines différentes se confirment.
func family(c Cand) string {
	l := c.Label
	switch {
	case strings.HasPrefix(l, "Corrigée"):
		return "vous"
	case strings.HasPrefix(l, "GPS"):
		return "gps"
	case strings.HasPrefix(l, "Fiche Google"):
		return "google"
	case strings.HasPrefix(l, "Nom du fichier"):
		return "nom"
	case strings.HasPrefix(l, "Date de modification Windows"), strings.HasPrefix(l, "Date de création Windows"):
		return "windows"
	case strings.HasPrefix(l, "Dossier"), strings.HasPrefix(l, "Nom du dossier"):
		return "dossier"
	case strings.HasPrefix(l, "Numérotation"):
		return "numero"
	case strings.HasPrefix(l, "Copie"), strings.HasPrefix(l, "Même"), strings.HasPrefix(l, "Fichier jumeau"):
		return "autre"
	case strings.HasPrefix(l, "EXIF : date de modification"):
		return "retouche"
	}
	return "interne"
}

// wholeHours : même minute, à un décalage de fuseau horaire près.
func wholeHours(d time.Duration) bool {
	d = absD(d)
	if d > 14*time.Hour+3*time.Minute {
		return false
	}
	// Un écart rond en demi-heures vient d'un fuseau horaire; la tolérance serrée évite les hasards.
	r := d % (30 * time.Minute)
	return d <= 3*time.Minute || r <= 10*time.Second || r >= 30*time.Minute-10*time.Second
}

func agree(a, b time.Time, prec int) bool {
	switch prec {
	case pSec, pMin:
		return wholeHours(a.Sub(b))
	case pDay:
		return absD(a.Sub(b)) <= 36*time.Hour && absD(startDay(a).Sub(startDay(b))) <= 25*time.Hour
	case pMonth:
		return a.Year() == b.Year() && a.Month() == b.Month()
	}
	return a.Year() == b.Year()
}

func startDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// judge vérifie la date retenue contre tous les autres indices.
func (it *Item) judge() {
	it.checks = nil
	it.Level = lvCheck
	if len(it.cands) == 0 {
		return
	}
	c := it.cands[0]
	fam := family(c)
	say := func(ok int, t string) { it.checks = append(it.checks, check{ok, t}) }
	if fam == "vous" {
		it.Level = lvSure
		say(1, "Date inscrite par vous")
		return
	}
	yes, no, win := 0, 0, 0
	seen := map[string]bool{fam: true}
	for _, o := range it.cands[1:] {
		f := family(o)
		if seen[f] || f == "autre" || f == "retouche" {
			continue
		}
		prec := max(c.Prec, o.Prec)
		ok := agree(c.T, o.T, prec)
		far := absD(o.T.Sub(c.T)) > 36*time.Hour && !agree(c.T, o.T, max(prec, pDay))
		switch f {
		case "gps":
			if ok {
				yes++
				say(1, "L'heure des satellites GPS concorde")
			} else if far {
				no++
				say(-1, "L'heure des satellites GPS donne une autre date")
			}
		case "google":
			if ok {
				yes++
				say(1, "La fiche Google Photos concorde")
			} else if far {
				no++
				say(-1, "La fiche Google Photos donne une autre date")
			}
		case "interne":
			if ok {
				yes++
				say(1, "Une date inscrite dans le fichier concorde")
			} else if far {
				no++
				say(-1, "Une date inscrite dans le fichier est différente")
			}
		case "nom":
			sent := o.Note != "" || it.Origin == "WhatsApp" || strings.HasPrefix(it.Origin, "Facebook")
			if ok {
				if o.Prec <= pMin {
					yes++
				}
				say(1, "Le nom du fichier concorde")
			} else if far && !(sent && o.T.After(c.T)) {
				no++
				say(-1, "Le nom du fichier donne une autre date")
			}
		case "windows":
			if ok && c.Prec <= pMin {
				yes++
				win++
				say(1, "La date du fichier dans Windows concorde")
			}
		case "dossier":
			if !strings.HasPrefix(o.Label, "Dossier") && agree(c.T, o.T, o.Prec) {
				say(1, "Le nom du dossier concorde")
			} else if o.Prec <= pMonth && far && !agree(c.T, o.T, max(o.Prec, pMonth)) {
				say(0, "Le nom du dossier évoque une autre période")
			}
		}
		seen[f] = true
	}
	if m := it.mtime; plausible(m) && c.Prec <= pDay && c.T.Sub(m) > 36*time.Hour {
		no++
		say(-1, "Le fichier existait déjà avant cette date")
	}
	switch it.seq {
	case 1:
		yes++
		say(1, "La numérotation des photos voisines concorde")
	case -1:
		no++
		say(-1, "La numérotation des photos voisines contredit cette date")
	}
	device := it.Device != "" || it.Guess != ""
	capture := strings.HasPrefix(c.Label, "EXIF : date de prise de vue") || strings.HasPrefix(c.Label, "Vidéo : date d'enregistrement")
	switch {
	case it.scanned:
		say(0, "Image numérisée : la photo papier est plus ancienne")
		it.Level = lvDeduced
	case capture && it.Device != "":
		say(1, "Inscrite par l'appareil au moment de la prise ("+it.Device+")")
		it.Level = lvSure
	case fam == "interne" && device && strings.HasPrefix(c.Label, "Vidéo"):
		say(1, "Inscrite dans la vidéo par l'appareil")
		it.Level = lvSure
	case fam == "interne" || fam == "gps" || fam == "google" || fam == "nom":
		it.Level = lvDeduced
		shared := c.Note != "" && fam == "nom" || reShared.MatchString(it.Origin)
		// Un logiciel qui convertit un fichier écrit la même date dedans et dans Windows :
		// cet accord-là ne prouve rien.
		proof := yes
		if fam == "interne" && it.Kind != "doc" {
			proof -= win
		}
		if shared && fam != "google" {
			say(0, "Peut être la date d'envoi ou de réception, pas celle de la prise")
		} else if proof >= 1 && c.Prec <= pMin {
			it.Level = lvSure
		} else if win > 0 {
			say(0, "Peut être la date d'une conversion ou d'un enregistrement")
		} else if fam == "nom" {
			say(0, "Le nom du fichier est le seul indice")
		} else {
			say(0, "Aucun appareil connu ni deuxième indice pour confirmer")
		}
	case c.Conf >= 50:
		it.Level = lvDeduced
		say(0, "Date estimée à partir d'autres fichiers ou du dossier")
	default:
		say(0, "Indices trop faibles pour s'y fier")
	}
	if it.rewritten && yes == 0 && it.Level == lvSure {
		it.Level = lvDeduced
		say(0, "Métadonnées réécrites par un logiciel, sans autre confirmation")
	}
	if c.Prec >= pMonth && it.Level > lvDeduced {
		it.Level = lvDeduced
	}
	if no > 0 {
		it.Level = lvCheck
	}
	it.yes, it.no = yes, no
}

// judgeAll applique les contrôles à tous, puis repère les horloges qui se trompent.
func judgeAll(items []*Item) {
	sequence(items)
	for _, it := range items {
		it.judge()
	}
	type cl struct{ good, wrong int }
	src := map[string]*cl{}
	for _, it := range items {
		if it.Device == "" || it.Conf >= 100 {
			continue
		}
		s := src[it.Source]
		if s == nil {
			s = &cl{}
			src[it.Source] = s
		}
		if it.no > 0 {
			s.wrong++
		} else if it.yes > 0 {
			s.good++
		}
	}
	for _, it := range items {
		if s := src[it.Source]; s != nil && it.Level == lvSure && it.yes == 0 && s.wrong >= 2 && s.wrong > s.good {
			it.Level = lvDeduced
			it.checks = append(it.checks, check{0, "L'horloge de cet appareil s'est trompée sur d'autres fichiers"})
		}
	}
	// Une copie identique a, par définition, la même histoire que l'autre.
	top := map[int]*Item{}
	for _, it := range items {
		if b := top[it.Dup]; it.Dup > 0 && (b == nil || it.Level > b.Level) {
			top[it.Dup] = it
		}
	}
	for _, it := range items {
		if b := top[it.Dup]; it.Dup > 0 && it.Level < b.Level && it.no == 0 && it.created.Equal(b.created) {
			it.Level = b.Level
			it.checks = append(it.checks, check{1, "Copie identique d'un fichier dont la date est mieux établie"})
		}
	}
	for _, it := range items {
		sort.SliceStable(it.checks, func(a, b int) bool { return rank(it.checks[a].OK) < rank(it.checks[b].OK) })
		it.Warn = nil
		for _, c := range it.checks {
			if c.OK < 0 {
				it.Warn = append(it.Warn, c.T)
			}
		}
		if it.Level < lvSure && len(it.Warn) == 0 && it.cands[0].Note != "" {
			it.Warn = append(it.Warn, it.cands[0].Note)
		}
		if it.Cloud {
			it.Warn = append(it.Warn, "Fichier seulement dans le nuage : téléchargez-le pour lire ses métadonnées")
		}
	}
}

func rank(n int) int { return map[int]int{-1: 0, 1: 1, 0: 2}[n] }

// sequence compare chaque date à celles des fichiers numérotés juste avant et juste après.
func sequence(items []*Item) {
	type el struct {
		n  int
		it *Item
	}
	by := map[string][]el{}
	for _, it := range items {
		it.seq = 0
		if it.Conf < 60 || it.Conf >= 100 || it.Prec > pMin || family(it.cands[0]) == "numero" {
			continue
		}
		if m := reNum.FindStringSubmatch(stemOf(it.Name)); m != nil {
			k := it.Dir + "\x00" + m[1]
			by[k] = append(by[k], el{atoi(m[2]), it})
		}
	}
	for _, g := range by {
		sort.SliceStable(g, func(a, b int) bool { return g[a].n < g[b].n })
		for i := 1; i+1 < len(g); i++ {
			p, x, n := g[i-1], g[i], g[i+1]
			if x.n == p.n || x.n == n.n || x.n-p.n > 5 || n.n-x.n > 5 {
				continue
			}
			gap := n.it.created.Sub(p.it.created)
			if gap < 0 || gap > 48*time.Hour {
				continue
			}
			t := x.it.created
			if !t.Before(p.it.created) && !t.After(n.it.created) {
				x.it.seq = 1
			} else if t.Before(p.it.created.Add(-7*24*time.Hour)) || t.After(n.it.created.Add(7*24*time.Hour)) {
				x.it.seq = -1
			}
		}
	}
}

func levelName(l int) string {
	return [...]string{"", "À vérifier", "Déduite", "Fiable"}[l]
}

func trustSummary(items []*Item) string {
	var n [4]int
	for _, it := range items {
		n[it.Level]++
	}
	return fmt.Sprintf("%d fiables, %d déduites, %d à vérifier", n[3], n[2], n[1])
}
