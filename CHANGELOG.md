# Changelog

## 1.3.1

First public release.

- **True creation date**: EXIF, video, GPS, XMP, IPTC and Google Takeout data, then file names, folders, neighbouring photos and the picture itself when metadata is gone.
- **Rated dates**: reliable, deduced or to check, with the reasons shown for every file.
- **Sorted shortcuts**: by date, moment, device, place, author, album, series and source. Originals never move.
- **Duplicates and nearly identical photos**, compared again before any deletion.
- **Albums**, **slideshow**, **virtual video clips and compilations**, **PDF magazines** with untouched JPEG data.
- **Memory of analyzed sources**, written on the analyzed drive.
- **Optional update check**, off until you accept it.
- English and French interface. Everything is in one installer: it works on a computer that has never seen the Internet.

Windows 10 or 11, 64-bit. The installer is not code-signed yet, so SmartScreen may ask you to confirm. Compare its SHA-256 with the `.sha256` file:

```powershell
Get-FileHash .\ChronoClasseur-Installation.exe -Algorithm SHA256
```
