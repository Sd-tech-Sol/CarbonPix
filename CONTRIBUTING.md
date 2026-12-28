# Contributing

Issues and pull requests are welcome, in English or French.

- **Never attach personal photos.** Reproduce the problem with a file you can share publicly, or describe its metadata.
- For a wrong date, include what the “Why this date” panel says and what the right date is.
- Run the checks before opening a pull request:

```bash
gofmt -l .
go vet .
go test ./...
./build.sh        # full Windows installer, from Linux, macOS or WSL
```

`tests/windows_smoke.py` installs, uses and uninstalls the app on a real Windows. GitHub Actions runs it on every push.

| File | Role |
| --- | --- |
| `dates.go`, `trust.go` | Finding a date, then rating it |
| `scan.go`, `source.go` | Analysis, memory of analyzed sources |
| `spec.go`, `mp4.go`, `pixels.go`, `sheets.go` | Data sheets: exact video structure, image measurements |
| `auto.go` | Following changes on the drive |
| `near.go`, `relations.go` | Nearly identical photos, series and sources |
| `links.go`, `titles.go` | Shortcuts and albums |
| `clips.go`, `comps.go`, `magazine.go` | Clips, compilations, PDF magazines |
| `install_windows.go`, `plat_windows.go` | Installer, Windows shell |
| `ui/index.html`, `fenetre/` | Interface and its window |
