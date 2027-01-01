# Plugin-Protokoll, Version 1

Ein Plugin ist ein Programm in beliebiger Sprache in `/config/plugins/<name>/`.

Kontor sperrt jedes Plugin mit Landlock (Linux ab 6.2) ein, seine Kindprozesse mit:

| Ein Plugin darf | |
|---|---|
| lesen und ausführen | den eigenen Ordner, `/usr`, `/bin`, `/sbin`, `/etc`, `/lib`, `/lib32`, `/lib64`, `/libx32` |
| schreiben | `data/` darin, bei `fetch` den Ordner `dir`; `/dev/null`, `/dev/zero`, `/dev/urandom`, `/dev/random` |
| ins Netz | alles |

Alles andere ist zu: Umgebung und Speicher von Kontor, `kontor.db`, `kontor.yaml`, Musik,
Papierkorb, andere Plugins, `/proc`, `/tmp`. Signale an Kontor sind erst ab Linux 6.12 gesperrt.

**Grenzen.** Vertrauen braucht ein Plugin weiterhin:

- Es kann Kontor stören oder beenden (Priorität, `prlimit`), aber nicht lesen.
- Bei bekannten Pfaden sieht es Größe und Zeiten und ändert Rechte, Zeiten, Attribute.
- `inotify` verrät ihm Namen neuer Dateien auch in gesperrten Ordnern.
- Zurückgehaltene Downloads kann es per Hardlink aus `dir` nachträglich ändern.
- Kontor beendet nur seine Prozessgruppe: Ein Kind mit eigener Sitzung (`setsid`) läuft weiter, ebenso
  gesperrt, mit Netz.
- Unix-Sockets mit Pfad erreicht es, etwa die anderer Dienste.
- Das Netz ist offen, auch zu `localhost` und ins Heimnetz.
- Sitzung und Einstellungen aus der Anfrage kennt es.

**Ohne Schutz.** Ohne Landlock im Kernel, oder wenn Konfiguration, Musik oder Papierkorb in einem
Systemordner oben liegen, kommt ein Plugin an Dinge, die sonst zu sind. Mit Landlock vor Linux 6.2
ist es gesperrt, aber mit Lücken: Es kann Dateien leeren. Kontor sagt all das beim Start im Log und
auf der Seite der Plugins.

Ein Plugin läuft schon beim Einlesen (`describe`, beim Start von `kontor serve`), auch ohne
eingeschaltet oder angemeldet zu sein. Nur Plugins installieren, deren Autor du traust.

## Programme eines Plugins

Programme und Interpreter müssen im Plugin-Ordner oder in den Systemordnern liegen, auch das Ziel
eines Links. Ein `venv` also mit dem Python des Systems anlegen (`python3 -m venv venv` im
Plugin-Ordner) oder das Python selbst in den Plugin-Ordner legen. Eines aus `~/.local`, pyenv oder
`/opt` startet nicht. Temporäres gehört nach `TMPDIR`; der Plugin-Ordner ist außer `data/` nur
lesbar.

## Paket für ein Release

Unter „Einstellungen“, „Plugins“ holt Kontor Plugins aus den Releases eines Git-Repos (Gitea,
Forgejo, GitHub, GitLab). Am Release hängen zwei Dateien:

| Datei | Inhalt |
|---|---|
| `<name>_<version>_linux_<amd64\|arm64>.tar.gz` | der Plugin-Ordner, ohne Ordner davor: `plugin.yaml`, Programm und alles, was es braucht |
| dieselbe mit `.sha256` am Ende | was `sha256sum <datei>` schreibt |

- `<name>` besteht aus `a-z`, `0-9` und `-`. `describe` nennt genau diesen Namen und diese Version.
- Im Archiv sind nur Dateien, Ordner und relative Links, die darin bleiben; kein `data/`. Gepackt
  höchstens 500 MB, entpackt 2 GB, 50.000 Dateien und Ordner, 64 Ordner tief.
- `plugin.yaml` hat höchstens 64 KiB (auch bei einem Plugin, das du von Hand hinlegst). `plugins/<name>`
  ist ein Ordner, kein Link.
- Kontors Image ist Alpine (musl) ohne Python. Das Paket muss an jedem Ort laufen.
- Je Plugin zählt das neueste Release mit einem Paket für den Rechner. Entwürfe und Vorabversionen
  zählen nicht.

Kontor vergleicht die Prüfsumme, packt neben dem alten aus, lässt `describe` eingesperrt antworten und
tauscht erst dann. `data/` zieht mit um. Die Fassung davor bleibt in `plugins/.old/`.

Die Prüfsumme liegt auf demselben Server wie das Paket: Sie zeigt Übertragungsfehler, keinen
Einbruch dort.

## plugin.yaml

```yaml
command: [./run, --quiet]
```

