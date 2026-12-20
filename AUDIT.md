# Code-Audit Kontor, 20.12.2026, Stand 10173cf

## Urteil
Kontor ist gut wartbar. Das Repo ist klein, und welcher Teil welchen benutzen darf, prüft ein Test bei jedem Lauf; in diesem Stand verstößt keine Datei dagegen. Die Strukturprüfung findet keine Datei und keine Funktion über den Grenzen, die Bestandsliste ist leer. Die Funde unten sind klein: Wissen, das an zwei Stellen steht, und Stellen, an denen ARCHITECTURE.md den Code nicht mehr ganz beschreibt. Einen Vergleich gibt es nicht, weil dies das erste Audit ist.

## Kennzahlen
| | letztes Audit | jetzt |
|---|---|---|
| Quelldateien | | 40 |
| Einträge in der Bestandsliste | | 0 |
| größte Datei (Zeilen) | | 674 (ein Test; größte Programmdatei 493) |
| längste Funktion (Zeilen) | | 61 (ein Test; im Programm 43) |

## Funde
### 1. Das Wissen über die Personenlisten in MP3-Tags steht in zwei Bausteinen, und ARCHITECTURE.md nennt es bei keinem.
Behoben: #4
MP3-Dateien (und WAV, AIFF) können Listen von Mitwirkenden mit ihrer Rolle enthalten, etwa „Produzent: …“. Die Bibliothek, die Kontor zum Schreiben der Tags benutzt, verliert solche Listen, wenn sie eine Rolle nicht kennt. Deshalb prüft Kontor vor jedem Schreiben, ob eine Rolle verloren ginge. Das Lesen der Rollen aus der Datei steht im Baustein, der laut ARCHITECTURE.md nur den Klang einer Datei prüft. Welche Rolle zu welchem Tag gehört und wie Namen verglichen werden, steht im Baustein, der Dateien schreibt. Lernt die Bibliothek eine neue Rolle oder kommt ein Format dazu, muss man an beiden Stellen ändern, und keine Beschreibung sagt einem, wo man suchen muss. Der schreibende Baustein trägt damit eine zweite Aufgabe und ist schon die größte Programmdatei. Vorschlag: Rollen lesen, Rollen zu Tags zuordnen und den Vergleich an einer Stelle bündeln, neben dem Lesen der Rollen, und die Zeile in ARCHITECTURE.md entsprechend ergänzen. Aufwand klein, Risiko gering (Tests für Rollen und für den Abbruch bei verlorener Rolle sind vorhanden). Beleg: `internal/files/audio/people.go:13-49`, `internal/files/apply/apply.go:284-338`, `ARCHITECTURE.md:27`.

### 2. Tag-Namen folgen nicht der eigenen Regel „ein Name, den zwei Stellen brauchen, steht einmal fest“.
Behoben: #5
Der Tag für den Untertitel einer CD ist in zwei Bausteinen als Text von Hand geschrieben. Umgekehrt stehen in der zentralen Namensliste Einträge, die nur ein Baustein braucht, und einer, den gar nichts benutzt (Genres in der Mehrzahl). Die Liste behauptet von sich, sie enthalte die Namen, die zwei Bausteine brauchen. Wer einen Tag-Namen ändert oder einen neuen braucht, kann sich auf die Liste nicht verlassen und muss das ganze Repo durchsuchen. Vorschlag: den doppelten Namen in die Liste aufnehmen, den unbenutzten streichen und den Satz über der Liste an das anpassen, was sie wirklich enthält. Aufwand klein, Risiko gering (die Pfad-Regeln sind gut getestet). Beleg: `internal/paths/fields.go:33`, `internal/wrkit/wrkit.go:107`, `internal/model/model.go:29`, `internal/model/model.go:39`, `ARCHITECTURE.md:100`.

### 3. Die Kommandozeile ist eine zweite Bedienoberfläche, die ARCHITECTURE.md nicht kennt.
Behoben: #6 (Beschreibung); die Anzeige einer Änderung in der Kommandozeile bleibt offen, siehe „Known deviations“ in ARCHITECTURE.md.
Laut ARCHITECTURE.md verbindet das Startprogramm nur die Teile, „entscheidet nichts“ und führt nur zur Weboberfläche. Tatsächlich enthält es acht Befehle (Vorschau, Anwenden, Rückgängig, Wiederholen, Übernehmen …) und legt selbst fest, wie eine Änderung angezeigt wird (neue, entfernte und geänderte Tags). Wer die Weboberfläche baut, findet in ARCHITECTURE.md keinen Hinweis darauf. So wird die Anzeige einer Änderung leicht ein zweites Mal gebaut, und eine Änderung an der Bedienung trifft zwei Stellen, von denen nur eine beschrieben ist. Vorschlag: die Kommandozeile in ARCHITECTURE.md als eigene Oberfläche neben der Weboberfläche eintragen (oder unter „Known deviations“, falls sie nur bis zu den Webseiten bleibt). Aufwand klein, Risiko keins (nur Beschreibung; die Befehle sind teilweise getestet). Beleg: `cmd/kontor/cli.go:33-45`, `cmd/kontor/cli.go:125-240`, `ARCHITECTURE.md:19`, `ARCHITECTURE.md:44`.

