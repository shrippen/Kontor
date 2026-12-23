# Code-Audit Kontor, 23.12.2026, Stand 8c83a7c

## Urteil
Kontor ist wartbar, obwohl das Repo seit dem letzten Audit auf fast das Neunfache gewachsen ist. Die Schichten halten: Ein Test prüft, welcher Baustein welchen benutzen darf, und nur ein einziger Weg ändert Musikdateien. Die Bestandsliste ist weiter leer. Etwas schlechter als beim letzten Audit ist zweierlei: Einige Regeln stehen wieder an zwei oder mehr Stellen. Und der Baustein für den Eingang hat so viele Aufgaben gesammelt, dass fast jede neue Funktion ihn anfasst. Die größte Programmdatei liegt mit 785 Zeilen knapp unter der Grenze von 800; die nächste größere Änderung dort zwingt zum Aufteilen.

## Kennzahlen
| | letztes Audit | jetzt |
|---|---|---|
| Quelldateien | 40 | 352 |
| Einträge in der Bestandsliste | 0 | 0 |
| größte Datei (Zeilen) | 674 (ein Test; größte Programmdatei 493) | 787 (ein Test; größte Programmdatei 785) |
| längste Funktion (Zeilen) | 61 (ein Test; im Programm 43) | 79 (im Programm, die Tastenkürzel der Seiten; in Go 71, längster Test 75) |

Gezählt sind Programm, Tests, Werkzeuge und Plugins, ohne Entwürfe (`skizzen`) und ohne die Kopie von Kante.

## Funde
### 1. Wohin ein Album nach den Ordnerregeln gehört, wird an zwei Stellen berechnet.
Behoben: #111

Die Wartungsseite schlägt vor, welche Alben umziehen sollten. Die Seite „Regeln ausprobieren“ zeigt, was andere Regeln täten. Beide berechnen den Zielordner selbst. Beide entscheiden auch selbst, wann ein Ziel nicht geht, weil dort schon ein Album liegt oder mehrere dorthin wollen. Heute kommen beide zum selben Ergebnis. Wer die Regel für belegte Ordner ändert, muss aber beide Stellen finden; sonst verspricht die Probe etwas anderes, als die Wartung danach vorschlägt. Vorschlag: eine gemeinsame Funktion für Zielordner und Zusammenstoß, die beide Seiten benutzen. Aufwand klein, Risiko gering (beide Wege haben Tests, auch für Zusammenstöße). Beleg: `internal/services/library/library.go:168-214`, `internal/services/library/trial.go:41-86`, `internal/services/library/trial.go:112-118`.

### 2. Gemeinsame Namen und Listen stehen wieder mehrfach im Code.
Behoben: #112

Die eigene Regel sagt: Ein Name, den zwei Bausteine brauchen, steht einmal zentral. Dagegen verstoßen vier Dinge:
- **Cover:** Welche Datei als Cover gilt, steht zentral und noch einmal im Baustein für Prüfungen. Die Fassungen weichen ab: „Cover.PNG“ gilt nur in einer als Cover.
- **Eigene Dateien:** Die Vorsilbe für Kontors eigene Dateien (`.kontor-`) steht zweimal.
- **Tags:** Die Tag-Namen für Katalognummer, Strichcode und Medium stehen in bis zu drei Bausteinen.
- **Auswahl beim Beobachten:** Die erlaubten Qualitäten und das Vorgehen bei Neuem („melden“ oder „holen“) stehen einmal auf der Seite und einmal in der Logik dahinter. Fehlt dort eine neue, lehnt Kontor ab, was die Seite anbietet.

Wer ein Bildformat, einen Tag oder eine Qualität ergänzt, muss das ganze Repo durchsuchen. Vorschlag: je einen Eintrag in die zentrale Liste (`model`) aufnehmen und die Kopien streichen. Aufwand klein, Risiko gering (Tests für Cover und Beobachten vorhanden; bei der Schreibweise des Covers das heutige Verhalten beibehalten). Beleg: `internal/model/change.go:100-111`, `internal/checks/album.go:121-133`, `internal/checks/folders.go:14`, `internal/files/scan/scan.go:26`, `internal/checks/revised.go:20-21`, `internal/services/waiting/draft.go:19-21`, `internal/paths/fields.go:23`, `internal/paths/fields.go:33`, `internal/services/watch/watch.go:55-56`, `internal/web/artists.go:49-50`.

### 3. Im Eingang sind Abläufe für viele Ordner mehrfach kopiert.
Behoben: #117

Vorschau, neue Suche, Verschieben und Einlagern für mehrere Ordner laufen gleich ab: jeden Ordner anfragen, Übersprungene zählen, bei einem echten Fehler anhalten. Dieser Ablauf steht viermal da. Auch auf der Seite ist das Lesen der angekreuzten Ordner samt Antwort zweimal gebaut. Außerdem listet das Verschieben alle Dateien eines Ordners mit Prüfsumme selbst auf, obwohl es dafür schon eine Funktion gibt. Eine neue Sammelaktion oder eine andere Zählweise trifft deshalb bis zu sechs Stellen. Vorschlag: je eine gemeinsame Funktion für die Schleife und für das Lesen der Auswahl; das Verschieben nutzt die vorhandene Dateiliste. Aufwand klein, Risiko gering (Tests für mehrere Ordner und fürs Verschieben vorhanden). Beleg: `internal/services/inbox/many.go:29-45`, `internal/services/inbox/many.go:75-97`, `internal/services/inbox/waiting.go:138-154`, `internal/services/inbox/shelve.go:93-107`, `internal/services/inbox/shelve.go:210-224`, `internal/services/inbox/replace.go:149-168`, `internal/web/inbox.go:193-230`, `internal/web/inbox.go:246-265`.

### 4. Ob der Ordner wirklich die eigene Bibliothek ist, prüfen zwei Bausteine getrennt, einer davon in der fast vollen größten Datei.
Behoben: #115

Kontor legt in der Bibliothek eine Kennung ab, damit ein leerer, nicht eingehängter Datenträger nicht für die Bibliothek gehalten wird. Das Einlesen und das Ändern von Dateien prüfen diese Kennung jeweils selbst, mit eigener Fehlermeldung. Wer diese Schutzregel ändert, muss beide Stellen kennen. Vorschlag: Kennung lesen, prüfen und übernehmen in einen eigenen kleinen Teil ziehen, den beide benutzen. Nur der Weg fürs Ändern darf dabei weiter in die Bibliothek schreiben. Das verkleinert zugleich die größte Programmdatei. Reicht das nicht, sind die Prüfungen vor dem Anwenden (Zeilen 479 bis 621) die nächste natürliche Trennstelle. Aufwand mittel, Risiko mittel (gut getestet, aber es ist der Schutz vor Datenverlust). Beleg: `internal/services/change/change.go:321-414`, `internal/services/library/library.go:541-558`, `internal/services/change/change.go:42`, `internal/services/library/library.go:31`.

### 5. Wann eine Änderung noch „nicht zu Ende“ ist, steht an drei Stellen.
Behoben: #113

Eine Änderung kann laufen, gerade zurückgenommen werden oder feststecken. In diesen drei Zuständen darf nichts anderes an denselben Ordner. Genau diese Dreiergruppe ist zweimal als Prüfung und einmal in einer Datenbankabfrage ausgeschrieben. Eine zweite Abfrage sucht frühere Importe derselben Dateien und nennt dazu als vierten Zustand „angewendet“; der muss dort bleiben. Käme ein Zustand hinzu, etwa „angehalten“, und eine Stelle würde vergessen, gäbe Kontor einen Ordner zu früh frei. Vorschlag: die Gruppe einmal bei den Zuständen festlegen und überall verwenden, auch in den Abfragen. Aufwand klein, Risiko gering (die Abläufe nach einem Absturz sind breit getestet). Beleg: `internal/services/inbox/shelve.go:173-175`, `internal/repos/tried.go:40-42`, `internal/repos/changes.go:178-187`, `internal/repos/tried.go:194-201`.

### 6. Die Datei der Kommandozeile baut auch das ganze Programm zusammen.
Die Datei für die Befehle verbindet zugleich alle Teile miteinander: Datenbank, MusicBrainz, Last.fm, Discogs, ffmpeg, Plugins. Weitere Teile werden in der Datei für die Hintergrundläufe verbunden. Die Namen der Umgebungsvariablen verteilen sich auf drei Dateien. Wer einen neuen Dienst anschließt, muss also Dateien ändern, deren Name nichts davon sagt, und ARCHITECTURE.md nennt diese Datei nur „Kommandozeile“. Vorschlag: das Zusammenbauen und alle Umgebungsvariablen in eine eigene Datei verschieben und die Zeile in ARCHITECTURE.md anpassen. Aufwand mittel (reines Verschieben), Risiko gering (die Tests in `cmd/kontor` starten das Programm auf diesem Weg). Beleg: `cmd/kontor/cli.go:51-52`, `cmd/kontor/cli.go:107-243`, `cmd/kontor/jobs.go:20-31`, `cmd/kontor/jobs.go:123-181`, `cmd/kontor/main.go:24-25`, `ARCHITECTURE.md:20`.

### 7. ARCHITECTURE.md beschreibt den Stand an mehreren Stellen nicht mehr richtig.
- Unter den bekannten Abweichungen steht, die Befunde der Prüfungen fehlten noch. Es gibt sie längst: fehlende Titel, kein Cover, fremde Dateien und mehr.
- Als vorhandener Dienst ist das Cover Art Archive genannt; dafür gibt es keinen Code.
- Die Liste der Aufträge in der Warteschlange nennt die Aufträge der Seite „Bei MusicBrainz eintragen“ nicht (Dateien lesen, MusicBrainz fragen, Discogs fragen). Sie warten aber in derselben Schlange wie das Einlagern.
- Bei den Hintergrundläufen fehlt das Benachrichtigen von Navidrome.

Wer danach plant, baut Vorhandenes neu oder übersieht, dass eine langsame Anfrage an Discogs das Einlagern aufhält. Vorschlag: diese Stellen berichtigen. Aufwand klein, Risiko keins (nur Beschreibung). Beleg: `ARCHITECTURE.md:31`, `ARCHITECTURE.md:140-150`, `internal/checks/hints.go:18-56`, `internal/checks/folders.go:26`, `internal/services/waiting/waiting.go:30-31`, `internal/services/waiting/choose.go:16`, `cmd/kontor/cli.go:154`, `cmd/kontor/jobs.go:185`.

### 8. Ob ein Text eine brauchbare Internetadresse ist, prüfen zwei Bausteine mit verschiedenen Grenzen.
Behoben: #110

Beide Prüfungen verlangen http oder https, einen Rechnernamen und kein Passwort in der Adresse. Die eine erlaubt 500 Zeichen, die andere 2000. Beide liefern Adressen für dasselbe Feld „Herkunft eines Albums“: Was ein Plugin meldet, darf länger sein als das, was du selbst eintragen darfst. Wer die Regel verschärft, etwa zum Schutz von Zugangsdaten, ändert leicht nur eine Stelle. Vorschlag: eine gemeinsame Prüfung neben der Funktion, die Zugangsschlüssel aus Adressen entfernt; die erlaubte Länge gibt der Aufrufer vor. Aufwand klein, Risiko gering (Tests für die Herkunft vorhanden). Beleg: `internal/services/inbox/source.go:21`, `internal/services/inbox/source.go:62-67`, `internal/services/fetch/deliver.go:26-27`, `internal/services/fetch/deliver.go:167-177`, `internal/model/address.go:11-31`.

### 9. Welche Antwort die Seite auf einen Fehler gibt, steht in einer langen Liste von Hand.
Die Weboberfläche führt rund vierzig einzelne Fehler aller Dienste auf, um zwischen „nicht gefunden“, „falsche Eingabe“ und „geht gerade nicht“ zu unterscheiden. Jeder neue Fehler eines Dienstes muss dort nachgetragen werden. Vergisst man es, sieht der Benutzer nur „Internal Server Error“ statt des Grunds. „Nur lesen“ gibt es dabei in vier Diensten als eigenen Fehler. Beim Hochladen kennt die Seite sogar Fehler des Dateisystems (Platte voll, Name zu lang), obwohl sie von der Platte nichts wissen soll. Vorschlag: Die Dienste geben ihren Fehlern eine von drei Arten mit, und die Seite wertet nur die Art aus; die Dateisystemfehler übersetzt der Dienst. Aufwand mittel, Risiko gering (viele Tests der Seiten prüfen die Antworten; vor dem Umbau die fehlenden Fälle ergänzen). Beleg: `internal/web/web.go:166-190`, `internal/web/upload.go:45-46`, `internal/services/inbox/ask.go:24`, `internal/services/history/history.go:31`, `internal/services/waiting/waiting.go:42`, `internal/services/fetch/fetch.go:30`.

### 10. Der Baustein für den Eingang hat zu viele Aufgaben.
Er überwacht die Eingangsordner, sucht bei MusicBrainz, merkt sich Antworten, plant den Import (Cover, Liedtexte, Genres, Lautstärke, Tempo, Tonart), importiert selbst, nimmt Aufträge an, verschiebt, teilt und bereitet die Seite auf. Das sind 22 Dateien mit rund 3.800 Zeilen, die alle an einem gemeinsamen Objekt hängen. Seine Hauptdatei wurde in 56 Commits geändert, öfter als jede andere Programmdatei. Wer etwas am Import ändert, muss herausfinden, was davon Überwachung, Auftrag oder Anzeige berührt. Vorschlag: das Planen des Imports in einen eigenen Baustein herauslösen. Die Trennstelle ist schon da: Die Dateien, die planen, greifen selbst weder auf die Warteschlange noch auf die gespeicherten Suchen zu; nur das Ersetzen und Ergänzen eines Albums schlägt vorher nach. Das ändert die Schichten in ARCHITECTURE.md und braucht deshalb dein Ja. Aufwand groß (mehrere PRs), Risiko mittel: Viele Tests für den Import laufen über das ganze Programm und bleiben beim Umbau gültig, zeigen aber nicht genau, wo ein Fehler sitzt. Beleg: `internal/services/inbox/inbox.go:56-73`, `internal/services/inbox/inbox.go:110-169`, `internal/services/inbox/ask.go:40-50`, `internal/services/inbox/watch.go`, `internal/services/inbox/results.go`, `internal/services/inbox/replace.go:54`, `cmd/kontor/replace_test.go`.

## Seit dem letzten Audit
- **Behoben:** die Funde 1 (Personenlisten, #4), 2 (Tag-Namen, #5), 3 (Kommandozeile in ARCHITECTURE.md, #6 und #51), 4 (die Kennung der Bibliothek hat ihren eigenen Speicher, #14; die Albumseite benutzt die Funktion, die ein Album aus dem Katalog liest, `internal/repos/cards.go:59`), 5 (Jahr und Nummern, #8), 6 (doppelte Dateiprüfung, #9) und 7 (zu weit sichtbare Namen, #10). Das Muster aus Fund 2 ist an neuen Stellen wieder da, siehe oben Fund 2.
- **Abgelehnt:** keine.
