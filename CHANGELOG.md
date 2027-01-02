# Changelog

Die Release-Notes von Kontor, das Neueste zuerst. Der Abschnitt einer Version ist zugleich der
Text ihres Releases auf Gitea und GitHub.

## [Unreleased]

### English

#### New
- Plugins from your own Git server: name a repository (Gitea, Forgejo, GitHub or GitLab, with a token or, for Gitea and Forgejo, by OAuth). Kontor looks for new versions each night, puts one in place on a click, and can go back to the one before.
- Settings: the gear in the header leads to everything `kontor.yaml` holds and to the keys of other services. Changes are collected and saved together; Kontor then restarts by itself, and goes back to the old settings should it not start with the new ones.
- Path rules can be put together from blocks, one line per folder, with a preview beside them; those of audiobooks too. The text stays for everything else.
- “Maintenance” starts the first step right in the list (cover, lyrics, ending, comparing, tags), and that page leads on to the next album.
- The history can be searched by album, book, artist or folder, and filtered by kind and state.
- Right after storing, the inbox row of an album offers “Undo”.
- Appearance: at the foot of each page choose light, dark, or as the device. The choice is kept in the browser.
- Concerts: a new tab under Discover lists announced concerts near you of watched and, by the plays of Navidrome, often played artists, from MusicBrainz and, with a key, Ticketmaster.
- Each page names the version of Kontor at its foot. It leads to a new page “About Kontor” with what is new, the source code, where to report bugs, and what Kontor builds on.
- The player bar shows cover, title and artist (audiobooks: author) and has a volume slider and a mute button (key `M`); the browser keeps the loudness.
- With a token that may write, the API can watch an artist and hide a suggestion.
- “Music” filters by genre; the genres of an album and in “Statistics” lead there.
- Every artist has a page: your albums, below them what is missing, with watching, picture and concerts. The artist on an album page and the search lead there, also without a MusicBrainz number.
- To select albums, click their covers; with Shift all in between. The page stays where it is.
- Shelf on the start page: in large collections a decade goes on over further boards, so every album can be seen and clicked.
- On wide screens the covers of “Music” and “Audiobooks” use the free margins.

