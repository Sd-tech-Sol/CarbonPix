package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
)

// Lecture directe de la structure MP4/MOV : profil exact, cadence réelle, débit par piste, images clés.
type mp4Track struct {
	Kind, Codec, Profile, Level, Chroma, Lang string
	W, H, Depth, Channels                     int
	Rate, Secs, MinFPS, MaxFPS                float64
	Samples, Keys, Bytes                      int64
	Primaries, Transfer                       int
	Dolby                                     bool
	ParH, ParV                                uint32
}

func (t *mp4Track) bitrate() float64 {
	if t.Secs <= 0 {
		return 0
	}
	return float64(t.Bytes) * 8 / t.Secs
}

func (t *mp4Track) fps() float64 {
	if t.Secs <= 0 {
		return 0
	}
	return float64(t.Samples) / t.Secs
}

// boxes parcourt les blocs d'un conteneur ; tout bloc incohérent arrête la lecture.
func boxes(b []byte, f func(typ string, body []byte)) {
	for len(b) >= 8 {
		n, h := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		if n == 1 && len(b) >= 16 {
			n, h = binary.BigEndian.Uint64(b[8:]), 16
		} else if n == 0 {
			n = uint64(len(b))
		}
		if n < h || n > uint64(len(b)) {
			return
		}
		f(string(b[4:8]), b[h:n])
		b = b[n:]
	}
}