### 4. Im Datenbank-Baustein liest nur ein Test den Katalog, und die Kennung der Bibliothek steckt im Speicher für Änderungen.
Teilweise behoben: #14 (die Kennung); das Lesen eines Albums braucht die Albumseite (#11).
Die Funktion, die ein Album aus dem Katalog liest, ruft im Programm niemand auf, nur ein Test. Die Kennung, an der Kontor seine Bibliothek erkennt (damit ein leerer, nicht eingehängter Datenträger nicht für die Bibliothek gehalten wird), wird im Speicher für Änderungen abgelegt. ARCHITECTURE.md verlangt aber einen Teil je Thema. Wer an der Erkennung der Bibliothek arbeitet, sucht sie dort nicht. Code, den nur ein Test aufruft, kann außerdem veralten, ohne dass das Programm es merkt. Vorschlag: die Kennung in einen eigenen kleinen Teil verschieben; das Lesen des Katalogs entweder vom Test auf einen gezielten Prüfweg umstellen oder es stehen lassen, bis die erste Seite es braucht, und das dann vermerken. Aufwand klein, Risiko gering (der Änderungsablauf ist zu 85 % getestet). Beleg: `internal/repos/albums.go:9-21`, `internal/services/change/change_test.go:109`, `internal/repos/changes.go:140-156`, `ARCHITECTURE.md:24`.

### 5. Wie man Jahr sowie CD- und Titelnummer aus den Tags liest, steht im Baustein für Ordnernamen.
Behoben: #8
Die Regeln, wie aus „3/12“ die Nummer 3 wird und dass eine fehlende CD-Nummer als 1 gilt, liegen im Baustein, der Ordner- und Dateinamen berechnet. Das Sortieren beim Import und das Eintragen in den Katalog holen sie von dort, obwohl beides mit Ordnernamen nichts zu tun hat. Die übrigen Lesehilfen für Tags liegen woanders. Wer ändert, wie Nummern gelesen werden (etwa Plattenseiten wie „A1“), sucht im falschen Baustein und ändert ungewollt auch die Ordnernamen mit. Vorschlag: die Lesehilfen für Tag-Werte an einer Stelle zusammenführen, bei den übrigen. Aufwand klein, Risiko gering (Pfade zu 96 % getestet, Reihenfolge eigens getestet). Beleg: `internal/paths/fields.go:80-106`, `internal/services/inbox/order.go:41-51`, `internal/services/inbox/order.go:91`, `internal/services/change/change.go:458`.

### 6. Kleine Doppelungen beim Umgang mit Dateien.
Behoben: #9
Die Prüfung „liegt hier etwas?“ ist zweimal gleich gebaut, einmal im lesenden und einmal im schreibenden Baustein. Die Testhilfe schreibt die Vorsilbe halb geschriebener Dateien als eigenen Text, statt den festgelegten Namen zu benutzen, und setzt Pfade selbst zusammen, statt die geprüfte Funktion dafür zu nehmen. Ändert sich die Vorsilbe, prüfen die Absturz-Tests still etwas anderes als das Programm tut. Vorschlag: eine Prüfung behalten und in der Testhilfe die festgelegten Namen und die Pfadfunktion benutzen. Aufwand klein, Risiko gering (Tests vorhanden). Beleg: `internal/files/apply/apply.go:464-470`, `internal/files/scan/scan.go:82-91`, `internal/testkit/testkit.go:148-150`, `internal/files/scan/scan.go:23`.

### 7. Einige Namen sind für alle Bausteine sichtbar, obwohl kein anderer Baustein sie braucht.
Behoben: #10
agent.md verlangt, nur Namen sichtbar zu machen, die ein anderer Baustein braucht. Einige werden nur im eigenen Baustein und dessen Tests benutzt: die Erkennung von Audiodateien, der Vergleich von Tags vor und nach einer Änderung und mehrere Fehlermeldungen. Wer so einen Namen ändern will, muss erst nachsehen, ob jemand anderes ihn benutzt, und das Angebot eines Bausteins wirkt größer, als es ist. Vorschlag: diese Namen auf den eigenen Baustein beschränken, bis ein anderer sie braucht. Aufwand klein, Risiko gering (der Übersetzer meldet jede übersehene Stelle). Beleg: `internal/files/scan/scan.go:32`, `internal/plan/plan.go:68`, `internal/services/inbox/inbox.go:20`, `internal/services/inbox/inbox.go:23`, `internal/services/change/change.go:44`, `internal/files/apply/apply.go:43`.

## Seit dem letzten Audit
Dies ist das erste Audit; es gibt noch keine behobenen, offenen oder abgelehnten Funde.
