# Konzept

## Ziel

Im Kontor kam Ware an, wurde geprüft, verbucht, eingelagert und in Ordnung gehalten. Das
Programm macht das mit Musik:

1. **Eingang:** Ordner aus der MusicInbox prüfen, taggen, einsortieren. Was MusicBrainz nicht
   kennt, wartet, und Kontor hilft beim Eintragen.
2. **Nachschub:** Künstler beobachten, neue Releases über Plugins holen (zuerst plugin).
3. **Sammlung:** Die ganze Bibliothek verwalten: Tags, Cover, Lyrics, Ordnerstruktur, Lücken,
   Dubletten, Qualität.

Navidrome spielt ab. Kontor sorgt dafür, dass die Dateien stimmen.

Dasselbe für Hörbücher und Hörspiele (Eigentümer 21.12.2026): jedes Buch eine m4b mit Tags von
Audible und MusicBrainz, in Ordnern, die audiobookshelf liest (LASTENHEFT G-01 bis G-08).

## Ausgangslage

Gemessen am 20.12.2026 an der Inbox und an der lokalen Kopie der beets-Bibliothek.

| | |
|---|---|
| Bibliothek | 6.614 Alben, 125.751 Titel; 89.564 FLAC, 35.284 MP3 |
| Mit MusicBrainz-ID | 6.444 Alben (97 %) |
| Lyrics | 36.026 Titel mit Text, 21.693 als instrumental markiert |
| Lücken | 150 Alben mit fehlenden Titeln (nur Einzel-Discs gezählt), 173 ohne Cover, 104 ohne Originaljahr |
| Ordner | meist `Künstler/[Jahr] Album/Disc.Nr - Titel`; eigene Ordner für `Soundtracks` und `Various Artists` |
| Album-Künstler mit MusicBrainz-ID | 1.530; 563 davon mit mindestens 3 Alben |
| Inbox | `prepare` 106 Einträge, `auto` 29 |

In `prepare` liegen den Namen nach vor allem Spielemusik, Fan-Arrangements, Gamerips und
Kleinkunst. Der Warteplatz ist deshalb eine Hauptfunktion.

## Entscheidungen

| | Entschieden am 20.12.2026 |
|---|---|
| Unterbau | wrtag statt beets. Reines Go, kein Python im Kern |
| Lizenz | GPL-3.0, folgt aus wrtag |
| Sichtbarkeit | vorerst privat |
| Ordner der Inbox | siehe nächster Abschnitt |

## Eingang

| Ordner | Was geschieht |
|---|---|
| `auto` | Importiert von selbst, wenn der Treffer sicher ist. Sonst wartet das Album auf deine Wahl |
| `preview` | Zeigt nur, was geschehen würde |
| `prepare` | Warteplatz: sucht regelmäßig erneut, bietet Eintragshilfe |
| `bootleg` | Wird eingelagert, wie es ist, nach deiner Bestätigung. Keine Suche; als einziges Tag kommt `RELEASESTATUS=bootleg` dazu |

```
 MusicInbox/auto ──► Treffer suchen ──┬─ sicher ─────────────► Plan ──► Import
                                      ├─ unklar ──► du wählst ──► Plan ──► Import
                                      └─ keiner ──► prepare
 MusicInbox/prepare ─► sucht nach 1, 3, 7 Tagen, dann wöchentlich
                       ├─ gefunden ───────────────► Meldung ──► Plan ──► Import
                       └─ du trägst bei MusicBrainz ein ─► ID kommt zurück ─► Import
 MusicInbox/bootleg ─► Plan aus den vorhandenen Tags ───────► Import
 Plugin ─────────────► geprüft ──► MusicInbox/auto
```

**Sicher** heißt: Übereinstimmung mindestens 95 % (die Schwelle von wrtag), gleiche Titelzahl,
Längen passen, und kein zweiter Treffer liegt gleichauf. Die Schwelle ist einstellbar.

### Eintragshilfe

