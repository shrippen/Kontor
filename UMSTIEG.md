# Umstieg von beets

Kontor liest die Sammlung aus den Musikdateien. Aus beets' `library.db` übernimmt es nur, was dort allein steht: Aufnahmedatum, Quelle und das Kennzeichen „instrumental“. Es öffnet sie nur zum Lesen.

Bis Schritt 6 gilt `read_only: true` (Voreinstellung): Kontor ändert keine Musikdatei. beets kann so lange weiterlaufen.

## 1. Sichern

- `library.db` und `config.yaml` von beets kopieren.
- Eine Sicherung der Musik haben. Navidromes Datenbank auch, bevor Alben umziehen: Mit neuen Ordnern kann Navidrome Wertungen und Playlisten verlieren.

## 2. `kontor.yaml` schreiben

Vorlage ist [kontor.example.yaml](kontor.example.yaml). Was in beets wohin gehört:

| beets | Kontor |
|---|---|
| `directory` | `library` |
| `paths: default` | letzte Regel in `paths: rules`, ohne `when` |
| `paths: comp` | Regel mit `when: { comp: "1" }` |
| `paths: albumtype:soundtrack` | Regel mit `when: { albumtypes: soundtrack }` |
| `replace` | `paths: replace`, gleiche Reihenfolge |
| `max_filename_length` | `paths: max_name` (in Bytes, mit Endung; höchstens 240) |
| `import: copy`/`move` | entfällt: Kontor kopiert und legt die Originale in den Papierkorb |

- Die erste passende Regel gilt, von oben nach unten.
- Es gibt die Felder und Funktionen, die in der Vorlage stehen. Eigene Felder (`item_fields`, `album_fields`, `inline`) gibt es nicht.
- `$albumtype` und `when` sehen in die Tags der Dateien, nicht in die `library.db`.

## 3. Einlesen

`docker-compose.yml` anpassen (README, „Installation“), Server starten und Passwort setzen. Kontor liest dann selbst ein; warten, bis unter „Musik“ alle Alben stehen:

    docker compose up -d
    docker compose exec kontor kontor password

## 4. `library.db` übernehmen

beets vorher beenden, dann eine Kopie ins Konfigurationsverzeichnis legen:

    cp library.db config/
    docker compose exec kontor kontor beets /config/library.db

Kontor nennt danach je Zeile eine Abweichung: Art, Ordner, Wert in beets, Wert in Kontor.

| Art | Bedeutung |
|---|---|
| `only in beets` | beets kennt den Ordner, auf der Platte liegt dort kein Album |
| `only on disk` | Kontor hat das Album, beets nicht. Einzelne Titel ohne Album (Singletons) stehen auch hier |
| `outside the library` | liegt außerhalb von `library` |
| `several albums in beets` | zwei Alben von beets in einem Ordner; übernommen wird das erste |
| `folder` | andere Schreibweise des Ordners; es gilt die der Platte |
| `tracks`, `artist`, `title`, `year`, `release` | Tags und `library.db` sind verschieden. Es gelten die Tags. Stehen die richtigen Werte nur in beets, dort zuerst `beet write` |

Der Befehl darf mehrmals laufen. Er überschreibt dabei Aufnahmedatum und Quelle; ein in Kontor aufgehobenes „instrumental“ kommt zurück. Also vor der Arbeit in Kontor ausführen.

Meldet er `beets keeps only absolute paths`, ist beets älter als 2.10. Dann beets aktualisieren und einmal `beet stats` aufrufen (stellt die Pfade in der `library.db` um), danach neu kopieren.

## 5. Pfadregeln prüfen

„Wartung → Pfadregeln“ zeigt an Beispielen, wohin Alben kämen, und „Wartung“ nennt je Album, wo der Ordner abweicht. Regeln dort ändern und „Ausprobieren“, bis möglichst wenige umziehen müssten. Gespeicherte Regeln gelten erst nach `docker compose restart kontor`. Eine geänderte Regel verschiebt nichts.

## 6. Schreiben erlauben

1. beets und beets-flask beenden. Zwei Programme sollen nicht in dieselbe Sammlung schreiben.
2. `read_only: false` in `kontor.yaml`, dann `docker compose restart kontor`.
3. Mit einem Album im Eingang unter `preview` anfangen: Vorschau ansehen, einlagern, „Rückgängig“ ausprobieren.
4. Vor einem Umzug vieler Alben „Erst an 5 Alben“ nehmen und in Navidrome nachsehen.

Die `library.db` bleibt, wie sie war. Ab jetzt weicht sie von der Sammlung ab.

## Was nicht mitkommt

Eigene Felder und Attribute, Hörzahlen und Bewertungen von Plugins, intelligente Playlisten, Singletons als eigene Art. Was davon in den Tags steht, bleibt in den Dateien.
