package main

import (
	"testing"
	"time"
)

func TestFiabilite(t *testing.T) {
	time.Local, _ = time.LoadLocation("America/Toronto")
	at := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local); return x }
	ip := Tags{"IFD0:Make": "Apple", "IFD0:Model": "iPhone 8"}
	with := func(a Tags, kv ...string) Tags {
		o := Tags{}
		for k, v := range a {
			o[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			o[kv[i]] = kv[i+1]
		}
		return o
	}
	const dto = "ExifIFD:DateTimeOriginal"
	for _, c := range []struct {
		cas, nom, dir, mtime string
		tg                   Tags
		want                 int
	}{
		{"appareil, sans contradiction", "a.jpg", "/x", "2026-01-01 00:00:05", with(ip, dto, "2019:07:04 15:30:12"), lvSure},
		{"appareil inconnu, aucun autre indice", "a.jpg", "/x", "2026-01-01 00:00:05", Tags{dto: "2019:07:04 15:30:12"}, lvDeduced},
		{"appareil inconnu, nom concordant", "20190704_153012.jpg", "/x", "2026-01-01 00:00:05", Tags{dto: "2019:07:04 15:30:12"}, lvSure},
		{"nom contradictoire", "20150101_101010.jpg", "/x", "2026-01-01 00:00:05", with(ip, dto, "2019:07:04 15:30:12"), lvCheck},
		{"fichier plus vieux que sa date", "a.jpg", "/x", "2015-01-01 10:00:05", with(ip, dto, "2019:07:04 15:30:12"), lvCheck},
		{"GPS contradictoire", "a.jpg", "/x", "2026-01-01 00:00:05", with(ip, dto, "2019:07:04 15:30:12", "Composite:GPSDateTime", "2021:01:01 10:00:00Z"), lvCheck},
		{"GPS concordant", "a.jpg", "/x", "2026-01-01 00:00:05", Tags{dto: "2019:07:04 15:30:12", "Composite:GPSDateTime": "2019:07:04 19:30:10Z"}, lvSure},
		{"nom seul", "20190704_153012.jpg", "/x", "2026-01-01 00:00:05", Tags{}, lvDeduced},
		{"nom et date Windows", "Screenshot_20190704-153012.png", "/x", "2019-07-04 15:30:13", Tags{}, lvSure},
		{"WhatsApp", "WhatsApp Image 2019-07-04 at 15.30.12.jpeg", "/x", "2019-07-04 15:30:13", Tags{}, lvDeduced},
		{"Facebook", "FB_IMG_1562268612000.jpg", "/x", "2019-07-04 15:30:12", Tags{}, lvDeduced},
		{"vidéo convertie", "film.mp4", "/x", "2022-03-03 12:00:00", Tags{"QuickTime:CreateDate": "2022:03:03 17:00:00", "QuickTime:Encoder": "Lavf60"}, lvDeduced},
		{"vidéo d'un appareil", "film.mov", "/x", "2026-01-01 00:00:05", Tags{"Keys:CreationDate": "2019:07:04 15:30:12-04:00", "Keys:Make": "Apple", "Keys:Model": "iPhone 8"}, lvSure},
		{"numérisation", "a.jpg", "/x", "2026-01-01 00:00:05", Tags{dto: "2014:02:02 10:00:00", "IFD0:Make": "EPSON", "IFD0:Model": "Perfection V600"}, lvDeduced},
		{"métadonnées réécrites", "a.jpg", "/x", "2026-01-01 00:00:05", with(ip, dto, "2019:07:04 15:30:12", "XMP-x:XMPToolkit", "Image::ExifTool 12"), lvDeduced},
		{"rien du tout", "photo.jpg", "/x", "2017-06-01 08:00:00", Tags{}, lvCheck},
		{"année du dossier", "photo.jpg", "/x/1987", "2026-01-01 00:00:05", Tags{}, lvCheck},
		{"horloge jamais réglée", "2016-08-20 plage.jpg", "/x", "2016-08-20 14:00:00", with(ip, dto, "2010:01:01 00:03:00"), lvCheck},
		{"fuseau horaire différent", "20190704_213012.jpg", "/x", "2026-01-01 00:00:05", with(ip, dto, "2019:07:04 15:30:12"), lvSure},
	} {
		it := &Item{ID: 1, Name: c.nom, Dir: c.dir, path: c.dir + "/" + c.nom, Kind: kinds["."+c.nom[len(c.nom)-3:]], mtime: at(c.mtime), loc: time.Local}
		if it.Kind == "" {
			it.Kind = "photo"
		}
		analyse(it, c.tg, nil)
		readLinks(it, c.tg)
		finish(it, c.tg)
		linkAll([]*Item{it})
		judgeAll([]*Item{it})
		if it.Level != c.want {
			t.Errorf("%s : %s au lieu de %s (%s, %v)", c.cas, levelName(it.Level), levelName(c.want), it.Src, it.checks)
		}
	}
}

func TestHorlogeFautive(t *testing.T) {
	var g []*Item
	for i, n := range []string{"20190101_120000.jpg", "20190102_120000.jpg", "20190103_120000.jpg", "sans nom.jpg"} {
		it := &Item{ID: i + 1, Name: n, Dir: "/x", path: "/x/" + n, Kind: "photo", mtime: time.Now(), loc: time.Local}
		tg := Tags{"ExifIFD:DateTimeOriginal": "2012:05:0" + string(rune('1'+i)) + " 10:00:00", "IFD0:Make": "Canon", "IFD0:Model": "Canon R6", "ExifIFD:SerialNumber": "9"}
		analyse(it, tg, nil)
		readLinks(it, tg)
		finish(it, tg)
		g = append(g, it)
	}
	linkAll(g)
	judgeAll(g)
	if g[3].Level != lvDeduced {
		t.Errorf("la photo sans contrôle devrait être « Déduite », pas « %s »", levelName(g[3].Level))
	}
}
