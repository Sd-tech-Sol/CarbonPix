package main

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Fiche technique : tout ce qu'un fichier dit de lui-même, et ce que l'image permet de mesurer.

type specRow struct {
	L string `json:"l"`
	V string `json:"v"`
	N string `json:"n,omitempty"` // précision
}
type specSec struct {
	T    string    `json:"t"`
	Rows []specRow `json:"rows"`
}
type specOut struct {
	Chips  []string    `json:"chips"`
	Secs   []specSec   `json:"secs"`
	Raw    [][3]string `json:"-"`
	NbTags int         `json:"nb"`
}

// Le dictionnaire anglais vit dans l'interface ; on relit le même ici.
var dictEN = func() map[string]string {
	m := map[string]string{}
	if i := strings.Index(string(page), "const EN={"); i >= 0 {
		json.NewDecoder(strings.NewReader(string(page)[i+9:])).Decode(&m)
	}
	return m
}()

type lang string

func (l lang) w(s string) string {
	if l == "en" {
		if v := dictEN[s]; v != "" {
			return v
		}
	}
	return s
}

func (l lang) num(v float64, dec int) string {
	s := strconv.FormatFloat(v, 'f', dec, 64)
	if dec > 0 {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if l == "en" {
		return s
	}
	return strings.Replace(s, ".", ",", 1)
}

func (l lang) grp(n int64) string {
	s, sep := strconv.FormatInt(n, 10), "\u202f"
	if l == "en" {
		sep = ","
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + sep + s[i:]
	}
	return s
}

func (l lang) bytes(n int64) string {
	s := human(n)
	if l == "en" {
		s = strings.Replace(strings.Replace(s, ",", ".", 1), "o", "B", 1)
	}
	return s
}

type rawTag struct{ G, Name, Desc, Val, Num string }

// readRaw lit toutes les métadonnées en une fois : nom, libellé, valeur lisible et valeur brute.
func readRaw(it *Item, l lang, deep bool) ([]rawTag, error) {
	a := []string{"-j", "-l", "-a", "-G1", "-api", "geolocation"}
	if l != "en" {
		a = append(a, "-lang", "fr")
	}
	a = append(a, commonArgs...)
	if deep {
		a = append(a, "-ee", "-u", "-JPEGDigest", "-JPEGQualityEstimate", "-all")
	}
	b, e := uiExif(append(a, it.path))
	if e != nil {
		return nil, e
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	d.Token()
	d.Token()
	var out []rawTag
	flat := func(v any) string {
		if x, is := v.([]any); is {
			p := make([]string, len(x))
			for i := range x {
				p[i] = fmt.Sprint(x[i])
			}
			return strings.Join(p, ", ")
		}
		return fmt.Sprint(v)
	}
	for d.More() {
		k, e := d.Token()
		var v any
		if e != nil || d.Decode(&v) != nil {
			break
		}
		g, n, ok := strings.Cut(fmt.Sprint(k), ":")
		if !ok || n == "ExifToolVersion" || g == "ExifTool" && !strings.HasPrefix(n, "Geo") {
			continue
		}
		t := rawTag{G: g, Name: n, Desc: n}
		if o, is := v.(map[string]any); is {
			if x, _ := o["desc"].(string); x != "" {
				t.Desc = x
			}
			t.Val = flat(o["val"])
			t.Num = t.Val
			if x, ok := o["num"]; ok {
				t.Num = flat(x)
			}
		} else {
			t.Val = flat(v)
			t.Num = t.Val
		}
		out = append(out, t)
	}
	return out, nil
}

func rawTable(ts []rawTag) [][3]string {
	out := make([][3]string, 0, len(ts))
	for _, t := range ts {
		s := t.Val
		if r := []rune(s); len(r) > 600 {
			s = string(r[:600]) + "…"
		}
		out = append(out, [3]string{t.G, t.Desc, s})
	}
	return out
}

type tagset struct{ num, val Tags }

func (t tagset) n(names ...string) (float64, bool) {
	for _, k := range names {
		if f := strings.Fields(strings.ReplaceAll(t.num.any(k), ",", " ")); len(f) > 0 {
			if v, e := strconv.ParseFloat(f[0], 64); e == nil && !math.IsInf(v, 0) && !math.IsNaN(v) {
				return v, true
			}
		}
	}
	return 0, false
}

func (t tagset) s(names ...string) string {
	v := ""
	for _, n := range names { // une valeur illisible laisse la place à la suivante
		if x := strings.TrimSpace(t.val.any(n)); len(x) > 1 && !strings.ContainsFunc(x, func(r rune) bool { return r < 32 }) {
			v = x
			break
		} else if len(x) == 1 && x[0] >= '0' && x[0] <= '9' {
			v = x
			break
		}
	}
	if strings.HasPrefix(strings.ToLower(v), "unknown") || strings.HasPrefix(v, "(Binary data") || v == "undef" || v == "n/a" {
		return ""
	}
	return v
}

var ratios = []struct {
	n string
	v float64
}{{"1:1", 1}, {"5:4", 1.25}, {"4:3", 4. / 3}, {"7:5", 1.4}, {"3:2", 1.5}, {"16:10", 1.6}, {"16:9", 16. / 9}, {"17:9", 256. / 135}, {"2:1", 2}, {"19.5:9", 19.5 / 9}, {"20:9", 20. / 9}, {"21:9", 64. / 27}, {"2.39:1", 2.39}}

func ratioName(w, h int) string {
	a, b := float64(max(w, h)), float64(min(w, h))
	if b == 0 {
		return ""
	}
	for _, r := range ratios {
		if math.Abs(a/b-r.v)/r.v < 0.012 {
			if w < h && r.v != 1 {
				x, y, _ := strings.Cut(r.n, ":")
				return y + ":" + x
			}
			return r.n
		}
	}
	return trimZero(math.Round(a/b*10)/10) + ":1"
}

func defName(w, h int) string {
	l, s := max(w, h), min(w, h)
	switch {
	case l >= 7600:
		return "8K"
	case l >= 5000:
		return "5K+"
	case l >= 3800:
		return "4K UHD"
	case l >= 2500 && s >= 1200:
		return "1440p (QHD)"
	case l >= 1900 || s >= 1080:
		return "1080p (Full HD)"
	case l >= 1200 || s >= 720:
		return "720p (HD)"
	case s >= 480:
		return "480p (SD)"
	}
	return fmt.Sprintf("%dp", s)
}

func sharpWord(v float64) string {
	switch {
	case v >= 14:
		return "Très nette"
	case v >= 6.5:
		return "Nette"
	case v >= 3.2:
		return "Douce"
	}
	return "Floue ou très lisse"
}

func duration(s float64, l lang) string {
	h, m := int(s)/3600, int(s)/60%60
	r := s - float64(h*3600+m*60)
	switch {
	case h > 0:
		return fmt.Sprintf("%d h %02d min %s s", h, m, l.num(r, 0))
	case m > 0:
		return fmt.Sprintf("%d min %s s", m, l.num(r, 1))
	}
	return l.num(r, 2) + " s"
}

func rate(v float64, l lang) string {
	u := "b/s"
	switch {
	case v >= 1e6:
		return l.num(v/1e6, 1) + " M" + u
	case v >= 1e3:
		return l.num(v/1e3, 0) + " k" + u
	}
	return l.num(v, 0) + " " + u
}

var transferNames = map[int]string{1: "SDR (BT.709)", 6: "SDR (BT.601)", 13: "SDR (sRGB)", 14: "SDR (BT.2020)", 15: "SDR (BT.2020)", 16: "HDR (PQ, HDR10)", 18: "HDR (HLG)"}
var primaryNames = map[int]string{1: "BT.709", 5: "BT.601 (PAL)", 6: "BT.601 (NTSC)", 9: "BT.2020", 11: "DCI-P3", 12: "Display P3"}

var reUnits = regexp.MustCompile(`(?i)\s*(mm|m)$`)

func dims(it *Item) (int, int) {
	w, h, _ := strings.Cut(it.Dims, " × ")
	return atoi(w), atoi(h)
}

// specMemo évite de relire un fichier qu'on vient d'ouvrir.
var specMemo struct {
	sync.Mutex
	k string
	v *specOut
}

func specOf(it *Item, l lang) (*specOut, error) {
	key := fmt.Sprint(it.path, "\x00", it.Size, it.mtime.UnixNano(), l)
	specMemo.Lock()
	defer specMemo.Unlock()
	if specMemo.k == key {
		return specMemo.v, nil
	}
	ts, e := readRaw(it, l, false)
	if e != nil {
		return nil, e
	}
	o := buildSpec(it, ts, measure(it), l)
	specMemo.k, specMemo.v = key, o
	return o, nil
}

func buildSpec(it *Item, ts []rawTag, px pixStat, l lang) *specOut {
	t := tagset{Tags{}, Tags{}}
	groups := map[string]int{}
	for _, x := range ts {
		k := x.G + ":" + x.Name
		if _, dup := t.val[k]; !dup {
			t.val[k], t.num[k] = x.Val, x.Num
		}
		groups[x.G]++
	}
	ent, _ := cacheGet(pkey(it.path))
	scan := ent.Tags
	out := &specOut{Raw: rawTable(ts), NbTags: len(ts)}
	var rows []specRow
	add := func(label, v string, note ...string) {
		if v = strings.TrimSpace(v); v == "" {
			return
		}
		r := specRow{L: l.w(label), V: v}
		for _, n := range note {
			if n != "" {
				if r.N != "" {
					r.N += " · "
				}
				r.N += n
			}
		}
		rows = append(rows, r)
	}
	sec := func(title string) {
		if len(rows) > 0 {
			out.Secs = append(out.Secs, specSec{l.w(title), rows})
			rows = nil
		}
	}
	chip := func(s string) {
		if s != "" {
			out.Chips = append(out.Chips, s)
		}
	}
	plus := func(v string, unit string) string {
		if v == "" {
			return ""
		}
		return v + unit
	}
	w, h := dims(it)
	ft := strings.ToUpper(t.s("FileType"))
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(it.Name), "."))

	if it.Kind == "photo" {
		dw, dh := w, h
		if o, ok := t.n("Orientation"); ok && o >= 5 && o <= 8 {
			dw, dh = h, w
		}
		if w > 0 && h > 0 {
			mp := float64(w*h) / 1e6
			add("Définition", fmt.Sprintf("%d × %d pixels", w, h), l.num(mp, 1)+" "+l.w("mégapixels"))
			way := "paysage"
			if dw < dh {
				way = "portrait"
			} else if dw == dh {
				way = "carré"
			}
			add("Format de l'image", ratioName(dw, dh)+" ("+l.w(way)+")")
			cm := func(ppi float64) string {
				return fmt.Sprintf("%s × %s cm", l.num(float64(dw)/ppi*2.54, 0), l.num(float64(dh)/ppi*2.54, 0))
			}
			add("Impression en haute qualité", cm(300), l.w("à 300 points par pouce"))
			add("Impression correcte", cm(200), l.w("à 200 points par pouce"))
			chip(l.num(mp, 1) + " MP")
			chip(fmt.Sprintf("%d × %d", w, h))
		}
		comp := t.s("EncodingProcess", "Compression")
		q := scan.any("JPEGQualityEstimate")
		if q == "" {
			q = t.num.any("JPEGQualityEstimate")
		}
		add("Type de fichier", ft, comp)
		if v, e := strconv.ParseFloat(q, 64); e == nil && v > 0 && ft == "JPEG" {
			wd := "compression forte, détails perdus"
			switch {
			case v >= 93:
				wd = "compression très légère"
			case v >= 85:
				wd = "bonne qualité"
			case v >= 70:
				wd = "compression visible de près"
			}
			add("Qualité JPEG estimée", l.num(v, 0)+" / 100", l.w(wd))
			chip("JPEG " + l.num(v, 0) + " / 100")
		} else {
			chip(ft)
		}
		bits, okb := t.n("BitsPerSample", "BitDepth", "BitsPerComponent")
		if okb && bits >= 1 && bits <= 32 {
			n := ""
			if bits <= 16 {
				n = l.grp(int64(1)<<uint(bits)) + " " + l.w("nuances par couleur")
			}
			add("Profondeur de couleur", l.num(bits, 0)+" "+l.w("bits par canal"), n)
		}
		if w > 0 && h > 0 && it.Size > 0 {
			add("Poids par pixel", l.num(float64(it.Size)*8/float64(w*h), 2)+" bits")
			if okb && bits >= 1 && bits <= 16 {
				c, ok := t.n("ColorComponents", "SamplesPerPixel")
				if !ok || c < 1 || c > 4 {
					c = 3
				}
				if r := float64(w*h) * c * bits / 8 / float64(it.Size); r >= 1.05 {
					add("Taux de compression", l.num(r, 1)+" : 1", l.w("par rapport à l'image brute"))
				}
			}
		}
		add("Composantes de couleur", t.s("ColorComponents", "SamplesPerPixel", "ColorType"))
		sub, _, _ := strings.Cut(strings.TrimPrefix(t.s("YCbCrSubSampling", "ChromaFormat"), "YCbCr"), " (")
		add("Échantillonnage des couleurs", sub)
		add("Espace de couleur", t.s("ColorSpace"), t.s("ProfileDescription"))
		if t.s("HDRGainMapVersion", "HDRHeadroom") != "" || strings.Contains(strings.ToLower(t.s("MPImageType", "AuxiliaryImageType")), "gain") {
			add("HDR", l.w("Oui"))
			chip("HDR")
		}
		if f, ok := t.n("FrameCount"); ok && f > 1 {
			add("Nombre d'images", l.num(f, 0), l.w("fichier animé"))
		}
		if x, ok := t.n("XResolution"); ok && x > 1 {
			add("Densité inscrite", l.num(x, 0)+" ppp", l.w("simple indication, sans effet sur la qualité"))
		}
		if t.val.any("ThumbnailImage", "ThumbnailLength") != "" {
			add("Miniature intégrée", l.w("Oui"))
		}
		sec("Image")
		if px.OK {
			n := l.w("estimée sur l'image entière")
			if !px.Full {
				n = l.w("estimée sur un aperçu réduit")
			}
			wd := l.w(sharpWord(px.Sharp))
			add("Netteté", wd, l.num(px.Sharp, 1), n)
			if px.Full {
				chip(wd)
			}
			pc := func(v float64, bad string) (string, string) {
				if v >= 2 {
					return l.num(v, 1) + " %", l.w(bad)
				}
				return l.num(v, 1) + " %", ""
			}
			a, b := pc(px.Burnt, "des zones claires n'ont plus de détails")
			add("Zones brûlées", a, b)
			a, b = pc(px.Black, "des zones sombres n'ont plus de détails")
			add("Zones bouchées", a, b)
			lum := "équilibrée"
			if px.Mean < 25 {
				lum = "sombre"
			} else if px.Mean > 72 {
				lum = "très claire"
			}
			add("Luminosité moyenne", l.num(px.Mean, 0)+" %", l.w(lum))
			con := "normal"
			if px.Contrast < 10 {
				con = "faible"
			} else if px.Contrast > 28 {
				con = "élevé"
			}
			add("Contraste", l.num(px.Contrast, 0)+" %", l.w(con))
			if px.Chro < 2 {
				add("Couleur", l.w("Noir et blanc"))
			}
			sec("Qualité mesurée")
		}
	}

	var mp []*mp4Track
	if (it.Kind == "video" || it.Kind == "audio") && !it.Cloud {
		mp = readMP4(it.path)
	}
	var v, a *mp4Track
	na := 0
	for _, k := range mp {
		if k.Kind == "vide" && (v == nil || k.W*k.H > v.W*v.H) {
			v = k
		}
		if k.Kind == "soun" {
			na++
			if a == nil || k.bitrate() > a.bitrate() && a.Codec == "" {
				a = k
			}
		}
	}
	if it.Kind == "video" {
		if v != nil && w == 0 {
			w, h = v.W, v.H
		}
		dw, dh := w, h
		if r, ok := t.n("Rotation"); ok && int(math.Abs(r))%180 == 90 {
			dw, dh = h, w
		}
		if w > 0 && h > 0 {
			add("Définition", fmt.Sprintf("%d × %d pixels", w, h), defName(w, h), l.num(float64(w*h)/1e6, 1)+" "+l.w("mégapixels par image"))
			way := "horizontale"
			if dw < dh {
				way = "verticale"
			} else if dw == dh {
				way = "carrée"
			}
			add("Format de l'image", ratioName(dw, dh)+" ("+l.w(way)+")")
			chip(defName(w, h))
			chip(fmt.Sprintf("%d × %d", w, h))
		}
		fps, _ := t.n("VideoFrameRate", "FrameRate")
		if v != nil && v.fps() > 0 {
			fps = v.fps()
		}
		secs, _ := t.n("MediaDuration", "Duration")
		if v != nil && v.Secs > 0 {
			secs = v.Secs
		}
		if secs > 0 {
			add("Durée", duration(secs, l))
		}
		if fps > 0 {
			n := ""
			if v != nil && v.MinFPS > 0 {
				n = l.w("constante")
				if v.MaxFPS/v.MinFPS > 1.04 {
					n = l.w("variable") + ", " + l.num(v.MinFPS, 1) + " - " + l.num(v.MaxFPS, 1)
				}
			}
			add("Images par seconde", l.num(fps, 3), n)
			chip(l.num(math.Round(fps*10)/10, 1) + " " + l.w("i/s"))
		}
		if v != nil && v.Samples > 0 {
			add("Nombre d'images", l.grp(v.Samples))
		}
		codec, prof, depth := t.s("VideoCodecName", "VideoCodecID", "VideoCodec", "CompressorName", "CompressorID"), "", 0
		if v != nil {
			codec, depth = codecName(v.Codec), v.Depth
			if v.Profile != "" {
				prof = l.w("profil") + " " + v.Profile
				if v.Level != "" && v.Level != "0" {
					prof += ", " + l.w("niveau") + " " + v.Level
				}
			}
		}
		if mp == nil {
			codec = plainCodec(t, "Video", codec)
		}
		add("Codec vidéo", codec, prof)
		short, _, _ := strings.Cut(codec, " (")
		chip(short)
		br := 0.0
		if v != nil {
			br = v.bitrate()
		}
		if br == 0 {
			br, _ = t.n("NominalVideoBitrate", "AverageBitrate", "VideoBitrate")
		}
		if br == 0 && secs > 0 {
			br = float64(it.Size) * 8 / secs
			add("Débit moyen du fichier", rate(br, l))
		} else if br > 0 {
			add("Débit vidéo", rate(br, l))
		}
		if br > 0 {
			chip(rate(br, l))
		}
		if br > 0 && fps > 0 && w*h > 0 {
			bpp := br / fps / float64(w*h)
			eff := bpp
			switch {
			case strings.Contains(codec, "265"), strings.Contains(codec, "VP9"):
				eff *= 1.7
			case strings.Contains(codec, "AV1"):
				eff *= 2
			case strings.Contains(codec, "MPEG"), strings.Contains(codec, "H.263"), strings.Contains(codec, "JPEG"):
				eff *= 0.5
			}
			wd := "forte, des détails sont perdus dans les mouvements"
			switch {
			case eff >= 0.2:
				wd = "très légère"
			case eff >= 0.08:
				wd = "légère, bonne qualité"
			case eff >= 0.04:
				wd = "moyenne"
			}
			add("Compression", l.w(wd), l.num(bpp, 3)+" bit/pixel", l.w("estimation selon le codec"))
		}
		if v != nil && v.Keys > 0 && v.Samples > 0 && fps > 0 {
			if v.Keys == v.Samples {
				add("Images clés", l.w("toutes, idéal pour le montage"))
			} else {
				add("Images clés", l.grp(v.Keys), l.w("une toutes les")+" "+l.num(secs/float64(v.Keys), 1)+" s")
			}
		}
		if depth > 0 {
			add("Profondeur de couleur", fmt.Sprintf("%d bits", depth))
		}
		if v != nil {
			add("Échantillonnage des couleurs", v.Chroma)
			tr := transferNames[v.Transfer]
			if tr == "" {
				tr = t.s("TransferCharacteristics")
			}
			if v.Dolby {
				tr = strings.TrimSpace("Dolby Vision, " + tr)
			}
			tr = strings.TrimSuffix(tr, ", ")
			add("Plage dynamique", tr)
			if strings.Contains(tr, "HDR") || v.Dolby {
				chip("HDR")
			}
			pr := primaryNames[v.Primaries]
			if pr == "" {
				pr = t.s("ColorPrimaries")
			}
			add("Espace de couleur", pr)
			if v.ParH > 0 && v.ParV > 0 && v.ParH != v.ParV {
				add("Forme des pixels", fmt.Sprintf("%d:%d", v.ParH, v.ParV))
			}
		} else {
			add("Plage dynamique", t.s("TransferCharacteristics"))
			add("Espace de couleur", t.s("ColorPrimaries"))
		}
		add("Conteneur", ft, t.s("MajorBrand", "DocType"))
		if r, ok := t.n("Rotation"); ok {
			add("Rotation", l.num(r, 0)+"°")
		}
		sec("Vidéo")
	}
	if it.Kind == "video" || it.Kind == "audio" {
		if a != nil {
			add("Codec audio", codecName(a.Codec))
			ch := a.Channels
			if x, ok := t.n("AudioChannels"); ok && ch == 0 {
				ch = int(x)
			}
			add("Canaux", channels(ch, l))
			if a.Rate > 0 {
				add("Échantillonnage", l.num(a.Rate/1000, 1)+" kHz")
			}
			if b := a.bitrate(); b > 0 {
				add("Débit audio", rate(b, l))
			}
			if a.Depth > 0 && (a.Codec == "alac" || codecName(a.Codec) == "PCM") {
				add("Profondeur du son", fmt.Sprintf("%d bits", a.Depth))
			}
			add("Langue", a.Lang)
			if na > 1 {
				add("Pistes audio", strconv.Itoa(na))
			}
		} else if mp != nil && it.Kind == "video" {
			add("Son", l.w("Aucune piste audio"))
		} else {
			add("Codec audio", plainCodec(t, "Audio", t.s("AudioCodecName", "AudioFormat", "AudioCodecID", "Encoding", "AudioCodec", "AudioEncoding", "FileType")))
			if x, ok := t.n("AudioChannels", "NumChannels", "ChannelMode"); ok {
				add("Canaux", channels(int(x), l))
			}
			if x, ok := t.n("SampleRate", "AudioSampleRate"); ok && x >= 1000 {
				add("Échantillonnage", l.num(x/1000, 1)+" kHz")
			}
			if x, ok := t.n("AudioBitrate"); ok && x > 0 {
				add("Débit audio", rate(x, l))
			}
			if x, ok := t.n("AudioBitsPerSample", "BitsPerSample"); ok && ft != "MKV" && ft != "WEBM" {
				add("Profondeur du son", l.num(x, 0)+" bits")
			}
		}
		if it.Kind == "audio" {
			if x, ok := t.n("Duration", "MediaDuration"); ok {
				add("Durée", duration(x, l))
			}
			for _, k := range [][2]string{{"Titre", "Title"}, {"Artiste", "Artist"}, {"Album", "Album"}, {"Année", "Year"}, {"Genre", "Genre"}} {
				add(k[0], t.s(k[1]))
			}
		}
		sec("Son")
	}

	// Prise de vue
	add("Appareil", it.Device)
	add("Objectif", it.Lens)
	if x, ok := t.n("FNumber", "ApertureValue"); ok {
		add("Ouverture", "f/"+l.num(x, 1))
	}
	if x, ok := t.n("ExposureTime", "ShutterSpeedValue"); ok && x > 0 {
		s := l.num(x, 1) + " s"
		if x < 0.4 {
			s = "1/" + strconv.Itoa(int(math.Round(1/x))) + " s"
		}
		add("Temps de pose", s)
	}
	if x, ok := t.n("ISO"); ok {
		n := ""
		if x >= 3200 {
			n = l.w("sensibilité élevée, grain possible")
		}
		add("Sensibilité", "ISO "+l.num(x, 0), n)
	}
	if x, ok := t.n("FocalLength"); ok {
		n := ""
		if y, ok := t.n("FocalLengthIn35mmFormat"); ok {
			n = l.w("équivalent à") + " " + l.num(y, 0) + " mm"
		}
		add("Focale", l.num(x, 1)+" mm", n)
	}
	if x, ok := t.n("ExposureCompensation"); ok && x != 0 {
		add("Correction d'exposition", l.num(x, 1)+" "+l.w("IL"))
	}
	if x, ok := t.n("LightValue"); ok {
		add("Lumière de la scène", l.num(x, 1)+" "+l.w("IL"))
	}
	add("Mode d'exposition", t.s("ExposureProgram"), t.s("ExposureMode"))
	add("Mesure de la lumière", t.s("MeteringMode"))
	add("Balance des blancs", t.s("WhiteBalance"), plus(t.s("ColorTemperature"), " K"))
	add("Flash", t.s("Flash"))
	add("Mise au point", t.s("FocusMode", "AFAreaMode"), t.s("SubjectDistance", "FocusDistance"))
	add("Profondeur de champ", t.s("DOF"))
	add("Champ de vision", t.s("FOV"))
	add("Distance hyperfocale", t.s("HyperfocalDistance"))
	add("Stabilisation", t.s("ImageStabilization", "VibrationReduction", "OpticalStabilization"))
	if x, ok := t.n("DigitalZoomRatio"); ok && x > 1 {
		add("Zoom numérique", l.num(x, 1)+"×")
	}
	add("Type de scène", t.s("SceneCaptureType"))
	add("Orientation", t.s("Orientation"))
	add("Compteur de déclenchements", t.s("ShutterCount"))
	add("Logiciel", t.s("Software", "CreatorTool"), t.s("Encoder"))
	sec("Prise de vue")

	add("Poids", l.bytes(it.Size), l.grp(it.Size)+" "+l.w("octets"))
	add("Type exact", t.s("MIMEType"))
	if x := strings.ToLower(t.s("FileTypeExtension")); x != "" && ext != "" && !sameExt(x, ext) {
		add("Extension", "."+ext, l.w("ne correspond pas au contenu, qui est de type")+" "+ft)
	}
	yes := func(label string, ok bool) {
		s := l.w("Absentes")
		if ok {
			s = l.w("Présentes")
		}
		add(label, s)
	}
	has := func(p ...string) bool {
		for g := range groups {
			for _, x := range p {
				if strings.HasPrefix(g, x) {
					return true
				}
			}
		}
		return false
	}
	if it.Kind == "photo" || it.Kind == "video" {
		if it.Kind == "photo" {
			yes("Données EXIF", has("ExifIFD", "IFD0"))
			yes("Données IPTC", has("IPTC"))
			yes("Notes du fabricant", has("Nikon", "Canon", "Apple", "Sony", "Samsung", "Panasonic", "Olympus", "FujiFilm", "Pentax", "Leica", "Google", "GoPro", "DJI", "Casio", "Minolta", "Ricoh", "Sigma", "Kodak", "HTC", "Motorola", "Xiaomi"))
		}
		yes("Données XMP", has("XMP"))
		yes("Position GPS", it.Lat != "")
	}
	add("Données lues dans ce fichier", strconv.Itoa(len(ts)))
	sec("Fichier")
	return out
}