#### Fixed
- Audiobooks: a file that lacks only its last moment no longer keeps the book out. The preview and the history name it; a file that is really cut off still keeps it out. Books refused for this before need a preview by hand once.
- Albums of several discs list their tracks under a head for each disc, with its name if it has one, instead of numbers like “2.1”.
- Tidier pages: heads of number columns match the others, numbers no longer take a third of a table, rows with a play button are level, headings keep clear of the text above, and each section has one yellow button.
- Lists in “Maintenance” show the cover beside each album and book.
- Path rules of an audiobook library: if `kontor.yaml` is broken when you stage them, the page says what is wrong and keeps the typed text, instead of showing the error page.
- Settings: in a window about 1050 px wide the list of the areas and the preview of the path builder no longer slide below the header while the page scrolls.
- Books in the wrong folder show the old and the new folder in one line, with the new part marked.
- “Duplicate tracks” lists the tracks of the same two albums in one table, a column for each album.
- Path builder: with a “$” alone in a line, the preview no longer marks an equal field before the one meant.
- The inbox names an album once it is stored and shows its cover, instead of the folder alone.
- On the phone the music and “Discover” need less room above the covers and per suggestion.
- “Statistics” shows no empty chart when no album has a date added.
- Pages open faster on the first visit: style sheets and scripts go out packed, about a quarter of their size.
- The folders of the library are shown 200 at a time; with thousands of artists the page was endless.
- With a large library, tag rules are tried faster.
- Settings: path rules of an audiobook library that others refer to by a YAML anchor can be changed; the others keep theirs.
- Changed MusicBrainz entries, New and Announced releases, foreign files and empty folders: lists longer than 200 are now paged; the rest could not be reached.
- Audiobooks: Kontor reads the subtitle other programs write into M4A/M4B files (`©st3`), and removes it when it writes or empties the subtitle.
- With `read_only: true` pages no longer offer to move albums, write lyrics or make a preview, which Kontor would refuse.
- The health page says when Navidrome lacks user or password, and when Last.fm rejects the key.
- Selecting albums and previewing or storing in the inbox give up after 20 seconds without an answer and say so; nothing is sent twice.
- Settings: an entry that does not work now marks every field it is about, also for audiobook libraries.
- What you type into the search of the library is no longer lost when you start picking or click a filter, or type before the page is ready.
- Music plays on after you upload a file.
- “Try again” right after a failed handover no longer leaves a download waiting.
- The inbox says when it is not clear which file is which track, as that lowers the percentage.
- Replacing an album judges an MP3 that ends mid-way through a piece as the damage check does: if its end has faded out, it no longer counts as damaged.
- The damage check now also hears the end of an MP3 for which ffmpeg guesses a far too long length; one that has faded out no longer counts as damaged.
- The inbox no longer calls an album stored that was removed outside of Kontor, if an earlier one of the same name was stored.
- Audiobooks: Kontor reads the publisher audiobookshelf writes into the files. After the update it reads all audiobooks once more; the files stay as they are.
- Audiobooks: the inbox refuses a part of a series with a semicolon, which would read as two.
- A link to a file in the same library is no longer read again by the damage check of the music each night, and Kontor now notices a change of the file behind it, for audiobooks too. Links that lead over another link stay as they were.
- The page “Artist names” no longer reads all answers of MusicBrainz at every visit: with a large library it takes seconds only after a restart or after new answers.
- Audiobooks: an import a restart finishes is no longer logged as failed.
- A change that cannot be taken back because of a link says so.
- What you ask for in the inbox is no longer dropped if the inbox is not mounted when its turn comes: it runs once the inbox is back.
- If the disk of the inbox goes while Kontor works on it, no album gets the blame for it.
- `kontor preview` works with `read_only: true` on a new install, where there is no trash yet.
- Rules pages: if `kontor.yaml` cannot be read, saving names the file instead of the rules you typed, and keeps these.
- The inbox says when storing from `auto` did not work and Kontor tries it again.
- The API names when a failed preview is tried again (`next_preview`).
- The preview of an album says when its genres are missing as Last.fm did not answer, and why.
- Settings: if `kontor.yaml` was changed by hand so that the waiting changes no longer fit it, saving and the pages of the rules say that these are discarded, and keep what you typed. While the file itself has a mistake, the changes wait.
- After Kontor writes tags into a fragmented MP4 file, players that use its seek table (GStreamer) find the sound again after a jump.
- Signed out, the search from anywhere says so. A list of tracks or chapters that does not come is given up after two minutes, and its button is free again.
- A file whose tags are far too large no longer fills the memory: Kontor names it as unreadable and goes on.
- Loudness of an album with several discs: a run you stop while it is written counts it as done.
- Handing over a held download just as its run ends: deleting it in that moment no longer removes files that are on their way into the inbox.
- In the inbox, retries of failed previews no longer pause for good if the queue was full at the wrong moment.
- Files that stay in the inbox because the library has them already are no longer shown as a failure.
- The damage check and the writing of tags no longer load a whole file into the memory.
- A picture file over 100 MB no longer counts as the cover of an album or an audiobook; reading it took twice its size in memory.
- Kontor now refuses a `kontor.yaml` in which `backup` and `artist_images` are the same folder or one lies in the other: pictures and originals would mix.
- The damage check no longer reports files that lost nothing, or only their last moment; new files are still warned of for the latter, and such a copy never pushes out a whole one by itself.