func readMP4(p string) []*mp4Track {
	f, e := os.Open(p)
	if e != nil {
		return nil
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil
	}
	var at int64
	h := make([]byte, 16)
	for i := 0; i < 10000 && at+8 <= st.Size(); i++ {
		if _, e = f.ReadAt(h[:8], at); e != nil {
			return nil
		}
		n, hl := int64(binary.BigEndian.Uint32(h)), int64(8)
		if n == 1 {
			if _, e = f.ReadAt(h, at); e != nil {
				return nil
			}
			n, hl = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if n == 0 {
			n = st.Size() - at
		}
		if n < hl || n > st.Size()-at {
			return nil
		}
		if string(h[4:8]) == "moov" {
			if n > 128<<20 {
				return nil
			}
			b := make([]byte, n-hl)
			if _, e = f.ReadAt(b, at+hl); e != nil && e != io.EOF {
				return nil
			}
			return parseMoov(b)
		}
		at += n
	}
	return nil
}

func parseMoov(b []byte) (out []*mp4Track) {
	boxes(b, func(t string, trak []byte) {
		if t != "trak" {
			return
		}
		k := &mp4Track{Transfer: -1, Primaries: -1}
		boxes(trak, func(t string, mdia []byte) {
			if t != "mdia" {
				return
			}
			var scale, dur uint64
			var stbl []byte
			boxes(mdia, func(t string, x []byte) {
				switch t {
				case "mdhd":
					if len(x) >= 24 && x[0] == 0 {
						scale, dur = uint64(be32(x, 12)), uint64(be32(x, 16))
						k.Lang = lang15(binary.BigEndian.Uint16(x[20:]))
					} else if len(x) >= 36 {
						scale, dur = uint64(be32(x, 20)), binary.BigEndian.Uint64(x[24:])
						k.Lang = lang15(binary.BigEndian.Uint16(x[32:]))
					}
				case "hdlr":
					if len(x) >= 12 {
						k.Kind = string(x[8:12])
					}
				case "minf":
					boxes(x, func(t string, y []byte) {
						if t == "stbl" {
							stbl = y
						}
					})
				}
			})
			if scale == 0 || stbl == nil {
				return
			}
			k.Secs = float64(dur) / float64(scale)
			k.table(stbl, float64(scale))
		})
		if k.Kind == "vide" || k.Kind == "soun" {
			out = append(out, k)
		}
	})
	return
}

func be32(b []byte, i int) uint32 {
	if i < 0 || i+4 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint32(b[i:])
}

func lang15(v uint16) string {
	if v < 0x400 || v == 0x7fff {
		return ""
	}
	s := string([]byte{byte(v>>10&31) + 0x60, byte(v>>5&31) + 0x60, byte(v&31) + 0x60})
	if s == "und" {
		return ""
	}
	return s
}

func (k *mp4Track) table(stbl []byte, scale float64) {
	allKeys := true
	boxes(stbl, func(t string, x []byte) {
		if len(x) < 8 {
			return
		}
		switch t {
		case "stsd":
			first := true
			boxes(x[8:], func(c string, y []byte) {
				if first {
					first = false
					k.entry(c, y)
				}
			})
		case "stts":
			n := int(be32(x, 4))
			type run struct{ c, d uint32 }
			var rs []run
			for i := 0; i < n && 16+i*8 <= len(x); i++ {
				r := run{be32(x, 8+i*8), be32(x, 12+i*8)}
				k.Samples += int64(r.c)
				rs = append(rs, r)
			}
			for _, r := range rs {
				// Les durées isolées (dernière image, petite pause) ne définissent pas la cadence.
				if r.d == 0 || float64(r.c) < float64(k.Samples)*0.01 {
					continue
				}
				f := scale / float64(r.d)
				if k.MinFPS == 0 || f < k.MinFPS {
					k.MinFPS = f
				}
				k.MaxFPS = max(k.MaxFPS, f)
			}
		case "stss":
			allKeys = false
			k.Keys = int64(be32(x, 4))
		case "stsz":
			if s := int64(be32(x, 4)); s > 0 {
				k.Bytes = s * int64(be32(x, 8))
			} else {
				for i := 12; i+4 <= len(x); i += 4 {
					k.Bytes += int64(be32(x, i))
				}
			}
		}
	})
	if allKeys {
		k.Keys = k.Samples
	}
}

var codecNames = map[string]string{"avc1": "H.264 (AVC)", "avc3": "H.264 (AVC)", "hvc1": "H.265 (HEVC)", "hev1": "H.265 (HEVC)", "dvh1": "H.265 (HEVC)", "dvhe": "H.265 (HEVC)", "av01": "AV1", "vp09": "VP9", "vp08": "VP8", "mp4v": "MPEG-4 Visual", "s263": "H.263", "h263": "H.263", "jpeg": "Motion JPEG", "mjpa": "Motion JPEG",
	"apch": "Apple ProRes 422 HQ", "apcn": "Apple ProRes 422", "apcs": "Apple ProRes 422 LT", "apco": "Apple ProRes 422 Proxy", "ap4h": "Apple ProRes 4444", "ap4x": "Apple ProRes 4444 XQ", "aprn": "Apple ProRes RAW", "aprh": "Apple ProRes RAW HQ",
	"mp4a": "AAC", "alac": "Apple Lossless", "ac-3": "Dolby Digital (AC-3)", "ec-3": "Dolby Digital Plus", "ac-4": "Dolby AC-4", "Opus": "Opus", "fLaC": "FLAC", "samr": "AMR", "sawb": "AMR-WB", "sowt": "PCM", "twos": "PCM", "lpcm": "PCM", "in24": "PCM", "in32": "PCM", "fl32": "PCM", "apac": "Apple Spatial Audio", ".mp3": "MP3"}

func codecName(c string) string {
	if n := codecNames[c]; n != "" {
		return n
	}
	return strings.TrimSpace(c)
}

var chromaNames = []string{"4:0:0", "4:2:0", "4:2:2", "4:4:4"}

func (k *mp4Track) entry(c string, y []byte) {
	k.Codec = c
	if k.Kind == "soun" {
		if len(y) < 28 {
			return
		}
		v := binary.BigEndian.Uint16(y[8:])
		k.Channels, k.Depth = int(binary.BigEndian.Uint16(y[16:])), int(binary.BigEndian.Uint16(y[18:]))
		k.Rate = float64(be32(y, 24) >> 16)
		off := 28
		if v == 1 {
			off = 44
		} else if v == 2 {
			return
		}
		if off < len(y) {
			boxes(y[off:], func(t string, x []byte) {
				if t == "dac3" && len(x) >= 2 {
					k.Channels = []int{2, 1, 2, 3, 3, 4, 4, 5}[x[1]>>3&7] + int(x[1]>>2&1)
				}
			})
		}
		return
	}
	if len(y) < 78 {
		return
	}
	k.W, k.H = int(binary.BigEndian.Uint16(y[24:])), int(binary.BigEndian.Uint16(y[26:]))
	boxes(y[78:], func(t string, x []byte) {
		switch {
		case t == "avcC" && len(x) >= 4:
			k.Profile = map[byte]string{66: "Baseline", 77: "Main", 88: "Extended", 100: "High", 110: "High 10", 122: "High 4:2:2", 244: "High 4:4:4"}[x[1]]
			k.Level = trimZero(float64(x[3]) / 10)
			k.Depth, k.Chroma = 8, "4:2:0"
			if x[1] == 110 || x[1] == 122 || x[1] == 244 {
				k.Depth, k.Chroma = 0, "" // précisé juste après, si le fichier l'indique
				if i := avcExt(x); i > 0 && i+2 < len(x) {
					k.Chroma, k.Depth = chromaNames[x[i]&3], int(x[i+1]&7)+8
				}
			}
		case t == "hvcC" && len(x) >= 19:
			k.Profile = map[byte]string{1: "Main", 2: "Main 10", 3: "Main Still Picture", 4: "Range Extensions"}[x[1]&31]
			k.Level = trimZero(float64(x[12]) / 30)
			k.Chroma, k.Depth = chromaNames[x[16]&3], int(x[17]&7)+8
		case t == "av1C" && len(x) >= 3:
			k.Profile = []string{"Main", "High", "Professional"}[min(int(x[1]>>5), 2)]
			lv := int(x[1] & 31)
			k.Level = fmt.Sprintf("%d.%d", 2+lv>>2, lv&3)
			k.Depth = 8
			if x[2]&0x40 != 0 {
				k.Depth = 10
				if x[2]&0x20 != 0 {
					k.Depth = 12
				}
			}
			k.Chroma = map[byte]string{0x0c: "4:2:0", 0x08: "4:2:2", 0: "4:4:4"}[x[2]&0x0c]
			if x[2]&0x10 != 0 {
				k.Chroma = chromaNames[0]
			}
		case t == "vpcC" && len(x) >= 9:
			k.Profile, k.Level = fmt.Sprintf("Profile %d", x[4]), trimZero(float64(x[5])/10)
			k.Depth = int(x[6] >> 4)
			k.Chroma = []string{"4:2:0", "4:2:0", "4:2:2", "4:4:4"}[x[6]>>1&3]
			k.Primaries, k.Transfer = int(x[7]), int(x[8])
		case t == "colr" && len(x) >= 10 && (string(x[:4]) == "nclx" || string(x[:4]) == "nclc"):
			k.Primaries, k.Transfer = int(binary.BigEndian.Uint16(x[4:])), int(binary.BigEndian.Uint16(x[6:]))
		case t == "pasp" && len(x) >= 8:
			k.ParH, k.ParV = be32(x, 0), be32(x, 4)
		case t == "dvcC" || t == "dvvC":
			k.Dolby = true
		}
	})
}

// avcExt saute les jeux de paramètres pour trouver la profondeur de couleur.
func avcExt(x []byte) int {
	if len(x) < 6 {
		return 0
	}
	i := 6
	skip := func(n int) bool {
		for ; n > 0; n-- {
			if i+2 > len(x) {
				return false
			}
			i += 2 + int(binary.BigEndian.Uint16(x[i:]))
		}
		return i < len(x)
	}
	if !skip(int(x[5] & 31)) {
		return 0
	}
	n := int(x[i])
	i++
	if !skip(n) {
		return 0
	}
	return i
}

func trimZero(f float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0") }
