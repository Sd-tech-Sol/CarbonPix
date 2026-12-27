package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Précision d'une date trouvée.
const (
	pSec   = 0
	pMin   = 1
	pDay   = 2
	pMonth = 3
	pYear  = 4
)

// Cand est une date de création possible, avec sa provenance et sa fiabilité.
type Cand struct {
	Label string    `json:"label"`
	T     time.Time `json:"t"` // instant, dans le fuseau du lieu de prise de vue
	Prec  int       `json:"prec"`
	Conf  int       `json:"conf"`
	Note  string    `json:"note,omitempty"`
}

var reDate = regexp.MustCompile(`^\s*(\d{4})(?:[:\-/](\d{1,2})(?:[:\-/](\d{1,2})(?:[ T]+(\d{1,2}):(\d{2})(?::(\d{2})(?:[.,](\d+))?)?)?)?)?\s*(Z|[+\-]\d{2}:?\d{2})?`)

// parseMeta lit une date au format des métadonnées. hasOff indique un fuseau explicite.
func parseMeta(s string, loc *time.Location) (t time.Time, prec int, hasOff, ok bool) {
	m := reDate.FindStringSubmatch(s)
	if m == nil {
		return
	}
	n := func(i, def int) int {
		if m[i] == "" {
			return def
		}
		v, _ := strconv.Atoi(m[i])
		return v
	}
	y, mo, d := n(1, 0), n(2, 1), n(3, 1)
	h, mi, se := n(4, 0), n(5, 0), n(6, 0)
	switch {
	case m[2] == "":
		prec = pYear
	case m[3] == "":
		prec = pMonth
	case m[4] == "":
		prec = pDay
	case m[6] == "":
		prec = pMin
	}
	ns := 0
	if m[7] != "" {
		f := (m[7] + "000000000")[:9]
		ns, _ = strconv.Atoi(f)
	}
	if m[8] != "" && prec <= pMin {
		hasOff = true
		off := 0
		if m[8] != "Z" {
			z := strings.ReplaceAll(m[8][1:], ":", "")
			hh, _ := strconv.Atoi(z[:2])
			mm, _ := strconv.Atoi(z[2:])
			off = hh*3600 + mm*60
			if m[8][0] == '-' {
				off = -off
			}
		}
		loc = time.FixedZone("", off)
	}
	t, ok = mk(y, mo, d, h, mi, se, ns, loc)
	return
}

func mk(y, mo, d, h, mi, s, ns int, loc *time.Location) (time.Time, bool) {
	if mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || s > 60 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(mo), d, h, mi, s, ns, loc)
	if t.Day() != d && h < 23 {
		return time.Time{}, false // 31 février, etc.
	}
	return t, plausible(t)
}

func plausible(t time.Time) bool {
	y := t.Year()
	if y < 1826 || t.After(time.Now().Add(48*time.Hour)) {
		return false
	}
	// Valeurs « vides » connues des appareils et des logiciels
	u := t.UTC()
	for _, z := range []time.Time{time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC), time.Unix(0, 0), time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)} {
		d := u.Sub(z)
		if d < 0 {
			d = -d
		}
		if d < 26*time.Hour {
			return false
		}
	}
	return true
}

// ---------- Dates dans les noms de fichiers ----------