#### Note
- The example for Compose now sets `security_opt: ["no-new-privileges:true"]`. An existing installation needs that line in its own `docker-compose.yml`; Kontor runs without it as before.
- Rules in `kontor.yaml` have limits now, so that none can fill the memory: 100 rules, 16 folders a path, 8 kinds of `%aunique`, 100 replacements, repetitions in all patterns together up to about `.{0,140}` (words count only behind a repetition). Kontor does not start with a file beyond them and names the entry; usual rules are far below. Of a tag longer than 512 bytes the replacements see only the start.

### Deutsch

#### Neu
- Plugins vom eigenen Git-Server: ein Repo angeben (Gitea, Forgejo, GitHub oder GitLab, mit Token, bei Gitea und Forgejo auch über OAuth). Kontor sucht jede Nacht nach neuen Fassungen, spielt sie auf Klick ein und kann zur vorigen zurück.
- Einstellungen: Das Zahnrad im Kopf führt zu allem, was in `kontor.yaml` steht, und zu den Schlüsseln anderer Dienste. Änderungen werden gesammelt und zusammen gespeichert; Kontor startet dann selbst neu und nimmt die alten Einstellungen zurück, falls es mit den neuen nicht startet.
- Pfadregeln lassen sich aus Bausteinen zusammensetzen, eine Zeile je Ordner, mit Vorschau daneben; auch die der Hörbücher. Der Text bleibt für alles andere.
- „Wartung“ tut den ersten Schritt gleich in der Liste (Cover, Liedtexte, Endung, Abgleich, Tags), und die Seite führt zum nächsten Album.
- Der Verlauf lässt sich nach Album, Buch, Künstler oder Ordner durchsuchen und nach Art und Zustand filtern.
- Gleich nach dem Einlagern bietet die Zeile im Eingang „Rückgängig“ an.
- Aussehen: Am Fuß jeder Seite lässt sich hell, dunkel oder wie das Gerät wählen. Die Wahl bleibt im Browser.
- Konzerte: Ein neuer Reiter unter „Entdecken“ zeigt angekündigte Konzerte in deiner Nähe von beobachteten und, nach den Hörzahlen aus Navidrome, viel gehörten Künstlern, aus MusicBrainz und, mit Schlüssel, Ticketmaster.
- Jede Seite nennt unten die Version von Kontor. Sie führt zur neuen Seite „Über Kontor“: was neu ist, Quelltext, wo man Fehler meldet und worauf Kontor aufbaut.
- Mit einem Token, das schreiben darf, kann die API einen Künstler beobachten und einen Vorschlag ausblenden.
- „Musik“ filtert nach Genre; die Genres eines Albums und in der „Auswertung“ führen dorthin.
- Alben wählst du mit einem Klick aufs Cover, mit Umschalt alle dazwischen. Die Seite bleibt, wo sie ist.
- Die Abspielleiste zeigt Cover, Titel und Künstler (bei Hörbüchern den Autor) und hat Lautstärkeregler und Stumm-Knopf (Taste `M`); die Lautstärke merkt sich der Browser.
- Regal auf der Startseite: Bei großen Sammlungen läuft ein Jahrzehnt über weitere Bretter, jedes Album ist sichtbar und anklickbar.
- Auf breiten Bildschirmen nutzen die Cover von „Musik“ und „Hörbücher“ den freien Rand.
- Jeder Künstler hat eine Seite: deine Alben, darunter, was fehlt, dazu Beobachten, Bild und Konzerte. Der Künstler auf der Albumseite und die Suche führen dorthin, auch ohne MusicBrainz-Nummer.

