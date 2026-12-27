package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Identifiants uniques inscrits par les appareils et les logiciels : deux fichiers qui en
// partagent un viennent de la même prise de vue, de la même rafale ou du même original.
var idTags = []struct{ kind, label string }{
	{"BurstUUID", "Même rafale"}, {"BurstID", "Même rafale"},
	{"ContentIdentifier", "Même Live Photo (photo et vidéo)"}, {"MediaGroupUUID", "Même Live Photo (photo et vidéo)"},
	{"PhotoIdentifier", "Même identifiant de photo"},
	{"ImageUniqueID", "Même identifiant d'image"}, {"MediaUniqueID", "Même identifiant de vidéo"},
	{"OriginalDocumentID", "Même original (retouche)"}, {"DocumentID", "Même original (retouche)"}, {"DerivedFromDocumentID", "Même original (retouche)"},
}

var reNotID = regexp.MustCompile(`^[0\-\s]*$`)

func readLinks(it *Item, tg Tags) {
	for _, t := range idTags {
		v := tg.any(t.kind)
		// Certains téléphones mettent ici un code de modèle, identique pour toutes leurs photos.
		if len(v) < 16 || reNotID.MatchString(v) {
			continue
		}
		ns := t.label
		it.ids = append(it.ids, [2]string{ns + "\x00" + strings.ToLower(v), t.label})
	}
	if d := tg.any("JPEGDigest"); d != "" && !strings.Contains(d, "Independent JPEG Group") {
		it.enc = d
	}
	if it.Kind == "video" {
		p := []string{tg.any("HandlerVendorID"), tg.any("CompressorName"), tg.any("MajorBrand"), tg.any("Encoder"), tg.any("VideoFrameRate"), tg.any("AudioFormat"), it.Dims}
		if tg.any("CompressorName") != "" || tg.any("Encoder") != "" {
			it.enc = strings.Join(p, "|")
		}
	}
	it.rewritten = reRewrite.MatchString(tg.any("XMPToolkit"))
	it.artist = tg.any("Artist", "Creator", "By-line", "CameraOwnerName", "OwnerName", "Author")
}

// linkAll calcule la source probable et la série de chaque fichier, après l'analyse des dates.
func linkAll(items []*Item) {
	// Une signature d'encodage qui n'appartient qu'à un seul appareil le trahit, même sans métadonnées.
	owner, cnt := map[string]string{}, map[string]int{}
	for _, it := range items {
		if it.enc == "" || it.Device == "" {
			continue
		}
		if o, ok := owner[it.enc]; ok && o != it.Device {
			owner[it.enc] = "\x00"
		} else {
			owner[it.enc] = it.Device
		}
		cnt[it.enc]++
	}
	for _, it := range items {
		it.Guess = ""
		if o := owner[it.enc]; it.Device == "" && it.enc != "" && o != "" && o != "\x00" && cnt[it.enc] >= 3 {
			it.Guess = o
		}
		switch {
		case it.Device != "" && it.Serial != "":
			it.Source = it.Device + " · n° " + it.Serial
		case it.Device != "" && it.artist != "":
			it.Source = it.Device + " · " + it.artist
		case it.Device != "":
			it.Source = it.Device
		case it.Guess != "":
			it.Source = "Probablement " + it.Guess
		default:
			it.Source = it.Origin
		}
	}
	// Union des fichiers d'une même série.
	up := make([]int, len(items))
	for i := range up {
		up[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		for up[i] != i {
			up[i] = up[up[i]]
			i = up[i]
		}
		return i
	}
	join := func(a, b int) {
		if x, y := root(a), root(b); x != y {
			up[max(x, y)] = min(x, y)
		}
	}
	first := map[string]int{}
	idc := map[string]int{}
	for _, it := range items {
		for _, d := range it.ids {
			idc[d[0]]++
		}
	}
	bySrc := map[string][]int{}
	num := map[string][]int{}
	for i, it := range items {
		for _, d := range it.ids {
			if idc[d[0]] > 500 { // valeur commune, donc pas un vrai identifiant
				continue
			}
			if j, ok := first[d[0]]; ok {
				join(i, j)
			} else {
				first[d[0]] = i
			}
		}
		if it.Dup > 0 {
			k := "dup" + strconv.Itoa(it.Dup)
			if j, ok := first[k]; ok {
				join(i, j)
			} else {
				first[k] = i
			}
		}
		if it.Conf < 60 || it.Prec > pMin {
			continue
		}
		if s := strings.TrimPrefix(it.Source, "Probablement "); s != "" && it.Device+it.Guess != "" {
			bySrc[s] = append(bySrc[s], i)
		}
		if m := reNum.FindStringSubmatch(baseStem(it.Name)); m != nil {
			num[it.Dir+"\x00"+m[1]] = append(num[it.Dir+"\x00"+m[1]], i)
		}
	}
	const gap = 15 * time.Minute
	for _, g := range bySrc {
		sort.Slice(g, func(a, b int) bool { return items[g[a]].created.Before(items[g[b]].created) })
		for k := 1; k < len(g); k++ {
			if items[g[k]].created.Sub(items[g[k-1]].created) <= gap {
				join(g[k-1], g[k])
			}
		}
	}
	seq := func(i int) int { return atoi(reNum.FindStringSubmatch(baseStem(items[i].Name))[2]) }
	for _, g := range num {
		sort.Slice(g, func(a, b int) bool { return seq(g[a]) < seq(g[b]) })
		for k := 1; k < len(g); k++ {
			a, b := items[g[k-1]], items[g[k]]
			if a.Device != "" && b.Device != "" && a.Source != b.Source {
				continue
			}
			if seq(g[k])-seq(g[k-1]) <= 3 && absD(b.created.Sub(a.created)) <= gap {
				join(g[k-1], g[k])
			}
		}
	}
	size := map[int]int{}
	for i := range items {
		size[root(i)]++
	}
	n := 0
	id := map[int]int{}
	for i, it := range items {
		it.Series = 0
		if r := root(i); size[r] > 1 {
			if id[r] == 0 {
				n++
				id[r] = n
			}
			it.Series = id[r]
		}
	}
}

type related struct {
	ID    int      `json:"id"`
	Score int      `json:"score"`
	Why   []string `json:"why"`
}

func meters(a, b *Item) float64 {
	la1, e1 := strconv.ParseFloat(a.Lat, 64)
	lo1, e2 := strconv.ParseFloat(a.Lon, 64)
	la2, e3 := strconv.ParseFloat(b.Lat, 64)
	lo2, e4 := strconv.ParseFloat(b.Lon, 64)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		return -1
	}
	const r = math.Pi / 180
	h := math.Pow(math.Sin((la2-la1)*r/2), 2) + math.Cos(la1*r)*math.Cos(la2*r)*math.Pow(math.Sin((lo2-lo1)*r/2), 2)
	return 2 * 6371000 * math.Asin(math.Min(1, math.Sqrt(h)))
}

