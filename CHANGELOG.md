# Changelog

## 1.5.0

- **Remove any photo or video yourself**: "Delete…" removes the source file and its shortcuts, after a confirmation with a preview. It goes to the Recycle Bin, or is deleted permanently if you choose so. The app warns you when it knows no identical copy.
- **Double-click stays in the app**: the photo or video opens in the panel on the right, no longer in another program.
- **Open folder** and **Show shortcut** for every photo and video, in the panel and with a right-click.
- **Clips go straight into a compilation**: when a clip is saved, choose an existing compilation or start a new one with it.
- **Move a photo or video to another group**: drag it next to another one, drop it on an album, or pick the group in a list. It joins the group, its shortcuts and its magazine. Its real date and the original file do not change, and you can undo.
- **Magazines**: choose the title first, with one photo per page by default, and pick the cover photo. A desktop shortcut can show that photo as its icon.
- **More duplicates found**: videos that were compressed or resized again, and pictures altered a little more.

Windows 10 or 11, 64-bit. The installer is not code-signed yet, so SmartScreen may ask you to confirm. Compare its SHA-256 with the `.sha256` file:

```powershell
Get-FileHash .\CarbonPix-Installation.exe -Algorithm SHA256
```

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
