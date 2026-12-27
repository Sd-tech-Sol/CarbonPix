//go:build !windows

package main

func setupExif() error {
	exifCmd = []string{"exiftool"}
	return nil
}