var plainCodecs = map[string]string{"V_MPEG4/ISO/AVC": "H.264 (AVC)", "V_MPEGH/ISO/HEVC": "H.265 (HEVC)", "V_AV1": "AV1", "V_VP9": "VP9", "V_VP8": "VP8", "V_MPEG2": "MPEG-2", "V_MPEG4/ISO/ASP": "MPEG-4 Visual", "V_THEORA": "Theora", "V_PRORES": "Apple ProRes",
	"A_OPUS": "Opus", "A_AAC": "AAC", "A_AC3": "Dolby Digital (AC-3)", "A_EAC3": "Dolby Digital Plus", "A_FLAC": "FLAC", "A_VORBIS": "Vorbis", "A_DTS": "DTS", "A_TRUEHD": "Dolby TrueHD", "A_MPEG/L3": "MP3", "A_PCM/INT/LIT": "PCM",
	"FMP4": "MPEG-4 Visual (FMP4)", "XVID": "MPEG-4 Visual (Xvid)", "DIVX": "MPEG-4 Visual (DivX)", "DX50": "MPEG-4 Visual (DivX 5)", "MP4V": "MPEG-4 Visual", "H264": "H.264 (AVC)", "X264": "H.264 (AVC)", "HEVC": "H.265 (HEVC)", "MJPG": "Motion JPEG", "DVSD": "DV", "DV25": "DV", "MPG2": "MPEG-2", "MP43": "MS MPEG-4 v3", "WMV3": "WMV 9", "WVC1": "VC-1", "CVID": "Cinepak", "IV50": "Indeo 5"}