var (
	reFull   = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)[-_. ]?(0[1-9]|1[0-2])[-_. ]?(0[1-9]|[12]\d|3[01])(\D{0,6}?)([01]?\d|2[0-3])[-_.:hH ]?([0-5]\d)[-_.:mM' ]?([0-5]\d)(.*)$`)
	reDay    = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)([-_. ]?)(0[1-9]|1[0-2])([-_. ]?)(0[1-9]|[12]\d|3[01])(?:\D|$)`)
	reEuro   = regexp.MustCompile(`(?:^|\D)(\d{1,2})[-_.](\d{1,2})[-_.]((?:19|20)\d\d)(?:\D|$)`)
	reEpoch  = regexp.MustCompile(`(?:^|\D)(1\d{12})(?:\D|$)`)
	reEpochS = regexp.MustCompile(`^(?:\D{0,12})(1\d{9})$`)
	reYM     = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)[-_. ](0[1-9]|1[0-2])(?:\D|$)`)
	reY      = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)(?:\D|$)`)
	reMonNum = regexp.MustCompile(`^(0?[1-9]|1[0-2])(?:\D|$)`)
	reAMPM   = regexp.MustCompile(`(?i)^\s*([ap])\.?m\b`)
)

func fromName(stem string, loc *time.Location) (c Cand, ok bool) {
	pixel := strings.HasPrefix(strings.ToUpper(stem), "PXL_")
	if m := reFull.FindStringSubmatch(stem); m != nil {
		h := atoi(m[5])
		if a := reAMPM.FindStringSubmatch(m[8]); a != nil {
			if strings.EqualFold(a[1], "p") && h < 12 {
				h += 12
			} else if strings.EqualFold(a[1], "a") && h == 12 {
				h = 0
			}
		}
		l := loc
		if pixel {
			l = time.UTC // les Google Pixel nomment leurs fichiers en heure universelle
		}
		if t, k := mk(atoi(m[1]), atoi(m[2]), atoi(m[3]), h, atoi(m[6]), atoi(m[7]), 0, l); k && t.Year() >= 1950 {
			return Cand{Label: "Nom du fichier (date et heure)", T: t.In(loc), Conf: 78}, true
		}
	}
	if m := reDay.FindStringSubmatch(stem); m != nil && (m[2] == "") == (m[4] == "") {
		if t, k := mk(atoi(m[1]), atoi(m[3]), atoi(m[5]), 12, 0, 0, 0, loc); k {
			return Cand{Label: "Nom du fichier (date seulement)", T: t, Prec: pDay, Conf: 68}, true
		}
	}
	if m := reEuro.FindStringSubmatch(stem); m != nil {
		a, b := atoi(m[1]), atoi(m[2])
		conf, note := 64, ""
		if a <= 12 && b <= 12 && a != b {
			conf, note = 52, "Jour et mois ambigus : lu comme jour-mois-année"
		} else if b > 12 {
			a, b = b, a
		}
		if t, k := mk(atoi(m[3]), b, a, 12, 0, 0, 0, loc); k {
			return Cand{Label: "Nom du fichier (date seulement)", T: t, Prec: pDay, Conf: conf, Note: note}, true
		}
	}
	lo := time.Date(2005, 1, 1, 0, 0, 0, 0, time.UTC)
	if m := reEpoch.FindStringSubmatch(stem); m != nil {
		v, _ := strconv.ParseInt(m[1], 10, 64)
		if t := time.UnixMilli(v).In(loc); t.After(lo) && plausible(t) {
			return Cand{Label: "Nom du fichier (horodatage numérique)", T: t, Conf: 66, Note: "Souvent la date d'envoi ou de téléchargement"}, true
		}
	}
	if m := reEpochS.FindStringSubmatch(stem); m != nil {
		v, _ := strconv.ParseInt(m[1], 10, 64)
		if t := time.Unix(v, 0).In(loc); t.After(lo) && plausible(t) {
			return Cand{Label: "Nom du fichier (horodatage numérique)", T: t, Conf: 54, Note: "Souvent la date d'envoi ou de téléchargement"}, true
		}
	}
	return
}

var monthNames = map[string]int{"janvier": 1, "fevrier": 2, "mars": 3, "avril": 4, "mai": 5, "juin": 6, "juillet": 7, "aout": 8, "septembre": 9, "octobre": 10, "novembre": 11, "decembre": 12,
	"january": 1, "february": 2, "march": 3, "april": 4, "may": 5, "june": 6, "july": 7, "august": 8, "september": 9, "october": 10, "november": 11, "december": 12}
var deaccent = strings.NewReplacer("é", "e", "è", "e", "ê", "e", "û", "u", "ù", "u", "É", "e", "Û", "u", "à", "a", "e\u0301", "e", "u\u0302", "u")
var reWord = regexp.MustCompile(`[a-z]+`)

func monthWord(s string) int {
	for _, w := range reWord.FindAllString(strings.ToLower(deaccent.Replace(s)), -1) {
		if m := monthNames[w]; m > 0 {
			return m
		}
	}
	return 0
}

// fromFolders cherche une date dans les noms de dossiers, du plus proche au plus éloigné.
func fromFolders(dir string, fsT time.Time, loc *time.Location) (Cand, bool) {
	parts := strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == '\\' })
	for i := len(parts) - 1; i >= 0 && i >= len(parts)-4; i-- {
		p := parts[i]
		if m := reDay.FindStringSubmatch(p); m != nil && (m[2] == "") == (m[4] == "") {
			if t, k := mk(atoi(m[1]), atoi(m[3]), atoi(m[5]), 12, 0, 0, 0, loc); k {
				return Cand{Label: "Nom du dossier « " + p + " »", T: t, Prec: pDay, Conf: 50}, true
			}
		}
		y, mo := 0, 0
		if m := reYM.FindStringSubmatch(p); m != nil {
			y, mo = atoi(m[1]), atoi(m[2])
		} else if m := reY.FindStringSubmatch(p); m != nil {
			y = atoi(m[1])
			mo = monthWord(p)
			if mo == 0 && i+1 < len(parts) {
				q := parts[i+1]
				if mm := reMonNum.FindStringSubmatch(q); mm != nil {
					mo = atoi(mm[1])
				} else {
					mo = monthWord(q)
				}
			}
		}
		if y < 1900 || y > time.Now().Year() {
			continue
		}
		inside := fsT.Year() == y && (mo == 0 || int(fsT.Month()) == mo)
		if inside {
			return Cand{Label: "Dossier « " + p + " » et date du fichier, qui concordent", T: fsT, Conf: 56}, true
		}
		if mo > 0 {
			if t, k := mk(y, mo, 1, 0, 0, 0, 0, loc); k {
				return Cand{Label: "Nom du dossier « " + p + " »", T: t, Prec: pMonth, Conf: 40, Note: "Le mois seulement est connu"}, true
			}
		}
		if t, k := mk(y, 1, 1, 0, 0, 0, 0, loc); k && mo == 0 {
			return Cand{Label: "Nom du dossier « " + p + " »", T: t, Prec: pYear, Conf: 34, Note: "L'année seulement est connue"}, true
		}
	}
	return Cand{}, false
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// ---------- Métadonnées ----------

type Tags map[string]string

func (t Tags) get(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(t[k]); v != "" && v != "0" && !strings.HasPrefix(v, "0000:00") {
			return v
		}
	}
	return ""
}

// any retourne la première valeur du nom de balise, tous groupes confondus.
func (t Tags) any(names ...string) string {
	for _, n := range names {
		var ks []string
		for k := range t {
			if strings.HasSuffix(k, ":"+n) {
				ks = append(ks, k)
			}
		}
		sort.Strings(ks)
		if v := t.get(ks...); v != "" {
			return v
		}
	}
	return ""
}

// Ces marques écrivent l'heure locale dans un champ censé être en heure universelle.
var reLocalQT = regexp.MustCompile(`(?i)gopro|canon|nikon|panasonic|fuji|olympus|dji|pentax|ricoh|casio|kodak|leica|insta360`)
var reScanner = regexp.MustCompile(`(?i)scan|perfection|filmscan|coolscan|opticfilm|mfp|mfc-|officejet|laserjet|imagerunner`)

func metaCands(tg Tags, nameC *Cand, loc *time.Location, device string) (out []Cand, scanned bool) {
	scanned = reScanner.MatchString(device) || strings.Contains(strings.ToLower(tg.any("FileSource")), "scanner")
	add := func(val, label string, conf int, l *time.Location) {
		if val == "" {
			return
		}
		t, p, _, ok := parseMeta(val, l)
		if !ok {
			return
		}
		if l == time.UTC {
			t = t.In(loc)
		}
		if p == pDay {
			conf -= 12
			t = t.Add(12 * time.Hour)
		} else if p >= pMonth {
			conf -= 35
		}
		c := Cand{Label: label, T: t, Prec: p, Conf: conf}
		out = append(out, c)
	}
	exif := func(base, sub, off string) string {
		v := tg.get(base)
		if v == "" || len(v) < 19 {
			return v
		}
		if s := tg.any(sub); s != "" && !strings.Contains(v, ".") {
			v = v[:19] + "." + s + v[19:]
		}
		if o := tg.any(off); o != "" && !regexp.MustCompile(`[+\-Z]\d*:?\d*$`).MatchString(v) {
			v += o
		}
		return v
	}
	dto := exif("ExifIFD:DateTimeOriginal", "SubSecTimeOriginal", "OffsetTimeOriginal")
	if dto == "" {
		dto = tg.get("IFD0:DateTimeOriginal", "SubIFD:DateTimeOriginal")
	}
	add(dto, "EXIF : date de prise de vue", 97, loc)
	add(tg.get("Keys:CreationDate", "UserData:DateTimeOriginal", "ItemList:ContentCreateDate"), "Vidéo : date d'enregistrement", 96, loc)
	add(tg.get("H264:DateTimeOriginal", "RIFF:DateTimeOriginal", "M2TS:DateTimeOriginal"), "Vidéo : date d'enregistrement", 94, loc)
	add(tg.get("Matroska:DateTimeOriginal", "ASF:CreationDate"), "Vidéo : date d'enregistrement", 88, time.UTC)

	// QuickTime / MP4 : en principe en heure universelle
	qt := func(val, label string, conf int) {
		if val == "" {
			return
		}
		u, _, off, ok := parseMeta(val, time.UTC)
		if !ok {
			return
		}
		note := "Heure universelle convertie en heure locale"
		w := time.Date(u.Year(), u.Month(), u.Day(), u.Hour(), u.Minute(), u.Second(), 0, loc)
		t := u.In(loc)
		if !off {
			near := func(a, b time.Time) bool { d := a.Sub(b); return d < 3*time.Minute && d > -3*time.Minute }
			if nameC != nil && nameC.Prec == pSec {
				if near(w, nameC.T) && !near(t, nameC.T) {
					t, note = w, "Heure locale, confirmée par le nom du fichier"
				}
			} else if reLocalQT.MatchString(device) {
				t, note = w, "Heure locale de l'appareil"
			}
		}
		out = append(out, Cand{Label: label, T: t, Conf: conf, Note: note})
	}
	qt(tg.get("QuickTime:CreateDate"), "Vidéo : date de création interne", 90)
	qt(tg.any("MediaCreateDate"), "Vidéo : date de création de la piste", 87)

	gd := tg.get("Composite:GPSDateTime", "XMP-exif:GPSDateTime")
	add(gd, "GPS : heure satellite", 92, time.UTC)
	cd := exif("ExifIFD:CreateDate", "SubSecTimeDigitized", "OffsetTimeDigitized")
	add(cd, "EXIF : date de numérisation", 89, loc)
	add(tg.get("XMP-exif:DateTimeOriginal"), "XMP : date de prise de vue", 92, loc)
	add(tg.get("XMP-photoshop:DateCreated"), "XMP : date de création", 88, loc)
	ip := tg.get("IPTC:DateCreated")
	if ip != "" {
		if tm := tg.get("IPTC:TimeCreated"); tm != "" {
			ip += " " + tm
		}
		add(ip, "IPTC : date de création", 87, loc)
	}
	add(tg.get("XMP-xmp:CreateDate"), "XMP : date de création du fichier", 83, loc)
	add(tg.get("PDF:CreateDate", "XML:CreateDate", "FlashPix:CreateDate", "XMP-dc:Date"), "Document : date de création", 90, loc)
	add(tg.any("CreationTime"), "PNG : date de création", 85, loc)
	add(tg.any("RecordingTime", "OriginalReleaseTime"), "Audio : date d'enregistrement", 70, loc)
	add(tg.get("PNG:CreateDate"), "PNG : date de création", 85, loc)
	mdc := 58
	if reEditor.MatchString(tg.any("Software", "CreatorTool")) {
		mdc = 42
	}
	if md := tg.get("IFD0:ModifyDate"); md != "" {
		n := len(out)
		add(md, "EXIF : date de modification", mdc, loc)
		if len(out) > n {
			out[n].Note = "Créé à cette date ou avant"
		}
	}
	if scanned {
		for i := range out {
			out[i].Conf = min(out[i].Conf, 60)
			out[i].Note = "Date de numérisation : la photo papier est plus ancienne"
		}
	}
	return
}

var reEditor = regexp.MustCompile(`(?i)photoshop|lightroom|gimp|snapseed|picasa|paint|affinity|capture one|canva|premiere|davinci|lavf|handbrake|imovie|final cut|capcut|vsco|facetune|darktable|luminar|photos? \d|pixelmator|inshot|filmora`)

// modification : la date interne la plus récente, sinon celle de Windows.
func modified(tg Tags, created, mtime time.Time, loc *time.Location) (time.Time, string, bool) {
	var best time.Time
	src := ""
	for _, k := range []struct {
		k, l string
		utc  bool
	}{{"XMP-xmp:ModifyDate", "XMP", false}, {"XMP-xmp:MetadataDate", "XMP", false}, {"IFD0:ModifyDate", "EXIF", false}, {"QuickTime:ModifyDate", "vidéo", true},
		{"PDF:ModifyDate", "document", false}, {"XML:ModifyDate", "document", false}, {"FlashPix:ModifyDate", "document", false}, {"PNG:ModifyDate", "PNG", false}} {
		v := tg.get(k.k)
		if v == "" {
			continue
		}
		l := loc
		if k.utc {
			l = time.UTC
		}
		if t, p, _, ok := parseMeta(v, l); ok && p <= pMin && t.After(best) {
			best, src = t.In(loc), "Métadonnées "+k.l
		}
	}
	soft := tg.any("Software", "CreatorTool")
	edited := reEditor.MatchString(soft)
	if !best.IsZero() && best.Sub(created) > 10*time.Minute && !strings.Contains(src, "vidéo") {
		return best, src, true
	}
	return mtime.In(loc), "Date de modification Windows", edited
}

func wall(t time.Time) string { return t.Format("2006-01-02T15:04:05") }

func gapText(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	j := int(d.Hours() / 24)
	switch {
	case j >= 730:
		return fmt.Sprintf("%d ans", j/365)
	case j >= 60:
		return fmt.Sprintf("%d mois", j/30)
	}
	return fmt.Sprintf("%d jours", max(j, 1))
}

func stemOf(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }
