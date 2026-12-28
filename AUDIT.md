# Code-Audit Kontor, 28.12.2026, Stand 22b487aa

## Urteil
Kontor ist wartbar, obwohl sich die Zahl der Quelldateien seit dem letzten Audit wieder fast verdoppelt hat. Die Schichten halten, Musik ändert weiterhin nur ein einziger Weg, und die Suche nach Code, den niemand aufruft, fand nichts. Schlechter geworden ist dreierlei: Der Baustein für die Musikbibliothek ist sehr groß, viele kleine Abläufe wurden zwei- bis achtmal gebaut und verhalten sich teils schon verschieden, und die drei Funde, die beim letzten Mal liegen blieben, sind offen; zwei davon sind gewachsen.

## Kennzahlen
| | letztes Audit | jetzt |
|---|---|---|
| Quelldateien | 686 | 1279 |
| Einträge in der Bestandsliste | 0 | 0 |
| größte Datei (Zeilen) | 793 (ein Test; größte Programmdatei 773) | 800 (der Zusammenbau des Programms, genau an der Grenze; größter Test 796) |
| längste Funktion (Zeilen) | 79 (Tastenkürzel der Seiten; in Go 78, längster Test 75) | 80 (Tastenkürzel und in Go der Zusammenbau, beide genau an der Grenze; längster Test 75) |

Gezählt wie im letzten Audit: Programm, Tests und Werkzeuge, ohne Entwürfe (`skizzen`) und ohne die Kopie von Kante. Drei Prüfer haben je einen Bereich gelesen, manches nur in Stichproben. Die Tests liefen dabei nicht; sie waren für diesen Stand in der CI grün.

## Funde
Auswahl (Eigentümer, 28.12.2026): alle zehn vor 0.1.0. Plan und Stand: Issue #335.

### 1. Was eine versteckte Datei ist, entscheidet jede Stelle selbst, und nicht gleich.
macOS legt neben jede Datei eine zweite, deren Name mit „._“ beginnt und die keinen Ton enthält. Manche Stellen überspringen nur diese, andere alles, was mit einem Punkt beginnt. Ein Lied wie „...One.flac“ ist aber Musik. Hochladen und Einlesen achten darauf. Im Eingang lässt es sich dagegen nicht anhören, und kommt eines nach dem letzten Einlesen dazu, bemerkt der Umzug des Albums es nicht. Vorschlag: eine gemeinsame Regel, die alle benutzen; für die zwei Fehler zuerst je ein Test. Aufwand klein, Risiko gering. Beleg: `internal/files/scan/heard.go:31`, `internal/services/library/move.go:465`; richtig `internal/services/inbox/upload.go:235-256`, `internal/services/fetch/deliver.go:90`, `internal/services/books/scan.go:263`, `internal/services/bookcare/move.go:255`, `internal/services/bookcare/apart.go:251`.

### 2. Das Blättern in langen Listen ist mindestens achtmal gebaut und verhält sich verschieden.
Es gibt eine gemeinsame Funktion dafür, mehrere Seiten rechnen trotzdem selbst oder schneiden die Liste selbst zu. In der Wartung gibt es deshalb bei den meisten Befunden nur „weiter“ und kein „zurück“. Wer dort oder bei der Lautheit eine Adresse öffnet, deren Liste inzwischen kürzer ist, bekommt eine leere Liste statt der letzten Seite. Vorschlag: alle Seiten auf eine Funktion stellen, danach das „zurück“ ergänzen. Aufwand klein bis mittel, Risiko gering (für „hinter dem Ende“ fehlen Tests). Beleg: gemeinsam `internal/web/pages.go:252-268`, `internal/web/carepages.go:43-54`; selbst gerechnet `internal/web/upkeep.go:304-312`, `internal/web/loud.go:65-74`, `internal/web/doubles.go:38-51`, `internal/web/artists.go:128-136`; selbst zugeschnitten `internal/web/many.go:176-178`, `internal/web/lyricsmany.go:61-63`, `internal/web/spellings.go:63-67`; Links doppelt `internal/web/history.go:73-82`, `internal/web/trash.go:82-91`; nur „weiter“ `internal/web/templates/wartung.html:82`.

### 3. Der Papierkorb wird zweimal gezählt, nach verschiedenen Regeln.
Die Seite „Gesundheit“ zählt einmal am Tag, die Seite des Papierkorbs zählt selbst. Darf Kontor einen Unterordner nicht lesen, überspringt der Papierkorb ihn und nennt ihn; die Gesundheit bricht ab und hat für den Tag keine Zahl. Zwei Seiten können verschiedene Größen für denselben Ordner zeigen. Vorschlag: Die Gesundheit benutzt das Zählen des Papierkorbs. Aufwand klein, Risiko gering. Beleg: `internal/services/health/measure.go:123-153`, `internal/files/size.go:11-37`, `internal/services/change/trash.go:38-107`, `internal/services/history/trash.go:428-430`.

### 4. ARCHITECTURE.md verspricht an sieben Stellen mehr, als der Code hält.
Die Datei sagt jeder Sitzung, worauf sie sich verlassen darf. Wer etwa liest, dass jeder Lauf seine Ordner sperrt, baut auf einen Schutz, den es so nicht gibt: Es läuft immer nur eine Änderung zur selben Zeit, unter einer gemeinsamen Sperre. Weiter unten sagt die Datei das selbst. Ungenau sind auch die Sätze, wer den Schreiber benutzt, wer verschlüsselt, was der Programmstart direkt aufruft, was ein Plugin schreiben kann (die Grenze gilt nur mit Landlock, einer Sperre im Linux-Kern) was der Baustein für Aufträge leistet und wo er sie aufbewahrt. Vorschlag: die Sätze berichtigen; das ändert den Soll-Aufbau und braucht das Ja des Eigentümers. Aufwand klein, Risiko keins. Beleg: `ARCHITECTURE.md:20`, `:32`, `:59-95`, `:130-131`, `:188`; `internal/arch/layers_test.go:171`, `cmd/kontor/wire.go:38`, `cmd/kontor/diagnosis.go:113`, `internal/services/change/change.go:352-373`, `internal/drivers/plugin/sandbox.go:60-63`.

### 5. Welches Tag „nur für Programme“ ist, entscheiden zwei Seiten verschieden.
Der Verlauf und der Abschnitt „Herkunft“ der Albumseite klappen technische Tags weg, jede nach eigener Regel. Barcode, Lautheit und Sortiernamen gelten nur im Verlauf als technisch. Vorschlag: die Regel des Verlaufs für beide. Aufwand klein, Risiko gering. Beleg: `internal/web/digest.go:152-165`, `internal/web/origin.go:57-62`.

### 6. Der Zusammenbau des Programms und zwei weitere Dateien stehen an der Größengrenze.
Der Zusammenbau hat 800 von 800 erlaubten Zeilen, seine Hauptfunktion 80 von 80. Der nächste neue Dienst zwingt mitten in anderer Arbeit zum Umbau. Fünfzehn Warteschlangen werden je von Hand angelegt, aufgezählt und gestartet; kein Test prüft für alle, dass sie gestartet werden. In den Dateien für das Ändern von Musik (767 Zeilen) und das Einlesen (725) gibt es fertige Trennstellen: die Prüfungen vor dem Anwenden und den Vergleich mit beets. Vorschlag: eine Tabelle der Warteschlangen, die Werte für die Seiten als ein Bündel, die drei Dateien teilen. Aufwand mittel (drei PRs), Risiko gering bis mittel (vorher ein Test, dass jede Warteschlange bedient wird). Beleg: `cmd/kontor/wire.go:122-256`, `cmd/kontor/jobs.go:18-56`, `cmd/kontor/jobs.go:280-308`, `cmd/kontor/main.go:100-107`, `internal/web/web.go:71-73`, `internal/services/change/change.go:501-676`, `internal/services/library/library.go:485-697`.

### 7. Mehrere kleine Abläufe stehen zwei- bis dreimal da.
Jeder ist klein, aber jeder ist die Vorlage, aus der der nächste kopiert wird. Wer eine Regel ändert, trifft nur eine Stelle. Vorschlag: je Punkt ein kleiner PR; zuerst der erste, weil sich die Fassungen dort schon verschieden verhalten. Aufwand je klein (die Regelseiten mittel), Risiko gering (überall Tests).

- **Antworten fremder Dienste merken:** Ist eine gemerkte Antwort nicht lesbar, fragen Import und Liedtexte neu, die Bildersuche bricht ab. `internal/services/prepare/answers.go:72-122`, `internal/services/library/pictures_look.go:317-344`, `internal/drivers/lyrics/lyrics.go:165-185`
- **Drei Regelseiten** (Pfade, Tags, Künstlernamen): Zeigen, Ausprobieren, Speichern je dreimal, in der Seite, im Dienst und in den Einstellungen. `internal/web/rules.go:73-127`, `internal/web/tagrules.go:42-107`, `internal/web/artistrules.go:46-96`, `internal/services/library/trial.go:67-95`, `internal/services/library/tagrules.go:44-77`, `internal/services/library/artistrules.go:30-63`, `internal/settings/save.go:51-133`
- **Einmal ausrechnen und behalten:** `internal/services/library/once.go:13-72`, `internal/services/library/example.go:50-135`
- **Suche im Eingang, erste und erneute:** `internal/services/inbox/watch.go:295-325`, `internal/services/inbox/waiting.go:113-143`
- **Ähnliche Künstler und ihre Alben abfragen:** `internal/services/discover/discover.go:199-293`
- **Eine Änderung eines Laufs zurücknehmen:** `internal/services/library/many_run.go:277-286`, `internal/services/bookcare/back.go:101-124`, `internal/services/bookcare/originals_run.go:232-251`
- **Fremde Programme aufrufen:** `internal/drivers/ffmpeg/ffmpeg.go:62-112`, `internal/drivers/fpcalc/fpcalc.go:45-157`, `internal/drivers/keyfinder/keyfinder.go:49-96`, `internal/drivers/rsync/rsync.go:33-39`
- **Fortschritt, abgelehnte Aufträge, Rückfrage „Durchgang zurücknehmen?“:** `internal/web/bookfix.go:264-329`, `internal/web/originalsrun.go:107-165`, `internal/web/many.go:216-283`, `internal/web/bookback.go:30-90`

### 8. Zwei alte Wiederholungen wachsen weiter: Listen aus der Datenbank und Anfragen an fremde Dienste.
Das Lesen einer Liste ist jetzt 119-mal ausgeschrieben, beim letzten Audit waren es 64. Vergisst eine neue Abfrage die letzte Fehlerprüfung, liefert sie unbemerkt eine halbe Liste; heute fehlt sie nirgends. Die Anfrage an fremde Dienste steht siebenmal da, vorher fünfmal. Vier davon schneiden eine zu große Antwort still ab und melden sie als unlesbar. Vorschlag: je ein gemeinsamer Baustein, den Neues sofort benutzt; das Alte zieht in einigen PRs nach. Aufwand mittel, Risiko gering (beides hat Tests). Beleg: `internal/repos/leftovers.go:65-82`, `internal/repos/wanted.go:62-78`, `internal/repos/discover.go:155-172`; `internal/drivers/deezer/deezer.go:116-152`, `internal/drivers/discogs/discogs.go:90-118`, `internal/drivers/audnexus/audnexus.go:104-144`, `internal/drivers/audible/audible.go:114-141`, `internal/drivers/lastfm/lastfm.go:103-146`, `internal/drivers/acoustid/acoustid.go:118-153`, `internal/drivers/listenbrainz/listenbrainz.go:69-98`.

