//go:build !installer

package main

import (
	_ "embed"
	"os"
	"path/filepath"
)

//go:embed exiftool-win.zip
var exifZip []byte

func setupExif() error {
	base := dataDir
	for _, r := range base { // Perl supporte mal certains caractères dans son propre chemin
		if r > 126 {
			base = filepath.Join(os.Getenv("ProgramData"), "ChronoClasseur")
			break
		}
	}
	p, e := installExif(exifZip, filepath.Join(base, "exiftool-13.69"))
	exifCmd = []string{p}
	return e
}