Programm und Argumente. Ein relatives Programm liegt im Plugin-Ordner und darf ihn nicht
verlassen; sonst absoluter Pfad. `PATH` wird für `command` nicht durchsucht.

## Ablauf

Je Anfrage ein Prozess. Kontor schreibt eine JSON-Zeile auf stdin und schließt es. Das Plugin
antwortet mit JSON-Zeilen auf stdout und beendet sich.

- Jede Zeile trägt die `id` der Anfrage. Andere ids, unbekannte Felder und unlesbare Zeilen werden
  überlesen.
- Ein Feld mit `null` gilt als nicht vorhanden.
- Die letzte Zeile ist `done` oder `error`. Ein Ende ohne sie ist ein Fehler, auch mit Exit 0.
- Eine Zeile hat höchstens 1 MB.
- stderr ist frei; Kontor nennt bei Fehlern die letzten 4 KB.
- Hat die Adresse, die der Nutzer nannte, einen möglichen Schlüssel (alles nach `#`, nach `?` alles
  außer Nummern), zeigt und protokolliert Kontor bei diesem Download weder `error` noch stderr. Zum
  Suchen des Fehlers eine Adresse ohne Schlüssel holen oder das Plugin von Hand starten, mit der
  Anfragezeile auf stdin.

```json
{"id":"7","error":"nicht angemeldet"}
```

`session` und `settings` stehen nur in der Anfragezeile, nie in Argumenten
oder Umgebung. Sie fehlen, wenn sie leer sind. In Fehlern zeigt
Kontor dafür `***`, außer bei Feldern, die `describe` mit `"secret":false` nennt.

## Umgebung

- Umgebungsvariablen nur `PATH`, `HOME` und `TMPDIR` (beide `<plugin>/data`) und `LANG`.
- `data/` ist ein Ordner, kein Link.
- Arbeitsordner ist der Plugin-Ordner.
- Eigene Prozessgruppe. Bei Abbruch `SIGTERM` an die Gruppe, nach 4 s `SIGKILL`. Nach `done`
  bleiben 4 s zum Beenden. Was danach noch in der Gruppe läuft, wird beendet.

| Befehl | Zeitlimit |
|---|---|
| `describe` | 10 s |
| `search`, `releases` | 60 s |
| `auth` | 10 min |
| `fetch` | 5 min ohne neue Zeile |

## Befehle

### describe

Name, Version, Protokoll, Fähigkeiten (`auth`, `releases`, `search`, `fetch`), Felder für die
Einstellungen. Eine andere Protokollversion lehnt Kontor ab.

```json
{"cmd":"describe","id":"1"}
{"id":"1","done":{"name":"example","version":"1.0","protocol":1,"capabilities":["auth","search","fetch"],"fields":[{"key":"client_id","label":"Client-ID","secret":false}]}}
```

### auth

`prompt`-Zeilen zeigt Kontor an. `session` ist für Kontor undurchsichtiger Text und geht in jede
spätere Anfrage mit.

```json
{"cmd":"auth","id":"2","settings":{"client_id":"…"}}
{"id":"2","prompt":{"url":"https://link.example.org","code":"ABCD-EFGH"}}
{"id":"2","done":{"session":"…"}}
```

### releases

Neue Releases eines Künstlers. Höchstens 1000 Treffer.

```json
{"cmd":"releases","id":"3","session":"…","artist":"Kraftwerk"}
{"id":"3","done":{"releases":[{"ref":"album/103805723","title":"Autobahn","artist":"Kraftwerk","date":"1974-11-01","tracks":5,"quality":"lossless","url":"https://example.org/album/103805723","barcode":"5099996601723"}]}}
```

### search

Album suchen; leere Angaben fehlen. Hat der Nutzer eine Adresse genannt, kommt statt allem anderen
`url`; der erste Treffer zählt. Kontor fragt damit jedes Plugin: Eine Adresse eines anderen Dienstes
muss es mit `error` ablehnen. Höchstens 1000 Treffer, Form wie bei `releases`.

```json
{"cmd":"search","id":"4","session":"…","artist":"Kraftwerk","title":"Autobahn","barcode":"5099996601723","tracks":5}
{"id":"4","done":{"releases":[]}}
{"cmd":"search","id":"6","url":"https://example.org/album/103805723"}
```

`quality` ist `lossy`, `lossless` oder `hires`; anderes gilt als unbekannt.

### fetch

In `dir` laden. `ref` stammt aus `releases` oder `search`. `files` ist die Zahl der geladenen
Audiodateien; sie zählt, wenn kein Treffer die Titelzahl nennt. `dir` darf nur gewöhnliche Dateien
und Ordner enthalten.

```json
{"cmd":"fetch","id":"5","session":"…","ref":"album/103805723","quality":"lossless","dir":"/staging/5"}
{"id":"5","progress":{"done":3,"total":5}}
{"id":"5","done":{"files":5,"source_url":"https://example.org/album/103805723"}}
```