#### Behoben
- Hörbücher: Eine Datei, der nur der letzte Augenblick fehlt, hält das Buch nicht mehr auf. Vorschau und Verlauf nennen sie; eine wirklich abgeschnittene hält es weiter auf. Für Bücher, die deshalb schon abgelehnt wurden, einmal von Hand die Vorschau starten.
- Alben mit mehreren CDs zeigen ihre Titel unter einer Überschrift je CD, mit deren Namen, wenn sie einen hat, statt mit Nummern wie „2.1“.
- Aufgeräumtere Seiten: Köpfe von Zahlenspalten passen zu den anderen, Nummern nehmen nicht mehr ein Drittel der Tabelle ein, Zeilen mit Abspielknopf stehen gerade, Überschriften halten Abstand, und jeder Abschnitt hat einen gelben Knopf.
- Die Listen der „Wartung“ zeigen neben jedem Album und Hörbuch das Cover.
- Pfadregeln einer Hörbuch-Bibliothek: Ist `kontor.yaml` beim Vormerken kaputt, sagt die Seite, was falsch ist, und behält den getippten Text, statt die Fehlerseite zu zeigen.
- Hörbücher im falschen Ordner zeigen den alten und den neuen Ordner in einer Zeile, der neue Teil ist markiert.
- „Doppelte Titel“ zeigt die Titel derselben zwei Alben in einer Tabelle, eine Spalte je Album.
- Der Eingang nennt ein Album nach dem Einlagern beim Namen und zeigt sein Cover, statt nur den Ordner.
- Am Handy brauchen „Musik“ über den Covern und „Entdecken“ je Vorschlag weniger Platz.
- Einstellungen: Eine Eingabe, die nicht geht, markiert jetzt alle betroffenen Felder, auch bei Hörbuch-Bibliotheken.
- „Auswertung“ zeigt kein leeres Diagramm mehr, wenn kein Album ein Aufnahmedatum hat.
- Pfad-Baukasten: Steht in einer Zeile ein einzelnes „$“, trifft der Baukasten nicht mehr ein gleiches Feld vor dem gemeinten.
- Beim ersten Besuch öffnen sich Seiten schneller: Gestaltung und Skripte gehen gepackt raus, gut ein Viertel so groß.
- Die Ordner der Bibliothek erscheinen in Seiten zu 200; bei Tausenden Künstlern war die Seite endlos.
- Tag-Regeln lassen sich bei großer Bibliothek schneller ausprobieren.
- Einstellungen: Pfadregeln einer Hörbuch-Bibliothek, auf die andere über einen YAML-Anker verweisen, lassen sich ändern; die anderen behalten ihre.
- Geänderte MusicBrainz-Einträge, „Neues“ und „Angekündigt“, fremde Dateien und leere Ordner: Listen mit mehr als 200 Einträgen blättern jetzt; der Rest war nicht erreichbar.
- Hörbücher: Kontor liest den Untertitel, den andere Programme in M4A/M4B-Dateien schreiben (`©st3`), und entfernt ihn, wenn es den Untertitel schreibt oder leert.
- Mit `read_only: true` bieten die Seiten nicht mehr an, Alben umzuziehen, Liedtexte zu schreiben oder eine Vorschau zu erstellen; Kontor würde das ablehnen.
- Die Seite „Gesundheit“ sagt, wenn für Navidrome Benutzer oder Passwort fehlt und wenn Last.fm den Schlüssel ablehnt.
- Auswahl sowie Vorschau und Einlagern im Eingang geben nach 20 Sekunden ohne Antwort auf und sagen das; nichts wird doppelt gesendet.
- Was du in die Suche der Bibliothek tippst, geht nicht mehr verloren, wenn du „Auswählen“ oder einen Filter anklickst oder tippst, bevor die Seite fertig ist.
- Die Musik läuft weiter, nachdem du eine Datei hochgeladen hast.
- Einstellungen: In einem rund 1050 px breiten Fenster verschwinden die Liste der Bereiche und die Vorschau des Pfad-Baukastens beim Rollen nicht mehr unter dem Kopf.
- „Neu versuchen“ gleich nach einer gescheiterten Übergabe lässt einen Download nicht mehr auf „wartet“ stehen.
- Der Eingang sagt, wenn sich die Dateien den Titeln nicht eindeutig zuordnen lassen, denn das senkt den Prozentwert.
- Beim Ersetzen eines Albums gilt für eine MP3, die mitten in einem Stück endet, dasselbe Urteil wie in der Schadensprüfung: Ist ihr Ende ausgeklungen, gilt sie nicht mehr als beschädigt.
- Die Schadensprüfung hört jetzt auch das Ende einer MP3, deren Länge ffmpeg viel zu hoch schätzt; eine ausgeklungene gilt nicht mehr als beschädigt.
- Der Eingang nennt ein Album nicht mehr „eingelagert“, das außerhalb von Kontor entfernt wurde, wenn ein früheres mit demselben Namen eingelagert wurde.
- Hörbücher: Kontor liest den Verlag, den audiobookshelf in die Dateien schreibt. Nach dem Update liest es alle Hörbücher einmal neu; die Dateien bleiben, wie sie sind.
- Hörbücher: Der Eingang lehnt einen Teil einer Reihe mit Semikolon ab, weil er als zwei gelesen würde.
- Eine Verknüpfung auf eine Datei in derselben Bibliothek liest die Schadensprüfung der Musik nicht mehr jede Nacht neu, und eine Änderung der verknüpften Datei bemerkt Kontor jetzt, auch bei Hörbüchern. Für Verknüpfungen, die über eine weitere führen, ändert sich nichts.
- Die Seite „Künstlernamen“ liest nicht mehr bei jedem Aufruf alle Antworten von MusicBrainz neu: Bei großen Bibliotheken dauert sie nur noch nach einem Neustart oder nach neuen Antworten Sekunden.
- Hörbücher: Ein Einlagern, das der Neustart zu Ende führt, steht nicht mehr als Fehler im Log.
- Lässt sich eine Änderung wegen einer Verknüpfung nicht zurücknehmen, sagt Kontor das.
- Ein Auftrag im Eingang geht nicht mehr verloren, wenn der Eingang nicht eingehängt ist, sobald er an die Reihe kommt: Er läuft, wenn der Eingang wieder da ist.
- Verschwindet die Platte des Eingangs, während Kontor darin arbeitet, bekommt kein Album mehr die Schuld dafür.
- `kontor preview` geht mit `read_only: true` auch bei einer neuen Installation, in der es noch keinen Papierkorb gibt.
- Regelseiten: Lässt sich `kontor.yaml` nicht lesen, nennt das Speichern die Datei statt der getippten Regeln als Ursache und behält diese.
- Der Eingang sagt, wenn das Einlagern aus `auto` nicht geklappt hat und Kontor es wieder versucht.
- Die API nennt, wann eine gescheiterte Vorschau wieder versucht wird (`next_preview`).
- Die Vorschau eines Albums sagt, wenn Genres fehlen, weil Last.fm nicht geantwortet hat, und warum.
- Einstellungen: Passen die vorgemerkten Änderungen nach einer Änderung von Hand nicht mehr zu `kontor.yaml`, sagen auch das Speichern und die Seiten der Regeln, dass sie verworfen sind, und behalten, was du getippt hast. Steckt der Fehler in der Datei selbst, warten die Änderungen.
- Schreibt Kontor Tags in eine fragmentierte MP4-Datei, finden Player, die deren Sprungtabelle nutzen (GStreamer), nach einem Sprung den Ton wieder.
- Abgemeldet sagt die Suche über alles das jetzt. Eine Liste mit Titeln oder Kapiteln, die nicht kommt, wird nach zwei Minuten aufgegeben, und ihr Knopf ist wieder frei.
- Eine Datei mit viel zu großen Tags füllt nicht mehr den Arbeitsspeicher: Kontor meldet sie als unlesbar und macht weiter.
- Lautheit eines Albums mit mehreren CDs: Hältst du den Lauf an, während es geschrieben wird, zählt es als erledigt.
- Übergibst du einen zurückgehaltenen Download genau, während sein Lauf endet, entfernt Löschen in diesem Moment keine Dateien mehr, die gerade in den Eingang gehen.
- Im Eingang bleiben Wiederholungen gescheiterter Vorschauen nicht mehr stehen, wenn die Warteschlange im falschen Moment voll war.
- Dateien, die im Eingang bleiben, weil die Bibliothek sie schon hat, zeigt Kontor nicht mehr als Fehler.
- Die Schadensprüfung und das Schreiben von Tags laden keine ganze Datei mehr in den Speicher.
- Eine Bilddatei über 100 MB gilt nicht mehr als Cover eines Albums oder Hörbuchs; sie zu lesen brauchte doppelt so viel Arbeitsspeicher.
- Kontor lehnt jetzt eine `kontor.yaml` ab, in der `backup` und `artist_images` derselbe Ordner sind oder einer im anderen liegt: Bilder und Originale würden sich vermischen.
- Die Schadensprüfung meldet keine Dateien mehr, denen nichts oder nur der letzte Augenblick fehlt; bei neuen Dateien warnt sie davor weiter, und so eine Kopie verdrängt nie von selbst eine ganze.