### 9. Ob die Bibliothek gerade beschreibbar ist, merken sich Musik und Hörbücher getrennt.
Das war Fund 9 des letzten Audits. Scheitert ein Import von Musik an der Bibliothek, zeigt die Seite es sofort. Bricht ein Aufräumlauf im Regal deshalb ab, steht der Grund nur beim Lauf; die gemerkte Antwort bleibt die alte. Vorschlag: Merken und Neufragen in den Baustein für Änderungen ziehen. Aufwand mittel, Risiko gering. Beleg: `internal/services/inbox/turn.go:49-128`, `internal/services/inbox/auto.go:275-281`, `internal/services/books/stage.go:13-80`, `internal/services/books/originals_retire.go:301`, `internal/services/bookcare/fix.go:348-379`.

### 10. Zwei Bausteine haben zu viele Aufgaben, und die Seiten entscheiden zweimal zu viel.
Der Baustein für die Musikbibliothek ist von 13 Dateien mit rund 2.200 Zeilen auf 50 mit rund 10.600 gewachsen: Einlesen, Anzeigen, Bilder, Klangprüfung und alle Läufe über viele Alben hängen an einem Objekt. Bei den Hörbüchern ist die Verwaltung der Originale (rund 2.600 Zeilen) eine eigene Aufgabe im selben Baustein. Außerdem steht in der Weboberfläche, wie ein Lauf über Liedtexte nach einem Neustart weitergeht und ob die Sammlung „in Ordnung“ ist; der Bericht kann das nicht fragen. Vorschlag: die Läufe über viele Alben herauslösen wie das Aufräumen im Regal, später die Originale; die beiden Entscheidungen in ihre Dienste ziehen. Das ändert den Soll-Aufbau und braucht das Ja des Eigentümers. Aufwand groß (mehrere PRs), Risiko mittel (viele Tests, die teils mit umziehen). Beleg: `internal/services/library/library.go:44-67`, `many*.go`, `move*.go`, `twice*.go`, `loud*.go` in `internal/services/library/`; `internal/services/books/originals*.go`; `internal/web/lyricsmany.go:103-152`, `internal/web/upkeep.go:159-292`.

## Sicherheit
Sicherheitsaudit am 28.12.2026, Stand 22b487aa. Geprüft wurden alle Eingänge und ihre Berechtigung, Anmeldung mit Passwort und OpenID Connect, HTTP-API und Tokens, Schutz vor fremden Webseiten, Ausgabe fremder Texte, Dateipfade und Verknüpfungen, Hochladen samt ZIP und Bildern, Anhören, Aufruf externer Programme, Absperrung der Plugins, Abrufe bei fremden Diensten, Meldungen und Diagnosebericht, Sicherung und Zurückspielen der Datenbank, Dockerfile und Workflows, die Git-Geschichte auf Geheimnisse sowie bekannte Lücken in den Go-Modulen und den Paketen des Basis-Images. Geprüft wurde am Code und an einer lokalen Instanz mit erfundenen Daten. Nicht geprüft wurden das fertige Image im Betrieb, echte Browser, echte fremde Dienste und die Python-Pakete der Plugins.

## Seit dem letzten Audit
- **Behoben geblieben:** Nr. 1 (gleiche Ordnernamen), Nr. 2 (Säubern fremder Texte, stichprobenartig geprüft), Nr. 4 (kleine gemeinsame Bausteine), Nr. 8 (Antwort auf Fehler) und Nr. 10 für den Eingang und das Aufräumen im Regal.
- **Behoben, aber zurück:** Nr. 3 (`ARCHITECTURE.md`, andere Stellen, jetzt Fund 4), Nr. 7 (Zusammenbau, jetzt Fund 6) und die Größe aus Nr. 10 (jetzt Fund 10).
- **Offen:** Nr. 5 und 6 (gewachsen, jetzt Fund 8), Nr. 9 (jetzt Fund 9).
- **Abgelehnt:** keine.
