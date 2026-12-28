# Changelog

## 1.4.0

**ChronoClasseur is now CarbonPix**: carbon dating for your photos and videos. Settings, albums, clips and analyses are taken over, and the old program is removed.

- **Complete data sheet for every photo and video**: resolution, print size, compression, color depth, measured sharpness and exposure; for videos, exact codec, profile, frame rate, bit rate, key frames, HDR and sound.
- **Saved data sheets**: one text file per photo or video with everything it says, and a table that brings them together.
- **Stays up to date**: while the window is open, files that are added, changed, renamed or deleted are followed, and so are your shortcuts. If many files disappear at once, nothing changes until you confirm.
- **Sort by resolution**, from small pictures to 4K videos.
- A renamed file keeps its corrected date, its album and its clips.

Windows 10 or 11, 64-bit. The installer is not code-signed yet, so SmartScreen may ask you to confirm. Compare its SHA-256 with the `.sha256` file:

```powershell
Get-FileHash .\CarbonPix-Installation.exe -Algorithm SHA256
```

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