// plainCodec traduit l'identifiant d'un codec ; dans un MKV, chaque piste a le sien.
func plainCodec(t tagset, kind, s string) string {
	for k, v := range t.val {
		if g, n, _ := strings.Cut(k, ":"); n == "TrackType" && v == kind {
			if c := t.val[g+":CodecID"]; c != "" {
				s = c
			}
		} else if n == "TrackType" && strings.EqualFold(t.num[k], map[string]string{"Video": "1", "Audio": "2"}[kind]) {
			if c := t.val[g+":CodecID"]; c != "" {
				s = c
			}
		}
	}
	if n := plainCodecs[strings.ToUpper(s)]; n != "" {
		return n
	}
	return s
}

func sameExt(a, b string) bool {
	f := func(s string) string {
		switch s {
		case "jpeg", "jpe", "jfif":
			return "jpg"
		case "tiff":
			return "tif"
		case "heif", "hif":
			return "heic"
		case "m4v", "qt", "f4v", "lrv", "insv":
			return "mp4"
		case "mpeg", "mpe", "vob", "mod", "tod":
			return "mpg"
		case "mts", "ts":
			return "m2ts"
		case "oga", "opus":
			return "ogg"
		case "aiff":
			return "aif"
		case "m4b":
			return "m4a"
		case "insp":
			return "jpg"
		case "braw", "mxf":
			return s
		}
		return s
	}
	return f(a) == f(b)
}

func channels(n int, l lang) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 (mono)"
	case 2:
		return l.w("2 (stéréo)")
	case 6:
		return "6 (5.1)"
	case 8:
		return "8 (7.1)"
	}
	return strconv.Itoa(n)
}