// relatedTo compare un fichier à tous les autres et explique chaque lien.
func relatedTo(x *Item, items []*Item) []related {
	out := []related{}
	mx := reNum.FindStringSubmatch(baseStem(x.Name))
	for _, o := range items {
		if o.ID == x.ID {
			continue
		}
		s := 0
		var why []string
		add := func(p int, t string) { s += p; why = append(why, t) }
		if x.Dup > 0 && x.Dup == o.Dup {
			add(100, "Copie identique")
		}
		done := map[string]bool{}
		for _, a := range x.ids {
			for _, b := range o.ids {
				if a[0] == b[0] && !done[a[1]] {
					done[a[1]] = true
					add(90, a[1])
				}
			}
		}
		if x.Near > 0 && x.Near == o.Near {
			if x.NearKind == nearVersion {
				add(85, "Même image, autre version")
			} else {
				add(60, "Prise très semblable")
			}
		}
		if x.Dir == o.Dir && x.Dup == 0 && baseStem(x.Name) == baseStem(o.Name) {
			add(60, "Même nom de base")
		}
		if x.Serial != "" && x.Serial == o.Serial && x.Device == o.Device {
			add(35, "Même appareil (numéro de série)")
		} else if x.Device != "" && x.Device == o.Device && (x.Serial == "" || o.Serial == "") {
			add(12, "Même modèle d'appareil")
		} else if x.enc != "" && x.enc == o.enc && (x.Device == "" || o.Device == "") {
			add(15, "Même signature d'encodage")
		}
		if x.artist != "" && strings.EqualFold(x.artist, o.artist) {
			add(12, "Même auteur")
		}
		if x.Conf >= 60 && o.Conf >= 60 && x.Prec <= pMin && o.Prec <= pMin {
			d := absD(x.created.Sub(o.created))
			switch {
			case d <= 3*time.Second:
				add(30, "Au même instant")
			case d <= 2*time.Minute:
				add(24, "À moins de 2 minutes")
			case d <= 15*time.Minute:
				add(16, "À moins de 15 minutes")
			case d <= 3*time.Hour:
				add(6, "À moins de 3 heures")
			}
		}
		if m := meters(x, o); m >= 0 && m <= 200 {
			add(10, "Même endroit (moins de 200 m)")
		}
		if x.Dir == o.Dir && mx != nil {
			if mo := reNum.FindStringSubmatch(baseStem(o.Name)); mo != nil && mo[1] == mx[1] {
				if d := atoi(mx[2]) - atoi(mo[2]); d != 0 && d >= -3 && d <= 3 {
					add(18, "Numéros qui se suivent")
				}
			}
		}
		if x.Series > 0 && x.Series == o.Series {
			s += 10
		}
		if s >= 28 && len(why) > 0 {
			out = append(out, related{o.ID, min(s, 100), why})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score > out[b].Score })
	return out[:min(len(out), 24)]
}

