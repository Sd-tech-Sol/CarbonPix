<div align="center">

<img src="docs/images/logo.svg" width="96" alt="Logo ChronoClasseur">

# ChronoClasseur

### Tes fichiers, dans l'ordre où ils ont été créés.

Une application Windows qui retrouve la vraie date de création de tes photos, vidéos et documents,
puis les classe avec des raccourcis, sans toucher aux originaux. Elle fonctionne sans Internet.

[![Download](https://img.shields.io/github/v/release/Sd-tech-Sol/ChronoClasseur?label=Download&style=for-the-badge&color=ff8f70&logo=windows)](https://github.com/Sd-tech-Sol/ChronoClasseur/releases/latest)
[![Website](https://img.shields.io/badge/Website-videos_%26_guides-ffc2a8?style=for-the-badge&logo=googlechrome&logoColor=black)](https://sd-tech-sol.github.io/ChronoClasseur/)
[![Trailer](https://img.shields.io/badge/Trailer-watch-b93f1c?style=for-the-badge&logo=youtube&logoColor=white)](https://sd-tech-sol.github.io/ChronoClasseur/#videos)

[![CI](https://github.com/Sd-tech-Sol/ChronoClasseur/actions/workflows/ci.yml/badge.svg)](https://github.com/Sd-tech-Sol/ChronoClasseur/actions/workflows/ci.yml)
![Windows 10 · 11 x64](https://img.shields.io/badge/Windows-10_·_11_x64-0078d4)
![Go · Electron](https://img.shields.io/badge/Go_·_Electron-555)
[![License: MIT](https://img.shields.io/badge/license-MIT-ff8f70.svg)](LICENSE)
![English · Français](https://img.shields.io/badge/EN_·_FR-555)

<img src="docs/images/apercu.webp" alt="La fenêtre de ChronoClasseur avec des photos fictives : la bibliothèque, la fiche d'une photo, les doublons et la création des raccourcis" width="100%">

[Site web](https://sd-tech-sol.github.io/ChronoClasseur/) ·
[Vidéos](https://sd-tech-sol.github.io/ChronoClasseur/#videos) ·
[Installer](#installer) ·
[Vie privée](PRIVACY.md) ·
[English](README.md) · **Français**

</div>

<table>
<tr><td width="33%" valign="top"><b>🕰️ La vraie date</b><br>Lit l'EXIF, les vidéos, le GPS, l'XMP et Google Takeout. Sans métadonnées, il croise le nom, le dossier, les photos voisines et l'image elle-même.</td><td width="33%" valign="top"><b>🔗 Des raccourcis, pas de déménagement</b><br>Les originaux restent en place. Un répertoire de raccourcis Windows est créé par date, moment, appareil, lieu et auteur.</td><td width="33%" valign="top"><b>🔍 Toujours le pourquoi</b><br>Chaque date porte sa source et sa fiabilité. Les dates devinées sont marquées, et tu peux les corriger.</td></tr>
<tr><td width="33%" valign="top"><b>👯 Doublons sous contrôle</b><br>Signalés, jamais supprimés sans ton accord. Comparaison octet par octet avant chaque suppression.</td><td width="33%" valign="top"><b>🌍 Lieux sans Internet</b><br>La ville, la région et le pays viennent d'une base intégrée.</td><td width="33%" valign="top"><b>🔒 Pensé pour les disques chiffrés</b><br>Les données de l'analyse restent sur le disque externe analysé, pas sur l'ordinateur.</td></tr>
</table>

## Installer

Télécharge `ChronoClasseur-Installation.exe` depuis les [versions publiées](https://github.com/Sd-tech-Sol/ChronoClasseur/releases/latest) et lance-le. Tout est dedans : aucun téléchargement, aucun droit d'administrateur, aucun compte. L'application n'est pas signée : Windows SmartScreen peut demander une confirmation.

## Fiable, déduite ou à vérifier

| Niveau | Ce que ça veut dire |
| --- | --- |
| **Fiable** | La date vient de l'appareil, ou de plusieurs indices indépendants qui concordent, et rien ne la contredit. |
| **Déduite** | Plausible, mais non prouvée : nom de fichier seul, image reçue par messagerie, vidéo convertie, numérisation. |
| **À vérifier** | Un indice contredit la date, ou il n'y a presque rien pour l'établir. |

Un filtre n'affiche que les dates fiables, et le classement par date peut ne contenir qu'elles. La fiche de chaque fichier montre les contrôles réussis et les contradictions. « Fiable » ne veut pas dire infaillible : une horloge mal réglée que rien d'autre ne trahit passe inaperçue.

## Relier les fichiers

ChronoClasseur rapproche les fichiers d'une même série ou d'une même source : numéro de série, identifiants de rafale, de Live Photo et de retouche, signature d'encodage, auteur, lieu, heure et numérotation. Chaque lien est expliqué. Deux téléphones du même modèle sans numéro de série ne peuvent pas être distingués.

## Photos presque pareilles

Deux familles, traitées à part : les **versions d'une même image** (réduite, recompressée, sans métadonnées) et les **prises très semblables** (deux minutes d'écart au plus). L'application propose laquelle garder : la plus grande et la mieux documentée, ou la plus nette. Une photo recadrée, pivotée ou inversée n'est pas reconnue.

## Regarder, nommer, raconter

- **Diaporama et plein écran**, avec zoom, pour les photos et les vidéos.
- **Albums** : nomme un groupe (« Camping été 2021 ») et tous ses raccourcis prennent ce nom. Renommer le dossier dans l'Explorateur marche aussi. Les originaux gardent leur nom.
- **Extraits et compilations** : choisis 30 secondes d'une vidéo, mets plusieurs extraits bout à bout. Rien n'est copié : seuls le début et la fin sont notés. Leurs raccourcis demandent ChronoClasseur pour s'ouvrir.
- **Magazines PDF** : des pages à feuilleter, où les photos JPEG sont placées telles quelles, sans recompression. Les données cachées de lieu et d'appareil n'y sont pas reprises. Les photos HEIC et RAW sont converties.

## Mémoire et mises à jour

Une source déjà analysée est reconnue : on rouvre les résultats sans relire le disque, ou on cherche seulement ce qui a changé. Cette mémoire est écrite sur le disque analysé.

La vérification des mises à jour est facultative et désactivée tant qu'on ne l'accepte pas. Elle contacte seulement GitHub et n'envoie rien sur les fichiers.

## Limites connues

- Quand rien n'indique la date, seules celles de Windows restent, et elles peuvent dater d'une copie.
- L'auteur et le lieu n'apparaissent que s'ils sont inscrits dans le fichier.
- Si un original est déplacé, ses raccourcis doivent être recréés (un clic).

## Construire

Avec Go 1.26 ou plus récent, `zstd`, `zip` et `unzip`, sous Linux, macOS ou WSL. Chaque téléchargement est vérifié par son empreinte.

```bash
./build.sh
```

Voir aussi [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md) et [CHANGELOG.md](CHANGELOG.md).

## Licence

MIT © 2026 Sébastien Dubé. Composants inclus : [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Développé avec l'aide de l'IA : [AI_ASSISTANCE.md](AI_ASSISTANCE.md). Les photos montrées sont fictives.
