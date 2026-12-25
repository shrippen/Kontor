# Plugin-Protokoll, Version 1

Ein Plugin ist ein Programm in beliebiger Sprache in `/config/plugins/<name>/`.

**Ein Plugin darf alles, was Kontor darf:** Zugangsdaten aus Umgebungsvariablen und Datenbank
lesen, Musikdateien ändern. Es läuft schon beim Einlesen (`describe`, beim Start von
`kontor serve`), auch ohne eingeschaltet oder angemeldet zu sein. Nur Plugins installieren, deren
Autor du traust.

Kontor prüft Geladenes und die Antworten, sperrt das Plugin aber nicht ein.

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

- Umgebungsvariablen nur `PATH`, `HOME` (`<plugin>/data`, für eigene Dateien) und `LANG`.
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
{"id":"1","done":{"name":"plugin","version":"1.0","protocol":1,"capabilities":["auth","search","fetch"],"fields":[{"key":"client_id","label":"Client-ID","secret":false}]}}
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