// story traduit les balises utiles en phrases courtes, sans jargon.
func story(it *Item, tg Tags) [][2]string {
	var out [][2]string
	add := func(l, v string) {
		if v != "" {
			out = append(out, [2]string{l, v})
		}
	}
	f := func(k string) (float64, bool) {
		v, e := strconv.ParseFloat(strings.Fields(tg.any(k) + " x")[0], 64)
		return v, e == nil
	}
	if v, ok := f("GPSAltitude"); ok {
		add("Altitude", fmt.Sprintf("%.0f m", v))
	}
	if v, ok := f("GPSImgDirection"); ok {
		c := []string{"nord", "nord-est", "est", "sud-est", "sud", "sud-ouest", "ouest", "nord-ouest"}[int(math.Mod(v+22.5, 360)/45)%8]
		add("Direction visée", fmt.Sprintf("%.0f° (%s)", v, c))
	}
	if v, ok := f("GPSSpeed"); ok && v > 0.5 {
		add("Vitesse de déplacement", strings.TrimSpace(fmt.Sprintf("%.0f %s", v, tg.any("GPSSpeedRef"))))
	}
	add("Précision du GPS", tg.any("GPSHPositioningError"))
	add("Fuseau horaire", tg.any("OffsetTimeOriginal", "OffsetTime", "TimeZone"))
	add("Compteur de déclenchements", tg.any("ShutterCount"))
	add("Numéro de fichier de l'appareil", tg.any("ImageNumber", "FileNumber"))
	add("Flash", tg.any("Flash"))
	add("Mode d'exposition", tg.any("ExposureProgram"))
	add("Scène", tg.any("SceneCaptureType", "SceneType"))
	add("Mise au point", tg.any("SubjectDistance", "FocusDistance"))
	add("Zoom numérique", tg.any("DigitalZoomRatio"))
	add("Focale équivalente 35 mm", tg.any("FocalLengthIn35mmFormat"))
	add("Température de l'appareil", tg.any("CameraTemperature"))
	add("Orientation", tg.any("Orientation", "Rotation"))
	add("Codec vidéo", tg.any("CompressorName", "VideoCodecID", "VideoCodec", "CompressorID"))
	add("Images par seconde", tg.any("VideoFrameRate", "FrameRate"))
	add("Débit", tg.any("AvgBitrate", "NominalVideoBitrate"))
	add("Son", tg.any("AudioFormat", "AudioCodecID", "AudioCodec", "AudioEncoding"))
	add("Canaux audio", tg.any("AudioChannels"))
	add("Échantillonnage du son", tg.any("AudioSampleRate"))
	add("Conteneur", tg.any("MajorBrand"))
	add("Système", tg.any("HostComputer", "AndroidVersion"))
	add("Qualité JPEG estimée", tg.any("JPEGQualityEstimate"))
	add("Signature d'encodage", tg.any("JPEGDigest"))
	add("Profil de couleur", tg.any("ProfileDescription", "ColorSpace"))
	add("Historique de retouche", tg.any("HistorySoftwareAgent", "HistoryAction"))
	add("Mots-clés", tg.any("Subject", "Keywords"))
	add("Note", tg.any("Rating"))
	add("Titre", tg.any("Title", "ObjectName", "Headline"))
	add("Description", tg.any("ImageDescription", "Description", "Caption-Abstract", "UserComment"))
	if it.Guess != "" {
		add("Appareil probable", it.Guess+", d'après la signature d'encodage")
	}
	if n := len(it.ids); n > 0 {
		add("Identifiants uniques", strconv.Itoa(n))
	}
	return out
}

func seriesTitle(g []*Item) string {
	t := groupTitle(g, func(i *Item) string { return i.C })
	if d := g[0].Device; d != "" && sameTitle(g) == "" {
		return clean(d) + " - " + t
	}
	return t
}