MusicBrainz nimmt über seine API keine neuen Releases an, wohl aber ein
[vorausgefülltes Formular](https://wiki.musicbrainz.org/Development/Seeding/Release_Editor).
Kontor sammelt die Angaben, du wählst je Feld, ein Klick öffnet das gefüllte Formular.
**Absenden tust immer du.** MusicBrainz leitet mit der neuen ID an Kontor zurück
(`redirect_uri`), und der Import läuft mit genau diesem Release.

| Quelle | Weg |
|---|---|
| Tidal, Deezer, Bandcamp, iTunes, Qobuz u. a. | [Harmony](https://github.com/kellnerd/harmony) mit URL oder Barcode öffnen |
| VGMdb | Keine offizielle API, Seite hinter Cloudflare. Du öffnest sie im Browser, ein Bookmarklet schickt die Angaben an Kontor. Cloudflare wird nicht umgangen |
| Discogs | API mit eigenem Token |
| Nur Dateien | Tags, Dateinamen, Längen, beiliegende Textdateien |

## Sammlung verwalten

| Bereich | Was Kontor kann |
|---|---|
| Tags | Einzeln und für viele Alben ändern; Abgleich mit MusicBrainz, Feld für Feld |
| Cover | Cover Art Archive, Ordner, eigenes Bild; immer als lose Datei, nie eingebettet (Eigentümer 26.12.2026) |
| Lyrics | Suchen bei mehreren Quellen (LASTENHEFT Y-01), ansehen, Zeilen und Zeiten ändern, verschieben; als `.lrc` neben der Datei; `.txt` wird `.lrc` (Y-06) |
| Navidrome-Beiwerk | Was Navidrome als lose Datei liest, stellt Kontor bereit: Cover, Disc-Bilder, Künstlerbilder, Liedtexte (LASTENHEFT A-15) |
| Ordner | Regeln je Art (Album, Soundtrack, Verschiedene, ohne MusicBrainz), Vorschau an echten Alben, Umzug als Plan |
| Künstler | Schreibweisen zusammenführen, Diskografie mit Lücken |
| Zustand | Unvollständig, ohne Cover, ohne Jahr, Dubletten, beschädigt, fremde Dateien, Änderungen in MusicBrainz |
| Qualität | FLAC gegen MP3 sehen, bessere Fassung suchen |

**Die Dateien sind die Wahrheit.** Das Verzeichnis der Alben in `kontor.db` lässt sich aus ihnen
neu aufbauen. Warteplatz, Regeln, Verlauf und Beobachtung stehen allein dort und werden täglich
gesichert; geht die Datenbank verloren, ist Rückgängig bis zur letzten Sicherung weg. Ändert ein anderes Programm Dateien, merkt das der Abgleich.

### Jede Änderung in vier Schritten

```
 Plan ──────────► Vorschau ─────► Ausführen ─────────► Verlauf
 alte und neue    du siehst       Datei für Datei,     Rückgängig stellt
 Tags und Pfade   jede Änderung   mit Protokoll        Tags und Pfade her
```

Der Import kopiert in die Bibliothek und legt danach die unveränderten Originale in den Papierkorb (Eigentümer 22.12.2026). Gelöschtes wandert in einen Papierkorb außerhalb der Bibliothek; liegt er auf einem anderen Dateisystem, kopiert rsync (Eigentümer 23.12.2026). Kontor leert ihn nie von selbst (Eigentümer 22.12.2026).
Bricht ein Umzug ab, macht Kontor beim Start anhand des Protokolls weiter oder zurück.

## Was es schon gibt

| Programm | Übernehmen | Fehlt |
|---|---|---|
| [wrtag](https://github.com/sentriz/wrtag) (GPL-3.0) | Abgleich, Tags, Pfade, Cover, Lyrics-Suche | Bibliothek, Warteplatz, Rückgängig, Holen |
| [beets-flask](https://github.com/metasauce/beets-flask) (MIT) | Vorschau, mehrere Inboxen | Eintragen, Holen, Pflege |
| [Lidarr](https://github.com/Lidarr/Lidarr) (GPL-3.0) | Künstler mit Profil, Liste „Fehlt“ | Musik, die nicht in MusicBrainz steht |
| [SoulSync](https://github.com/Nezreka/SoulSync) (MIT) | Prüfung geladener Dateien, Quellen in Reihenfolge | VGMdb und Warteplatz im README nicht gefunden; dazu Filme, Spiele, Player |

## Technik

### Was von wrtag kommt

wrtag wird als Go-Modul eingebunden, aus dem Fork github.com/shrippen/wrtag (Branch `kontor`); jede Änderung dort ist ein eigener Branch mit Test und geht nach dem Ja des Eigentümers upstream.

| Paket | Wofür |
|---|---|
| `tags`, `tags/normtag` | Tags und Bilder lesen und schreiben (TagLib als Wasm, ohne cgo) |
| `musicbrainz` | Typen eines Releases. Die Anfragen stellt Kontor selbst: fünf Treffer, URL-Beziehungen, Diskografien, Wiederholung bei Ausfall |
| `WriteRelease`, `Differ` | Tags aus einem Release, Ähnlichkeit zweier Texte. Die Wertung „sicher“ rechnet Kontor |

Nicht benutzt: `pathformat` (siehe unten). Von `lyrics` nur die Quellen (`Source`): sie liefern
einen Text ohne Auswahl und ohne Instrumental-Kennzeichen; die Auswahl trifft Kontor (Y-01).

**`ProcessDir`, der fertige Import von wrtag, wird nicht benutzt.** Er passt nicht zu einer
Sammlung, in der nichts verloren gehen darf:

| Verhalten im Code | Folge für Kontor |
|---|---|
| Löscht im Zielordner jede Datei, die er nicht kennt (bis 3 GB) | Eigener Import; Fremdes bleibt liegen und wird gemeldet |
| Nimmt von der MusicBrainz-Suche nur den ersten Treffer | Eigene Suche mit bis zu fünf Treffern |
| Bricht ab, wenn die Titelzahl abweicht | Unvollständige Alben sind erlaubt, Fehlendes wird angezeigt |
| Ordnet Dateien und Titel nur nach Reihenfolge zu | Eigene Zuordnung nach Titel, Länge und Nummer |
| Kein Rückgängig | Protokoll jeder Änderung |
| Pfade brauchen ein MusicBrainz-Release und kennen weder `%aunique` noch die Ersetzungen von beets | Eigene Pfadberechnung aus den Tags, für `bootleg` dieselbe |

### Aufbau

Bausteine, Schichten und der Weg jeder Änderung stehen in [ARCHITECTURE.md](ARCHITECTURE.md).
In Kürze:

- **Nur ein Weg schreibt** Musikdateien (`services/change` über `files/apply`), gesperrt je
  Ordner. Import, Tags, Cover, Lyrics, Umzug und Rückgängig laufen alle darüber.
- **Aufträge liegen in `kontor.db`** und überleben einen Neustart.
- **Navidrome** scannt nach einer Änderung nur die betroffenen Ordner (`startScan` mit
  `target`). Kontor fasst dessen Datenbank nie an.
- **Einstellungen** in `/config/kontor.yaml`. Geheimnisse verschlüsselt in `kontor.db`, der
  Schlüssel als Docker-Secret, wie bei Andon. Ausnahme: Die Anmeldung bei Navidrome steht nur in
  Umgebungsvariablen, ebenso die Schlüssel von Last.fm und AcoustID (Eigentümer 22. und 23.12.2026).
- **Oberfläche:** HTML vom Server mit Kante und wenig JavaScript, wie Andon.

### Umzug von beets

1. Kontor liest alle Musikdateien ein, **ohne etwas zu schreiben**.
2. Aus der `library.db` kommt, was nur dort steht: Datum der Aufnahme, Quelle, Kennzeichen
   für instrumentale Titel.
3. Die Ordnerregeln werden so eingestellt, dass möglichst kein Album umziehen muss. Der Plan
   zeigt, welche doch.
4. Erst danach darf Kontor schreiben. Die `library.db` bleibt unverändert als Sicherung.

Alben ohne MusicBrainz-ID (170, teils aus Discogs) behalten ihre Tags. Dein
[PR #381](https://github.com/metasauce/beets-flask/pull/381) wird hier nicht mehr gebraucht;
seine Lehre, Indexe nach Aufnahmedatum und Künstler, gilt für `kontor.db` von Anfang an.

### Docker

```yaml
services:
  kontor:
    image: ghcr.io/shrippen/kontor:latest
    restart: unless-stopped
    ports: ["127.0.0.1:8337:8080"]
    environment: { TZ: Europe/Berlin, PUID: 1000, PGID: 1000 }
    volumes:
      - ./config:/config                            # kontor.yaml, kontor.db, plugins/
      - /mnt/blackmesa/Audio:/mnt/blackmesa/Audio   # Inbox und Bibliothek
    secrets: [master_key]
secrets:
  master_key: { file: ./secrets/master_key }
```

Inbox, Bibliothek und Papierkorb in **einem** Volume: Dann ist Verschieben ein Umbenennen statt
Kopieren. Kontor läuft auf dem Server, nicht über SMB.

## Plugins

Ein Plugin ist ein eigenes Programm in `/config/plugins/<name>/`, in beliebiger Sprache. Kontor
startet es und spricht JSON-Zeilen über stdin und stdout. Stürzt es ab, läuft Kontor weiter.

| Befehl | Aufgabe |
|---|---|
| `describe` | Name, Version, Fähigkeiten, Felder für die Einstellungen |
| `auth` | Anmeldung, z. B. Gerätecode anzeigen |
| `releases` | Neue Releases eines Künstlers (optional) |
| `search` | Album suchen: Künstler, Titel, Barcode, Titelzahl |
| `fetch` | In den zugewiesenen Ordner laden, Fortschritt melden |

```json
{"cmd":"fetch","id":"41","ref":"album/103805723","quality":"lossless","dir":"/staging/41"}
{"id":"41","progress":{"done":3,"total":12}}
{"id":"41","done":{"files":12,"source_url":"https://…"}}
```

Kontor sperrt Plugins mit Landlock ein, mit Grenzen ([plugins/README.md](plugins/README.md)), und
prüft Geladenes selbst (Titelzahl, Längen, Lesbarkeit). Anlass dafür:
plugin lässt nicht gefundene Titel still aus und endet trotzdem ohne Fehler
([#453](https://github.com/oskvr37/plugin/issues/453)). Erst ein vollständiges Album wandert nach
`auto`, zusammen mit der erwarteten MusicBrainz-ID.

Python kommt nur ins Spiel, wenn ein Plugin es braucht, wie plugin.

## Künstler beobachten

- **Quellen:** MusicBrainz, dazu Plugins mit `releases`. Streamingdienste führen Neues oft
  früher; solche Alben landen dann in `prepare`.
- **Aufwand:** MusicBrainz erlaubt etwa eine Anfrage pro Sekunde. 563 Künstler brauchen rund
  10 Minuten, alle 1.530 rund 26. Einmal am Tag genügt.
- **Auswahl:** Vorschlag sind Künstler mit mindestens 3 Alben und Navidrome-Favoriten. Nichts
  wird ungefragt beobachtet.
- **Profil je Künstler:** Arten, ab Datum, Qualität, und ob nur melden, nachfragen oder sofort
  holen. Standard: nachfragen.

## Phasen

| Phase | Ergebnis | Fertig, wenn |
|---|---|---|
| 0 Gerüst (gebaut) | Go-Dienst, wrtag eingebunden, Container, CI | Ein Testalbum wird eingelesen, importiert und zurückgenommen |
| 1 Sammlung lesen | Regal, Bibliothek, Albumseite, Umzug aus beets; nichts wird geschrieben | Alle 6.614 Alben sind da, Abweichungen zur `library.db` sind erklärt |
| 2 Eingang | Alle vier Ordner, Import, Verlauf, Rückgängig. Ersetzt beets-flask | Die echte Inbox läuft zwei Wochen über Kontor, kein Datenverlust |
| 3 Warteplatz | Erneut suchen, Quellen, Eintragshilfe | Ein Album aus `prepare` ist eingetragen und importiert |
| 4 Pflege | Tags, Cover, Lyrics, Ordnerregeln, Zustand | Ein Umzug auf einer Kopie der Bibliothek lässt sich vollständig zurücknehmen |
| 5 Nachschub | Beobachten, Plugins, plugin | Ein neues Release liegt ohne Handgriff in Navidrome |
| 6 Hörbücher | Bibliotheken mit Art, Audnexus, umwandeln nach m4b, Hörbuch-Eingang. Ersetzt auto-m4b | `untagged` und `To Sort` liegen als m4b in den Bibliotheken; audiobookshelf zeigt sie mit Reihe, Sprecher und Kapiteln |

„Inbox zuerst“ bleibt, aber erst nach einer lesenden Phase 1: Ohne beets braucht Kontor eine
eigene Bibliothek, bevor es Dubletten erkennen und einsortieren kann. beets-flask läuft bis zum
Ende von Phase 2 weiter, aber **nie auf denselben Ordnern**.

## Risiken

| Risiko | Umgang |
|---|---|
| Fehler beschädigen die Sammlung | Phase 1 nur lesend; Plan, Protokoll, Papierkorb; vor jedem großen Umzug ein Snapshot des Dateisystems |
| Navidrome verliert nach einem Umzug Wiedergabezahlen oder Favoriten | Vor Phase 4 an einer Testinstanz prüfen |
| wrtag ändert seine Pakete (Version 0.x) | Version fest; nur `wrkit`, `files` und `drivers` kennen wrtag; Tests vor jedem Update |
| Andere Tags als bei beets | Vergleich je Feld in Phase 1; nichts wird umgeschrieben, nur weil es anders heißt |
| plugin bricht, wenn Tidal etwas ändert | Eigener Prozess, eigene Version, weitere Quellen möglich |
| Nutzungsbedingungen und Urheberrecht: Laden aus einem Streaming-Abo kann gegen den Vertrag verstoßen, das Umgehen von Kopierschutz gegen § 95a UrhG | Image ohne Download-Plugin. Vor einer Veröffentlichung klären |
| Umfang wächst wie bei SoulSync | Kein Player, keine Videos, keine Playlists. Hörbücher (Phase 6) nutzen denselben Weg wie Musik: Scan, Plan, Änderung, Wartung; neu sind nur die Art der Bibliothek, Audnexus und der Schritt „umwandeln“ |
