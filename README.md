<div align="center">

<img src="docs/images/logo.svg" width="96" alt="Logo CarbonPix">

# CarbonPix

### Carbon dating for your photos and videos.

A Windows app that finds the true creation date of your photos, videos and documents,
then sorts them with shortcuts, without touching the originals. It works without Internet.

[![Download](https://img.shields.io/github/v/release/Sd-tech-Sol/CarbonPix?label=Download&style=for-the-badge&color=ff8f70&logo=windows)](https://github.com/Sd-tech-Sol/CarbonPix/releases/latest)
[![Website](https://img.shields.io/badge/Website-videos_%26_guides-ffc2a8?style=for-the-badge&logo=googlechrome&logoColor=black)](https://sd-tech-sol.github.io/CarbonPix/)
[![Trailer](https://img.shields.io/badge/Trailer-watch-b93f1c?style=for-the-badge&logo=youtube&logoColor=white)](https://sd-tech-sol.github.io/CarbonPix/#videos)

[![CI](https://github.com/Sd-tech-Sol/CarbonPix/actions/workflows/ci.yml/badge.svg)](https://github.com/Sd-tech-Sol/CarbonPix/actions/workflows/ci.yml)
![Windows 10 · 11 x64](https://img.shields.io/badge/Windows-10_·_11_x64-0078d4)
![Go · Electron](https://img.shields.io/badge/Go_·_Electron-555)
[![License: MIT](https://img.shields.io/badge/license-MIT-ff8f70.svg)](LICENSE)
![English · Français](https://img.shields.io/badge/EN_·_FR-555)

<img src="docs/images/apercu.webp" alt="The CarbonPix library with invented photos, and the details of one photo" width="100%">

[Website](https://sd-tech-sol.github.io/CarbonPix/) ·
[Videos](https://sd-tech-sol.github.io/CarbonPix/#videos) ·
[Install](#install) ·
[Privacy](PRIVACY.md) ·
**English** · [Français](README.fr.md)

</div>

<table>
<tr><td width="33%" valign="top"><b>🕰️ The real date</b><br>Reads EXIF, video, GPS, XMP and Google Takeout data. Without metadata, it cross-checks the name, the folder, neighbouring photos and the picture itself.</td><td width="33%" valign="top"><b>🔗 Shortcuts, not moves</b><br>Originals stay put. A folder of Windows shortcuts is built by date, moment, device, place and author.</td><td width="33%" valign="top"><b>🔍 Always the why</b><br>Every date shows its source and reliability. Guessed dates are marked, and you can correct them.</td></tr>
<tr><td width="33%" valign="top"><b>👯 Duplicates under control</b><br>Flagged, never deleted without your say. Identical copies are compared byte for byte before they go. You can also remove any file by hand, after a confirmation.</td><td width="33%" valign="top"><b>🌍 Places without Internet</b><br>City, region and country come from a built-in database.</td><td width="33%" valign="top"><b>🔒 Made for encrypted drives</b><br>Analysis data stays on the external drive being analyzed, not on the computer.</td></tr>
</table>

## Install

*CarbonPix was called ChronoClasseur until version 1.3. The installer takes over your settings, albums and analyses.*

Get `CarbonPix-Installation.exe` from [Releases](https://github.com/Sd-tech-Sol/CarbonPix/releases/latest) and run it. Everything is inside: no download, no administrator rights, no account. The app is not code-signed, so Windows SmartScreen may ask you to confirm.

## Reliable, deduced or to check

| Level | What it means |
| --- | --- |
| **Reliable** | The date comes from the device, or from several independent clues that agree, and nothing contradicts it. |
| **Deduced** | Plausible but not proven: file name alone, image received by messaging, converted video, scan. |
| **To check** | A clue contradicts the date, or there is almost nothing to establish it. |

A filter shows only reliable dates, and the date folders can contain only those. Each file shows the checks that passed and any contradiction. “Reliable” does not mean infallible: a wrong clock that nothing else gives away goes unnoticed.

## A complete data sheet for every file

Click a photo or a video to see all it can tell, in plain words:

- **Photos**: resolution in megapixels, print size, format, estimated JPEG quality, compression ratio, color depth, measured sharpness, blown or blocked areas, exposure, lens and flash.
- **Videos**: resolution, exact frame rate, codec with profile and level, bit rate, compression, key frames, color depth, HDR and sound.
- **Everything else**: all the raw metadata, with a filter, and the SHA-256 fingerprint on request.

Sharpness, JPEG quality and compression are estimates. “Data sheets” saves one text file per photo or video, and a table that brings them together.

## Always up to date

While the window is open, CarbonPix follows files that are added, changed, renamed or deleted, then updates the list and the shortcuts already created. If the app was closed, it catches up when you reopen the results. If many files disappear at once, or a folder can no longer be read, nothing changes until you confirm. Close CarbonPix before unplugging a drive.

## Linking files

CarbonPix brings together files from the same series or source: serial number, burst, Live Photo and edit identifiers, encoding signature, author, place, time and numbering. Every link is explained. Two phones of the same model without a serial number cannot be told apart.

## Nearly identical photos

Two families, handled separately: **versions of the same image** (resized, recompressed, stripped of metadata) and **very similar shots** (two minutes apart at most). The app suggests which one to keep: the largest and best documented, or the sharpest. A cropped, rotated or mirrored photo is not recognized.

## Watch, name, tell

- **Slideshow and full screen**, with zoom, for photos and videos.
- **Albums**: name a group (“Camping summer 2021”) and all its shortcuts take that name. Renaming the folder in Explorer works too. Originals keep their names.
- **Move to another group**: drag a photo or video next to another one. It joins that group, its shortcuts and its magazine; the original file stays where it is.
- **Clips and compilations**: pick 30 seconds of a video, play several clips in a row. Each new clip can go straight into a compilation, or start a new one. Nothing is copied: only the start and end are noted. Their shortcuts need CarbonPix to open.
- **PDF magazines**: your title and photo on the cover, one photo per page or a varied layout, and pages to flip through. JPEG photos are placed as they are, without recompression. Hidden place and device data is left out. HEIC and RAW photos are converted. A desktop shortcut can show the cover photo as its icon.

## Memory and updates

A source that was already analyzed is recognized: reopen the results without rereading the drive, or look only for what changed. This memory is written on the analyzed drive.

Checking for updates is optional and stays off until accepted. It contacts only GitHub and sends nothing about your files.

## Known limits

- When nothing reveals the date, only Windows dates remain, and those may come from a copy.
- Author and place appear only if they are written in the file.
- If an original is moved, its shortcuts must be created again (one click).

## Build

With Go 1.26 or later, `zstd`, `zip` and `unzip`, on Linux, macOS or WSL. Every download is checked against its fingerprint.

```bash
./build.sh
```

See also [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md) and [CHANGELOG.md](CHANGELOG.md).

## License

MIT © 2026 Sébastien Dubé. Bundled components: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). AI-assisted: [AI_ASSISTANCE.md](AI_ASSISTANCE.md). The photos shown are invented.
