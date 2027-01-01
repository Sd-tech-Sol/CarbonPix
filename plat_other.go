//go:build !windows

package main

import (
	"errors"
	"image"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Version utilisée seulement pour les tests de développement.
func hideWindow(c *exec.Cmd)                           {}
func fileExtra(st fs.FileInfo) (time.Time, bool)       { return time.Time{}, false }
func fileOwner(p string) string                        { return "" }
func openFile(p string, reveal bool) error             { return nil }
func openWindow(url string) error                      { return nil }
func alert(s string)                                   {}
func recycle(p string) error                           { return errors.New("non disponible") }
func shellThumb(p string, sz int) (image.Image, error) { return nil, errors.New("n/a") }
func roots() []place {
	if t := os.Getenv("TESTDIR"); t != "" {
		return []place{{"Family drive", t}}
	}
	return []place{{"/", "/"}}
}
func appData() string            { return filepath.Join(os.TempDir(), "cc-data") }
func systemVolume(p string) bool { return os.Getenv("CC_EXT") == "" }
func picturesDir() string        { return os.TempDir() }
func desktopDir() string         { return os.Getenv("TESTDESK") }

func special() bool { return false }

func runInstaller(p string) error { return errors.New("non disponible") }

func volumes() []string { return nil }

type linker struct{ icon string }

func newLinker() (*linker, error) { return &linker{}, nil }
func (l *linker) close()          {}
func (l *linker) makeApp(link string, args []string, desc string, t time.Time) error {
	os.Remove(link)
	return os.WriteFile(link, []byte(strings.Join(args, "|")), 0o644)
}
func (l *linker) make(link, target, desc string, t time.Time) error {
	os.Remove(link)
	return os.Symlink(target, link)
}

func watchDir(root string, quit chan struct{}, poke func()) {
	sign := func() (s string) {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
			if e == nil && relevant(root, p) {
				if i, e := d.Info(); e == nil && !d.IsDir() {
					s += p + i.ModTime().String()
				}
			}
			return nil
		})
		return
	}
	last := sign()
	for {
		select {
		case <-quit:
			return
		case <-time.After(time.Second):
			if n := sign(); n != last {
				last = n
				poke()
			}
		}
	}
}
