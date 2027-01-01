# Security Policy

## Supported versions

Only the latest release is supported.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private form:
[Report a vulnerability](https://github.com/Sd-tech-Sol/CarbonPix/security/advisories/new).
Use synthetic files only, never your real photos or paths. This is a small volunteer project: expect a first answer within about a week, and no bug bounty.

## Design summary

| Area | Design |
| --- | --- |
| **Local interface** | The app serves its window on `127.0.0.1` with a random port and a random key. Other `Host` headers are refused. |
| **Originals** | Read-only, except for deletions you confirm. In the duplicates view, identical copies are compared byte for byte first and one file always stays. A file you choose by hand can be the only copy: the app says so before you confirm. |
| **Shortcuts folder** | The app removes only shortcuts listed in its own register. |
| **Window** | Sandboxed, without Node access; every address other than the app is blocked. |
| **Updates** | Optional. The installer comes from this repository's releases over HTTPS and is rejected if its SHA-256 differs from the published one. |

## Known limits

- The installer is not code-signed. The published SHA-256 detects a damaged download, not a compromised GitHub account.
- Metadata is parsed by [ExifTool](https://exiftool.org) and previews by Windows codecs and Chromium: hostile files are their attack surface.
- The local key protects against web pages, not against other programs already running under your Windows account.
