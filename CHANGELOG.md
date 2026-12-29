# Changelog

Die Release-Notes von Kontor, das Neueste zuerst. Der Abschnitt einer Version ist zugleich der
Text ihres Releases auf Gitea.

## [Unreleased]

### English

The first version. Kontor takes in new music and audiobooks, tags and files them, and keeps the collection in order, next to Navidrome. Every change shows a preview first and can be taken back; only sure matches in `auto` are stored without asking.

#### New
- Inbox with four lanes (`auto`, `preview`, `prepare`, `bootleg`): searches MusicBrainz, on request also by the sound (AcoustID). Upload in the browser, ZIP files too. An album without a cover gets the one of its release from the Cover Art Archive, shown in the preview. The list renews itself and says when a preview or an import is done.
- Library: edit tags of one or many albums, choose covers and artist pictures, find and time lyrics, compute loudness, move albums by your own path rules. A run over many albums can be tried on five first and taken back as one.
- Maintenance: incomplete, damaged and double albums, wrong file endings, names written in several ways, lossless files made from lossy ones. On request (`check_sound`) Kontor asks AcoustID at night whether tags and sound agree.
- Better quality: lists lossy albums and fetches a lossless copy through a plugin; before it replaces one, the preview says what would be lost.
- Audiobooks: joins several files into one m4b with chapters, takes data from Audible or MusicBrainz, keeps the shelf in order.
- New releases: watches artists, labels and series and fetches through plugins. Kontor comes with none.
- Discover: similar artists, and studio albums your collection lacks.
- Listen in the browser: albums, inbox, double albums, lyrics and audiobook chapters.
- Search from every page (`Ctrl`+`K`) for pages, albums, artists, books and actions.
- "Origin" on the album page: why this release was chosen and where each field comes from.
- History with undo for every change. After a crash Kontor repairs what it had begun.
- A sign in the header says whether Kontor is at work; a click shows what runs, how far, and what waits.
- Health page, regular report, daily copy of the database, on request to a second disk.
- Sign in by password or OpenID Connect. HTTP API that reads, starts searches and scans, and with a writing token stores previews and takes changes back.
- Takes over date added, source and the instrumental mark from beets: [UMSTIEG.md](https://github.com/shrippen/Kontor/blob/main/UMSTIEG.md) (German).
- Docker image for amd64 and arm64.

#### Note
- `read_only: true` is the default: Kontor changes no music file until you turn it off.
- Nothing empties the trash but you.
- Have a backup of your music. Navidrome may lose ratings and playlists when folders are renamed.

### Deutsch

Die erste Version. Kontor nimmt neue Musik und Hörbücher an, taggt und sortiert sie ein und pflegt die Sammlung, neben Navidrome. Jede Änderung zeigt vorher eine Vorschau und lässt sich zurücknehmen; nur sichere Treffer in `auto` lagert Kontor von selbst ein.

#### Neu
- Eingang mit vier Fächern (`auto`, `preview`, `prepare`, `bootleg`): Suche bei MusicBrainz, auf Wunsch auch über den Klang (AcoustID). Hochladen im Browser, auch als ZIP. Ein Album ohne Cover bekommt das seiner Ausgabe aus dem Cover Art Archive, die Vorschau zeigt es.
- Bibliothek: Tags eines oder vieler Alben ändern, Cover und Künstlerbilder wählen, Liedtexte suchen und mit Zeiten versehen, Lautheit berechnen, Alben nach eigenen Pfadregeln umziehen. Ein Durchgang über viele Alben lässt sich erst an fünf ausprobieren und als Ganzes zurücknehmen.
- Wartung: unvollständige, beschädigte und doppelte Alben, falsche Dateiendungen, verschieden geschriebene Namen, verlustfreie Dateien aus verlustbehafteten. Auf Wunsch (`check_sound`) fragt Kontor nachts AcoustID, ob Tags und Klang zusammenpassen.
- Bessere Qualität: verlustbehaftete Alben auflisten und über ein Plugin eine verlustfreie Fassung holen; vor dem Ersetzen sagt die Vorschau, was verloren ginge.
- Hörbücher: mehrere Dateien zu einer m4b mit Kapiteln zusammenfügen, Daten von Audible oder MusicBrainz, Ordnung im Regal.
- Neues: Künstler, Labels und Reihen beobachten, über Plugins holen. Kontor bringt keines mit.
- Entdecken: ähnliche Künstler und Studioalben, die der Sammlung fehlen.
- Hineinhören im Browser: Alben, Eingang, doppelte Alben, Liedtexte und Hörbuchkapitel.
- Suche auf jeder Seite (`Strg`+`K`) nach Seiten, Alben, Künstlern, Büchern und Aktionen.
- „Herkunft“ auf der Albumseite: warum diese Ausgabe gewählt wurde und woher jedes Feld stammt.
- Verlauf mit „Rückgängig“ für jede Änderung. Nach einem Absturz bringt Kontor Angefangenes selbst in Ordnung.
- Gesundheitsseite, regelmäßiger Bericht, tägliche Kopie der Datenbank, auf Wunsch auf eine zweite Platte.
- Anmeldung mit Passwort oder OpenID Connect. HTTP-API, die liest, Suche und Einlesen startet und mit einem Token, das schreiben darf, Vorschauen einlagert und Änderungen zurücknimmt.
- Übernimmt Aufnahmedatum, Quelle und „instrumental“ aus beets: [UMSTIEG.md](https://github.com/shrippen/Kontor/blob/main/UMSTIEG.md).
- Docker-Image für amd64 und arm64.

#### Hinweis
- Voreingestellt ist `read_only: true`: Kontor ändert keine Musikdatei, bis du es ausschaltest.
- Den Papierkorb leerst nur du.
- Halte eine Sicherung deiner Musik bereit. Navidrome kann Wertungen und Playlisten verlieren, wenn Ordner anders heißen.
