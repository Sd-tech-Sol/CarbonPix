#!/usr/bin/env bash
# Builds the complete Windows installer (Linux, macOS or WSL). Every download is checked against a pinned SHA-256.
set -euo pipefail
cd "$(dirname "$0")"
V=$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)
ELECTRON=45.8.2
ELECTRON_SHA=995589212d0daceb6e37e828dcc565765c343aba9bf2b7acbc4f912c8b1be3b3
EXIFTOOL=13.69.0
EXIFTOOL_SHA=b8317e9229eb48911d2eaf2fe56acac3bdd9c51cd08413c7c3078a5bb01bb663
C=.cache; mkdir -p "$C" dist
get() { [ -f "$2" ] || curl -fsSL --retry 3 -o "$2" "$1"; echo "$3  $2" | sha256sum -c -; }
get "https://github.com/electron/electron/releases/download/v$ELECTRON/electron-v$ELECTRON-win32-x64.zip" "$C/electron-$ELECTRON.zip" "$ELECTRON_SHA"
get "https://registry.npmjs.org/exiftool-vendored.exe/-/exiftool-vendored.exe-$EXIFTOOL.tgz" "$C/exiftool-$EXIFTOOL.tgz" "$EXIFTOOL_SHA"
P=$(mktemp -d); trap 'rm -rf "$P" payload.tar.zst' EXIT
mkdir -p "$P/x" "$P/app/moteur"
tar -xzf "$C/exiftool-$EXIFTOOL.tgz" -C "$P/x"
rm -f exiftool-win.zip; (cd "$P/x/package/bin" && zip -q -9 -r - .) > exiftool-win.zip
go run github.com/tc-hib/go-winres@v0.3.3 simply --icon icone.png --manifest gui --arch amd64 --product-name ChronoClasseur \
  --file-description ChronoClasseur --product-version "$V" --file-version "$V" --original-filename ChronoClasseur.exe
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags "-H windowsgui -s -w" -o "$P/app/ChronoClasseur.exe" .
unzip -q "$C/electron-$ELECTRON.zip" -d "$P/app/moteur"
mv "$P/app/moteur/electron.exe" "$P/app/moteur/ChronoClasseur-fenetre.exe"
find "$P/app/moteur/locales" -type f ! -name 'fr.pak' ! -name 'en-US.pak' -delete
rm -f "$P/app/moteur/resources/default_app.asar"
mkdir -p "$P/app/moteur/resources/app"; cp fenetre/* "$P/app/moteur/resources/app/"
cp LICENSE THIRD_PARTY_NOTICES.md "$P/app/"
tar -C "$P/app" --sort=name -cf - . | zstd -q -19 --long=27 -T0 -f -o payload.tar.zst
go build -trimpath -tags installer -ldflags "-H windowsgui -s -w" -o dist/ChronoClasseur-Installation.exe .
(cd dist && sha256sum ChronoClasseur-Installation.exe > ChronoClasseur-Installation.exe.sha256)
ls -l dist
