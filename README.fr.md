<div align="center">

<img src="docs/images/logo.svg" width="96" alt="Logo CarbonPix">

# CarbonPix

### La datation au carbone de tes photos et vidéos.

Une application Windows qui retrouve la vraie date de création de tes photos, vidéos et documents,
puis les classe avec des raccourcis, sans toucher aux originaux. Elle fonctionne sans Internet.

[![Download](https://img.shields.io/github/v/release/Sd-tech-Sol/CarbonPix?label=Download&style=for-the-badge&color=ff8f70&logo=windows)](https://github.com/Sd-tech-Sol/CarbonPix/releases/latest)
[![Website](https://img.shields.io/badge/Website-videos_%26_guides-ffc2a8?style=for-the-badge&logo=googlechrome&logoColor=black)](https://sd-tech-sol.github.io/CarbonPix/)
[![Trailer](https://img.shields.io/badge/Trailer-watch-b93f1c?style=for-the-badge&logo=youtube&logoColor=white)](https://sd-tech-sol.github.io/CarbonPix/#videos)

[![CI](https://github.com/Sd-tech-Sol/CarbonPix/actions/workflows/ci.yml/badge.svg)](https://github.com/Sd-tech-Sol/CarbonPix/actions/workflows/ci.yml)
![Windows 10 · 11 x64](https://img.shields.io/badge/Windows-10_·_11_x64-0078d4)
![Go · Electron](https://img.shields.io/badge/Go_·_Electron-555)
[![License: MIT](https://img.shields.io/badge/license-MIT-ff8f70.svg)](LICENSE)
![English · Français](https://img.shields.io/badge/EN_·_FR-555)

<img src="docs/images/apercu.webp" alt="La fenêtre de CarbonPix avec des photos fictives : la bibliothèque, la fiche d'une photo, les doublons et la création des raccourcis" width="100%">

[Site web](https://sd-tech-sol.github.io/CarbonPix/) ·
[Vidéos](https://sd-tech-sol.github.io/CarbonPix/#videos) ·
[Installer](#installer) ·
[Vie privée](PRIVACY.md) ·
[English](README.md) · **Français**

</div>

<table>
<tr><td width="33%" valign="top"><b>🕰️ La vraie date</b><br>Lit l'EXIF, les vidéos, le GPS, l'XMP et Google Takeout. Sans métadonnées, il croise le nom, le dossier, les photos voisines et l'image elle-même.</td><td width="33%" valign="top"><b>🔗 Des raccourcis, pas de déménagement</b><br>Les originaux restent en place. Un répertoire de raccourcis Windows est créé par date, moment, appareil, lieu et auteur.</td><td width="33%" valign="top"><b>🔍 Toujours le pourquoi</b><br>Chaque date porte sa source et sa fiabilité. Les dates devinées sont marquées, et tu peux les corriger.</td></tr>
<tr><td width="33%" valign="top"><b>👯 Doublons sous contrôle</b><br>Signalés, jamais supprimés sans ton accord. Les copies identiques sont comparées octet par octet avant de partir. Tu peux aussi retirer n'importe quel fichier à la main, après confirmation.</td><td width="33%" valign="top"><b>🌍 Lieux sans Internet</b><br>La ville, la région et le pays viennent d'une base intégrée.</td><td width="33%" valign="top"><b>🔒 Pensé pour les disques chiffrés</b><br>Les données de l'analyse restent sur le disque externe analysé, pas sur l'ordinateur.</td></tr>
</table>

## Installer

*CarbonPix s'appelait ChronoClasseur jusqu'à la version 1.3. L'installateur reprend tes réglages, tes albums et tes analyses.*

Télécharge `CarbonPix-Installation.exe` depuis les [versions publiées](https://github.com/Sd-tech-Sol/CarbonPix/releases/latest) et lance-le. Tout est dedans : aucun téléchargement, aucun droit d'administrateur, aucun compte. L'application n'est pas signée : Windows SmartScreen peut demander une confirmation.

## Fiable, déduite ou à vérifier

| Niveau | Ce que ça veut dire |
| --- | --- |
| **Fiable** | La date vient de l'appareil, ou de plusieurs indices indépendants qui concordent, et rien ne la contredit. |
| **Déduite** | Plausible, mais non prouvée : nom de fichier seul, image reçue par messagerie, vidéo convertie, numérisation. |
| **À vérifier** | Un indice contredit la date, ou il n'y a presque rien pour l'établir. |

Un filtre n'affiche que les dates fiables, et le classement par date peut ne contenir qu'elles. La fiche de chaque fichier montre les contrôles réussis et les contradictions. « Fiable » ne veut pas dire infaillible : une horloge mal réglée que rien d'autre ne trahit passe inaperçue.

## Une fiche complète pour chaque fichier

Clique une photo ou une vidéo pour voir tout ce qu'elle peut dire, en mots simples :

- **Photos** : définition en mégapixels, taille d'impression, format, qualité JPEG estimée, taux de compression, profondeur de couleur, netteté mesurée, zones brûlées ou bouchées, exposition, objectif et flash.
- **Vidéos** : définition, cadence exacte, codec avec son profil et son niveau, débit, compression, images clés, profondeur de couleur, HDR et son.
- **Tout le reste** : les métadonnées brutes au complet, avec un filtre, et l'empreinte SHA-256 sur demande.

La netteté, la qualité JPEG et la compression sont des estimations. « Fiches » enregistre un fichier texte par photo ou vidéo, et un tableau qui les réunit.

## Toujours à jour

Pendant que la fenêtre est ouverte, CarbonPix suit les fichiers ajoutés, modifiés, renommés ou supprimés, puis met à jour la liste et les raccourcis déjà créés. Si l'application était fermée, elle se rattrape quand tu rouvres les résultats. Si beaucoup de fichiers disparaissent d'un coup, ou si un dossier n'est plus lisible, rien ne change sans ta confirmation. Ferme CarbonPix avant de débrancher un disque.

## Relier les fichiers

CarbonPix rapproche les fichiers d'une même série ou d'une même source : numéro de série, identifiants de rafale, de Live Photo et de retouche, signature d'encodage, auteur, lieu, heure et numérotation. Chaque lien est expliqué. Deux téléphones du même modèle sans numéro de série ne peuvent pas être distingués.

## Photos presque pareilles

Deux familles, traitées à part : les **versions d'une même image** (réduite, recompressée, sans métadonnées) et les **prises très semblables** (deux minutes d'écart au plus). L'application propose laquelle garder : la plus grande et la mieux documentée, ou la plus nette. Une photo recadrée, pivotée ou inversée n'est pas reconnue.

## Regarder, nommer, raconter

- **Diaporama et plein écran**, avec zoom, pour les photos et les vidéos.
- **Albums** : nomme un groupe (« Camping été 2021 ») et tous ses raccourcis prennent ce nom. Renommer le dossier dans l'Explorateur marche aussi. Les originaux gardent leur nom.
- **Changer de groupe** : glisse une photo ou une vidéo à côté d'une autre. Elle rejoint ce groupe, ses raccourcis et son magazine ; le fichier original ne bouge pas.
- **Extraits et compilations** : choisis 30 secondes d'une vidéo, mets plusieurs extraits bout à bout. Chaque nouvel extrait peut aller tout de suite dans une compilation, ou en commencer une. Rien n'est copié : seuls le début et la fin sont notés. Leurs raccourcis demandent CarbonPix pour s'ouvrir.
- **Magazines PDF** : ton titre et ta photo en couverture, une photo par page ou une mise en page variée, et des pages à feuilleter. Les photos JPEG sont placées telles quelles, sans recompression. Les données cachées de lieu et d'appareil n'y sont pas reprises. Les photos HEIC et RAW sont converties. Un raccourci sur le bureau peut montrer la photo de couverture comme icône.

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