#### Hinweis
- Die Compose-Vorlage setzt jetzt `security_opt: ["no-new-privileges:true"]`. Bestehende Installationen brauchen die Zeile in ihrer eigenen `docker-compose.yml`; ohne sie läuft Kontor wie bisher.
- Regeln in `kontor.yaml` haben jetzt Grenzen, damit keine den Speicher füllt: 100 Regeln, 16 Ordner je Pfad, 8 Arten von `%aunique`, 100 Ersetzungen, Wiederholungen in allen Mustern zusammen bis etwa `.{0,140}` (Text zählt nur hinter einer Wiederholung). Mit einer Datei darüber startet Kontor nicht und nennt den Eintrag; übliche Regeln liegen weit darunter. Von einem Tag über 512 Bytes sehen die Ersetzungen nur den Anfang.

## [0.1.2] — 2026-12-31

### English

A fix for slow disks: the checks of the night wait longer for a disk that stalls.

#### Fixed
- When the disk of the database stalls for more than five seconds, the nightly checks no longer give up for the night. Kontor now waits up to a minute, also when you save something on a page.
- When Kontor is stopped, it no longer finishes tidying its database first.

[All changes since 0.1.1](https://github.com/shrippen/Kontor/compare/v0.1.1...v0.1.2)

### Deutsch

Eine Korrektur für langsame Platten: Die nächtlichen Prüfungen warten länger auf eine Platte, die hängt.

#### Behoben
- Hängt die Platte der Datenbank länger als fünf Sekunden, geben die nächtlichen Prüfungen nicht mehr für die ganze Nacht auf. Kontor wartet jetzt bis zu einer Minute, auch wenn du auf einer Seite etwas speicherst.
- Beim Beenden räumt Kontor seine Datenbank nicht mehr erst zu Ende auf.

[Alle Änderungen seit 0.1.1](https://github.com/shrippen/Kontor/compare/v0.1.1...v0.1.2)

## [0.1.1] — 2026-12-30

### English

A fix for large libraries: the checks of the night no longer get in each other's way.

#### Fixed
- In a large library the nightly checks (damage, fingerprints, highs, tags against the sound) stopped each other with "database is locked", and what stopped was left out for that night. Now they wait for each other instead.

[All changes since 0.1.0](https://github.com/shrippen/Kontor/compare/v0.1.0...v0.1.1)

### Deutsch

Eine Korrektur für große Sammlungen: Die nächtlichen Prüfungen kommen sich nicht mehr in die Quere.

#### Behoben
- In einer großen Sammlung brachen sich die nächtlichen Prüfungen (Schäden, Fingerabdrücke, Höhen, Tags gegen den Klang) gegenseitig mit „database is locked“ ab und fielen für die Nacht aus. Jetzt warten sie stattdessen aufeinander.

[Alle Änderungen seit 0.1.0](https://github.com/shrippen/Kontor/compare/v0.1.0...v0.1.1)

## [0.1.0] — 2026-12-30

### English

The first version. Kontor takes in new music and audiobooks, tags and files them, and keeps the collection in order, next to Navidrome. Every change shows a preview first and can be taken back as long as the originals lie in the trash; only sure matches in `auto` are stored without asking.

#### New
- Inbox with four lanes (`auto`, `preview`, `prepare`, `bootleg`): searches MusicBrainz, on request also by the sound (AcoustID). Upload in the browser, ZIP files too. An album without a cover gets the one of its release from the Cover Art Archive, shown in the preview. The list renews itself, the row you work on stays in its place and names the next step. A preview MusicBrainz was too busy for is tried again.
- Library: edit tags of one or many albums, choose covers and artist pictures, find and time lyrics, compute loudness, move albums by your own path rules. A run over many albums can be taken back as one; tags, spellings, loudness and moves can be tried on five first.
- Maintenance: incomplete, damaged and double albums, wrong file endings, names written in several ways, lossless files made from lossy ones. On request (`check_sound`) Kontor asks AcoustID at night whether tags and sound agree.
- Better quality: lists lossy albums and fetches a lossless copy through a plugin; before it replaces one, the preview says what would be lost.
- Audiobooks: upload in the browser, join several files into one m4b with chapters, take data from Audible or MusicBrainz, edit fields and cover on the shelf, keep the folders in order. On request Kontor says which volumes of a series are missing or announced.
- New releases: watches artists, labels and series and fetches through plugins. Kontor comes with none.
- Discover: similar artists, and studio albums your collection lacks.
- Listen in the browser: albums, inbox, double albums, lyrics and audiobook chapters.
- Search from every page (`Ctrl`+`K`) for pages, albums, artists, books and actions. `?` lists the keys.
- Every page shows what Kontor is doing right now, and says errors in plain words.
- "Origin" on the album page: why this release was chosen and where each field comes from.
- History with undo for every change. After a crash Kontor repairs what it had begun.
- Health page, regular report, daily copy of the database, on request to a second disk.
- Sign in by password or OpenID Connect. HTTP API that reads, starts searches and scans, and with a writing token stores previews and takes changes back.
- Takes over date added, source and the instrumental mark from beets: [UMSTIEG.md](https://github.com/shrippen/Kontor/blob/main/UMSTIEG.md) (German).
- Docker image for amd64 and arm64.

#### Note
- `read_only: true` is the default: Kontor changes no music file until you turn it off. Until then the inbox only lists and searches; previews and uploads need it off.
- Nothing empties the trash but you. What you delete there can no longer be taken back.
- Kontor lays a small hidden file into library and inbox (`.kontor-library`, `.kontor-inbox`), to tell them from a disk that is not mounted. Leave it there.
- Kontor asks outside services about your music: by default among others MusicBrainz, the Cover Art Archive, Deezer, ListenBrainz and sources of lyrics, with names, IDs, track counts and lengths, never with files. `discover: false` turns the suggestions off.
- Have a backup of your music. Navidrome may lose ratings and playlists when folders are renamed.

### Deutsch

Die erste Version. Kontor nimmt neue Musik und Hörbücher an, taggt und sortiert sie ein und pflegt die Sammlung, neben Navidrome. Jede Änderung zeigt vorher eine Vorschau und lässt sich zurücknehmen, solange die Originale im Papierkorb liegen; nur sichere Treffer in `auto` lagert Kontor von selbst ein.

#### Neu
- Eingang mit vier Fächern (`auto`, `preview`, `prepare`, `bootleg`): Suche bei MusicBrainz, auf Wunsch auch über den Klang (AcoustID). Hochladen im Browser, auch als ZIP. Ein Album ohne Cover bekommt das seiner Ausgabe aus dem Cover Art Archive, die Vorschau zeigt es. Die Liste erneuert sich, die Zeile, an der du arbeitest, bleibt an ihrem Platz und nennt den nächsten Schritt. War MusicBrainz überlastet, versucht Kontor die Vorschau noch einmal.
- Bibliothek: Tags eines oder vieler Alben ändern, Cover und Künstlerbilder wählen, Liedtexte suchen und mit Zeiten versehen, Lautheit berechnen, Alben nach eigenen Pfadregeln umziehen. Ein Durchgang über viele Alben lässt sich als Ganzes zurücknehmen; Tags, Schreibweisen, Lautheit und Umzug lassen sich erst an fünf ausprobieren.
- Wartung: unvollständige, beschädigte und doppelte Alben, falsche Dateiendungen, verschieden geschriebene Namen, verlustfreie Dateien aus verlustbehafteten. Auf Wunsch (`check_sound`) fragt Kontor nachts AcoustID, ob Tags und Klang zusammenpassen.
- Bessere Qualität: verlustbehaftete Alben auflisten und über ein Plugin eine verlustfreie Fassung holen; vor dem Ersetzen sagt die Vorschau, was verloren ginge.
- Hörbücher: im Browser hochladen, mehrere Dateien zu einer m4b mit Kapiteln zusammenfügen, Daten von Audible oder MusicBrainz übernehmen, Angaben und Cover im Regal ändern, Ordner in Ordnung halten. Auf Wunsch sagt Kontor, welche Bände einer Reihe fehlen oder angekündigt sind.
- Neues: Künstler, Labels und Reihen beobachten, über Plugins holen. Kontor bringt keines mit.
- Entdecken: ähnliche Künstler und Studioalben, die der Sammlung fehlen.
- Hineinhören im Browser: Alben, Eingang, doppelte Alben, Liedtexte und Hörbuchkapitel.
- Suche auf jeder Seite (`Strg`+`K`) nach Seiten, Alben, Künstlern, Büchern und Aktionen. `?` zeigt die Tasten.
- Jede Seite zeigt, was Kontor gerade tut, und nennt Fehler in verständlichen Worten.
- „Herkunft“ auf der Albumseite: warum diese Ausgabe gewählt wurde und woher jedes Feld stammt.
- Verlauf mit „Rückgängig“ für jede Änderung. Nach einem Absturz bringt Kontor Angefangenes selbst in Ordnung.
- Gesundheitsseite, regelmäßiger Bericht, tägliche Kopie der Datenbank, auf Wunsch auf eine zweite Platte.
- Anmeldung mit Passwort oder OpenID Connect. HTTP-API, die liest, Suche und Einlesen startet und mit einem Token, das schreiben darf, Vorschauen einlagert und Änderungen zurücknimmt.
- Übernimmt Aufnahmedatum, Quelle und „instrumental“ aus beets: [UMSTIEG.md](https://github.com/shrippen/Kontor/blob/main/UMSTIEG.md).
- Docker-Image für amd64 und arm64.

#### Hinweis
- Voreingestellt ist `read_only: true`: Kontor ändert keine Musikdatei, bis du es ausschaltest. Solange listet und sucht der Eingang nur; Vorschau und Hochladen gibt es erst danach.
- Den Papierkorb leerst nur du. Was du dort löschst, lässt sich nicht mehr zurücknehmen.
- Kontor legt eine kleine versteckte Datei in Bibliothek und Eingang (`.kontor-library`, `.kontor-inbox`), um sie von einer nicht eingehängten Platte zu unterscheiden. Lass sie liegen.
- Kontor fragt fremde Dienste nach deiner Musik: voreingestellt unter anderem MusicBrainz, Cover Art Archive, Deezer, ListenBrainz und Quellen für Liedtexte, mit Namen, IDs, Titelzahl und Längen, nie mit Dateien. `discover: false` schaltet die Vorschläge ab.
- Halte eine Sicherung deiner Musik bereit. Navidrome kann Wertungen und Playlisten verlieren, wenn Ordner anders heißen.
