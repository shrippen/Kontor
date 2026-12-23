# Kontor

Verwaltet eine Musiksammlung im Ganzen: neue Musik annehmen und taggen, fehlende Releases
holen, Tags, Cover, Lyrics und Ordner pflegen. Ein Container, gedacht neben Navidrome. Go, auf
Grundlage von [wrtag](https://github.com/sentriz/wrtag).

Stand: Phase 0, 20.12.2026. Vorerst privat, Lizenz GPL-3.0.

| Datei | Inhalt |
|---|---|
| [KONZEPT.md](KONZEPT.md) | Warum, Abläufe, Technik, Plugins, Phasen, Risiken |
| [LASTENHEFT.md](LASTENHEFT.md) | Anforderungen mit Nummer und Priorität, Entscheidungen |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Bausteine, Schichten, wohin Neues gehört (Englisch) |
| [DESIGN.md](DESIGN.md) | Ansichten und Bedienung |
| [skizzen/index.html](skizzen/index.html) | Klickbare Skizze (im Browser öffnen, Daten erfunden) |

## Ausprobieren

`kontor serve` zeigt die Sammlung im Browser (Regal, Bibliothek, Albumseite, Eingang, Wartung, Verlauf; je Hörbuch-Bibliothek aus `libraries` ein Regal mit Buchseiten; Hörbücher aus `auto/<Ordner der Bibliothek>` fügt der Eingang zu einer m4b zusammen und lagert sie auf Knopfdruck ein), sonst arbeitet Kontor auf der Kommandozeile. Einstellungen: `kontor.example.yaml`
als `config/kontor.yaml`. Dort stehen auch die Regeln für Ordner, Dateinamen und Tags. Solange `read_only: true` gilt, ändert Kontor keine Musikdatei. Lautheit und Tempo beim Import sowie Kapitel und Zusammenfügen der Hörbücher brauchen `ffmpeg`, die Tonart dazu `keyfinder-cli` (beide im Container dabei). Liegt der Papierkorb auf einem anderen Dateisystem als Eingang oder Bibliothek, braucht Kontor `rsync` (auch dabei).

Die Seite „Verlauf“ listet alle Änderungen, die neueste zuerst. „Rückgängig“ und bei festgefahrenen Änderungen „Zustand davor herstellen“ tun nach einer Bestätigung, was `kontor undo` und `kontor retry` tun.

| Befehl | Aufgabe |
|---|---|
| `kontor preview [--replace\|--join] <Ordner> [Release-ID oder -Adresse]` | Import planen, mit MusicBrainz oder den eigenen Tags; `--replace` legt das Album, das die Seite „Eingang“ als vorhanden nennt (am Zielordner oder an derselben Veröffentlichung), im selben Schritt in den Papierkorb (der Ordner muss vorher vom laufenden Server gesucht sein; ohne Release gilt der der Seite, ein anderer wird abgelehnt); `--join` kopiert stattdessen nur die Titel, die diesem Album fehlen, in dessen Ordner |
| `kontor apply <Nr>` | Plan ausführen; ein Import legt danach die unveränderten Originale aus dem Eingang in den Papierkorb, was er nicht mitnimmt, bleibt |
| `kontor undo <Nr>` | Zurücknehmen; geht nicht, wenn eine Datei seitdem geändert wurde |
| `kontor retry <Nr>` | Festgefahrene Änderung weiter zurücknehmen, nachdem das Hindernis weg ist |
| `kontor changes` | Verlauf |
| `kontor adopt [Name]` | Diese Bibliothek gilt (mit Name eine aus `libraries` in `kontor.yaml`, sonst die Musik): einmal bei einer leeren, bei einer mit Name immer einmal, auch nach dem Umbenennen, oder wenn ihre Datei `.kontor-library` fehlt; ein leerer Ordner bekommt keinen Namen, der noch zu einem anderen Ordner gehört (er könnte ein leerer Einhängepunkt sein); schreibt diese Datei in die Bibliothek, darum nur mit `read_only: false` |
| `kontor scan` | Neues und Geändertes in der Bibliothek einlesen, danach in jeder aus `libraries`; `kontor serve` tut das selbst beim Start und alle `scan_every` (Voreinstellung 6h). Solange der Scan der Musik läuft, warten `apply`, `undo`, `retry` und `adopt` und sagen das; bei den Hörbüchern nur, solange Kontor deren Ordner auflistet |
| `kontor beets <library.db>` | Aufnahmedatum, Quelle und Instrumental-Kennzeichen aus beets übernehmen, Abweichungen zeigen |
| `kontor password` | Passwort für die Seiten setzen (zweimal, nicht angezeigt; meldet alle ab); im Container `docker exec -it <Name> kontor password` |

**Navidrome:** Mit der Adresse unter `navidrome:` in `kontor.yaml` lässt Kontor nach Import, Ersetzen und Rückgängig die betroffenen Ordner einlesen (nicht bei `read_only`) und liest stündlich, welche Künstler dieser Benutzer als Favorit markiert hat (auch bei `read_only`; Vorschläge auf „Künstler“). Die Anmeldung eines Navidrome-Administrators steht nur in Umgebungsvariablen:

| Variable | Inhalt |
|---|---|
| `KONTOR_NAVIDROME_USER` | Benutzer |
| `KONTOR_NAVIDROME_PASSWORD` | Passwort |

**Künstler:** Auf „Künstler“ beobachtest du Künstler, Labels und Reihen (Vorschläge: die Favoriten des Benutzers `KONTOR_NAVIDROME_USER` in Navidrome und Albumkünstler mit mindestens 3 Alben, oder eine Suche bei MusicBrainz). Kontor fragt ihre Veröffentlichungen einmal am Tag und zeigt, was neu oder angekündigt ist und in der Bibliothek fehlt; je Künstler wählst du Arten, ab wann, und ob Kontor Neues nur meldet oder über ein Plugin sofort holt, samt Qualität. „Holen“ steht auch an jeder fehlenden Veröffentlichung. Das geht auch bei `read_only`. Sollen Meldungen hinausgehen (neue Veröffentlichungen, Treffer für Alben in `prepare`), steht die Adresse einer Apprise-API (`…/notify/<Schlüssel>`) oder eines Webhooks in `KONTOR_NOTIFY_URL`; sie ist ein Geheimnis und steht in keiner Datei. Ohne sie bleibt nur die Seite.

**Nachschub:** Plugins liegen je in einem Ordner unter `plugins/` im Konfigurationsordner ([plugins/README.md](plugins/README.md)); die Seite „Nachschub“ holt damit Alben. Geladenes prüft Kontor selbst (in `staging/`) und übergibt es an `auto` im Eingang; bei `read_only` wird nichts geholt. Anmeldungen und Einstellungen der Plugins stehen verschlüsselt in `kontor.db`, der Schlüssel nur in der Umgebung:

| Variable | Inhalt |
|---|---|
| `KONTOR_SECRET_KEY` | Schlüssel für Geheimnisse: `openssl rand -base64 32`. Ohne ihn gehen nur Plugins ohne Anmeldung und Einstellungen |

**Genres:** Mit einem API-Schlüssel von Last.fm in der Umgebungsvariable `KONTOR_LASTFM_KEY` bekommen Titel ohne Genre beim Import welche (`genres:`); ohne Schlüssel keine.

**Fingerabdruck:** Mit zwei Schlüsseln von [AcoustID](https://acoustid.org), dem einer Anwendung in `KONTOR_ACOUSTID_KEY` und dem deines Kontos in `KONTOR_ACOUSTID_USER_KEY` (ab 1. Januar 2027 verlangt), sucht Kontor Alben, deren Tags zu keinem sicheren Treffer führen, über den Klang der Dateien (`fingerprint:`, Programm `fpcalc`; nicht in `bootleg`, höchstens 40 Dateien). Dabei gehen Fingerabdruck und Länge jeder Datei an AcoustID. Die Seite „Eingang“ nennt solche Funde; ohne Albumname und Künstler in den Tags lagert Kontor sie nie von selbst ein.

**Eintragen bei MusicBrainz:** Discogs als Quelle braucht deinen Zugangsschlüssel (Discogs, Einstellungen, Entwickler) in `KONTOR_DISCOGS_TOKEN`. VGMdb liest dein Browser mit einem Lesezeichen; Kontor zeigt unter „Eintragen …“, wie du es einrichtest.

Die Seiten antworten erst nach der Anmeldung. Nach fünf falschen Passwörtern in einer Viertelstunde lehnt Kontor jede Anmeldung ab, solange weiter falsch geraten wird; wer angemeldet ist, bleibt es. Ein Neustart von `kontor serve` hebt die Sperre auf.

Solange `kontor serve` läuft, legt Kontor einmal am Tag eine Kopie von `kontor.db` in `backups/` neben die Datei und behält die letzten sieben. Die Kopien liegen auf derselben Platte; außer Haus sichert sie die eigene Sicherung des Servers.

Entwickeln: `make check`, `make build`. Die Oberfläche kommt aus [Kante](https://git.arianw.de/shrippen/Kante); `tools/sync-kante.sh <Kante/docs/v1>` holt einen neuen Stand ins Programm.

Lizenz: GPL-3.0, wie [wrtag](https://github.com/sentriz/wrtag), auf dem Kontor aufbaut.
