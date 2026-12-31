# Code-Audit Kontor, 29.12.2026, Stand eb23b8c9

## Urteil
Kontor ist wartbar und besser geordnet als beim letzten Audit. Der Baustein für die Musikbibliothek ist etwa halb so groß, die alten Funde sind bis auf kleine Reste (jetzt Fund 10 und 15) behoben, und kein Fund gefährdet Musik oder Hörbücher. Geblieben sind Wiederholungen, vor allem in den neuen Teilen für Hörbücher. Gemeinsame Bausteine entstanden, aber nicht alle älteren Stellen zogen um; deshalb verhalten sich einige Seiten bei derselben Störung verschieden.

## Kennzahlen
| | letztes Audit | jetzt |
|---|---|---|
| Quelldateien | 1279 | 1446 |
| Einträge in der Bestandsliste | 0 | 0 |
| größte Datei (Zeilen) | 800 | 800 (ein Test; größte Programmdatei 798, die gemeinsamen Begriffe) |
| längste Funktion (Zeilen) | 80 | 80 (zwei Skripte der Seiten; in Go 79, der Zusammenbau; längster Test 78) |

Gezählt wie im letzten Audit. Zwei Prüfer haben je einen Bereich gelesen, manches nur in Stichproben. Die Tests liefen dabei nicht.

## Funde
Auswahl (Eigentümer, 29.12.2026): alle 17 vor 0.1.0. Plan und Stand: Issue #401.
### 1. Der Fortschrittsbalken gibt nach einer einzigen fehlgeschlagenen Frage auf.
Behoben: #409

- **Was ist:** Für Seiten, die regelmäßig beim Server nachfragen, gibt es einen gemeinsamen Baustein. Er fragt nach einem Aussetzer weiter, bricht eine hängende Frage nach 20 Sekunden ab und erkennt eine Abmeldung. Der Balken für Einlesen, Lautheit, Originale und Durchgänge hat eine eigene, ältere Fassung. Nach einem Aussetzer meldet er, dass der Server nicht mehr antwortet, und bleibt stehen, obwohl der Lauf weitergeht. Eine hängende Frage bricht er nie ab. Die Suche beim Tippen hat eine dritte Fassung.
- **Was es kostet:** Jede Änderung am Verhalten bei Störungen muss an drei Stellen geschehen.
- **Vorschlag:** Den Balken auf den gemeinsamen Baustein stellen; die Suche beim Tippen übernimmt davon das Abrufen.
- **Aufwand:** klein. **Risiko:** gering bis mittel. Browsertests für den Balken gibt es; einen für den Aussetzer habe ich nicht gefunden, er gehört zuerst dazu.
- **Beleg:** gemeinsam `internal/web/static/live.js:12-73`; eigene Fassungen `internal/web/static/kontor.js:37-79` (Aufgeben: `:52-54`), `internal/web/static/typing.js:52-61` und `:111-138`.

### 2. Was Kontor gerade tut, sagen Seite und API verschieden.
Behoben: #407

- **Was ist:** Beide sammeln die laufenden Arbeiten selbst ein. Die Seite lässt Warteschlangen weg, die gerade nicht bedient werden, etwa bei „nur lesen“. Die API nennt deren Aufträge trotzdem. Umgekehrt fehlen in der API Kontors eigene Arbeiten und wartende Downloads, obwohl ihre Beschreibung „What runs or waits“ (was läuft oder wartet) verspricht.
- **Was es kostet:** Eine neue Art von Arbeit muss an zwei Stellen eingetragen werden.
- **Vorschlag:** Die API liest aus derselben Sammlung wie die Seite.
- **Aufwand:** klein. **Risiko:** gering, beide haben Tests. Die Antwort der API ändert sich; vor dem ersten Release ist das erlaubt.
- **Beleg:** `internal/web/activity.go:65-122`, `internal/web/apidata.go:259-288`, `internal/web/openapi.yaml:96-98`.

### 3. Neue Fehler können ohne verständlichen Satz auf die Seite kommen, und kein Test merkt es.
Behoben: #416

- **Was ist:** Kontor erkennt Fehler an ihrem englischen Wortlaut, über gut 220 Textmuster. Ein Test sucht Fehler ohne Satz, sieht aber nur drei Arten von Fehlern. Einfach angelegte Fehler übersieht er. Ändert sich zum Beispiel eine Datei, während sie auf eine andere Platte verschoben wird, steht im deutschen Verlauf der englische Text. Bei einem unterbrochenen Download heißt es nur „Das hat nicht geklappt.“, der englische Grund ist eingeklappt.
- **Was es kostet:** Wer einen Fehler ergänzt oder umformuliert, muss selbst an das Muster denken.
- **Vorschlag:** Den Test auf alle Fehler ausweiten, mit einer kurzen Liste derer, die nie auf eine Seite kommen, und die fehlenden Sätze ergänzen.
- **Aufwand:** mittel. **Risiko:** gering.
- **Beleg:** Test `internal/web/plain_pages_test.go:256-279`; ohne Satz `internal/files/apply/cross.go:40-41`, `internal/services/change/change.go:58-61`, `internal/services/fetch/deliver.go:31`; Anzeige `internal/web/plain.go:289-293`, `internal/web/history.go:219`, `internal/web/fetch.go:193`.

### 4. Die Datei mit den gemeinsamen Begriffen ist voll.
Behoben: #404

Sie hat 798 von 800 erlaubten Zeilen, beim letzten Audit waren es 753. In ihr stehen Album, Titel, Suche im Eingang und Wartungshinweise beieinander. Teurer wird jeder neue Begriff: Er erzwingt das Aufteilen mitten in anderer Arbeit. Vorschlag: die Begriffe der Eingangssuche und der Wartung in zwei eigene Dateien desselben Pakets verschieben. Aufwand klein, Risiko sehr gering (reines Verschieben, der Compiler prüft es). Beleg: `internal/model/model.go:286-410` (Suche), `internal/model/model.go:660-798` (Wartung), Grenze in `RULES.md:43`.

### 5. Der Fortschritt eines Auftrags hängt an abgeschriebenen Namen.
Behoben: #407

- **Was ist:** Die Seite „Kontor arbeitet“ erkennt an festen Texten wie „library.many.run“, wo der Fortschritt steht. Dieselben Namen sind in den Diensten festgelegt. Für die Beschriftungen prüft ein Test, dass beide zusammenpassen, für den Fortschritt nicht.
- **Was es kostet:** Wird ein Auftrag umbenannt, verschwindet sein Fortschritt ohne Fehlermeldung. Bei einem neuen Auftrag wird er leicht vergessen.
- **Vorschlag:** Den Fortschritt in dieselbe Tabelle wie die Beschriftungen aufnehmen, die der Test schon prüft.
- **Aufwand:** klein. **Risiko:** gering.
- **Beleg:** `internal/web/activity.go:195-227`, `internal/web/activitytexts.go:48-110`, Test `internal/web/activity_test.go:32-56`; festgelegt zum Beispiel in `internal/services/albumcare/many.go:35`, `internal/services/bookcare/originals_run.go:28`.

### 6. „Liegen die Dateien des Buchs noch so da wie bekannt?“ ist zweimal gebaut.
Behoben: #413

Das Bearbeiten und das Umziehen eines Hörbuchs prüfen es fast wortgleich. Der gewollte Unterschied ist klein: Beim Bearbeiten dürfen andere Bücher im Ordner darunter liegen, beim Umziehen nicht. Teurer wird jede Änderung daran, was als fremde Audiodatei zählt. Vorschlag: eine gemeinsame Prüfung, der man sagt, welche Dateien zu anderen Büchern gehören. Aufwand klein, Risiko gering (beide Wege haben Tests). Beleg: `internal/services/bookcare/edit.go:538-577`, `internal/services/bookcare/move.go:243-271`.

### 7. Welche Felder ein Hörbuch hat, steht an mindestens acht Stellen von Hand.
Behoben: #414

Formular, Vergleich, Übernahme von Audible, Säubern, Schreiben und Entwurf führen je eine eigene Liste. Teurer wird jedes neue Feld: Untertitel und Verlag (PR #397) änderten 43 Dateien, Tests und Texte eingerechnet. Wird eine Stelle vergessen, meldet der Compiler nichts. Vorschlag: eine Tabelle der Felder in `books`, aus der Formular, Vergleich und Übernahme lesen, und eine zweite in `plan` für die Tag-Namen je Feld. Aufwand mittel (zwei PRs), Risiko gering (Tests für Formular, Schreiben und Entwurf vorhanden). Beleg: `internal/services/books/edits.go:18-77`, `internal/services/books/data.go:303-314`, `internal/services/books/data.go:361-363`, `internal/services/bookcare/edit.go:254-262`, `internal/plan/book.go:118-145`, `internal/plan/book.go:160-162`, `internal/plan/bookedit.go:174-205`, `internal/plan/readbook.go:26-27`, `internal/model/bookclean.go:39-40`, `internal/repos/waitingbooks.go:363-379`.

### 8. Läufe über Hörbücher werden beim Klick anders zusammengesetzt als nach einem Neustart.
Behoben: #413

Ein Lauf entsteht einmal aus dem, was angeklickt wurde, und ein zweites Mal aus dem, was gespeichert ist. Das gilt für das Aufräumen, das Wegräumen der Originale und das Zurückholen. Teurer wird jede neue Regel für einen Lauf: Fehlt sie im zweiten Weg, zeigt sich das erst nach einem Neustart mitten im Lauf. Die Läufe über viele Alben machen es für das Gespeicherte schon mit einem Weg. Vorschlag: auch bei den Hörbüchern zuerst das Gespeicherte bilden und die Aufgaben immer daraus bauen. Aufwand mittel, Risiko gering (Neustart-Tests vorhanden: `restart_test.go`, `restart_undone_test.go`). Beleg: Klick `internal/services/bookcare/originals_run.go:37-62`, `internal/services/bookcare/originals_run.go:207-229`, `internal/services/bookcare/fix.go:248-278`; Neustart `internal/services/bookcare/restart.go:111-146`, `internal/services/bookcare/restart.go:165-229`; Vorbild `internal/services/albumcare/run_kept.go:111-205`.

### 9. Welche fremden Dienste eingerichtet sind, wird mehrfach entschieden.
Behoben: #408

- **Was ist:** Der Zusammenbau entscheidet, ob ein Dienst benutzt wird. Die Seite „Gesundheit“ rechnet das aus Einstellungen und Schlüsseln noch einmal aus, und eine dritte Liste ordnet Adressen den Diensten zu. Ist die Adresse für Meldungen ungültig, verschickt Kontor nichts und schreibt das nur ins Protokoll. Die Gesundheit führt den Dienst trotzdem auf, als hätte er nur noch nie geantwortet.
- **Was es kostet:** Ein neuer Dienst braucht Einträge an drei Stellen.
- **Vorschlag:** Der Zusammenbau merkt sich beim Einrichten jeden Dienst; die Gesundheit liest diese Liste.
- **Aufwand:** klein bis mittel. **Risiko:** gering, für einzelne Dienste gibt es Tests.
- **Beleg:** `cmd/kontor/health.go:168-185`, `cmd/kontor/outside.go:136-158`, `cmd/kontor/wireoutside.go:47-53`, `:72-90` und `:116-131`, `cmd/kontor/wire.go:304`.

### 10. Vier Anbindungen an fremde Dienste bauen die Anfrage noch selbst.
Behoben: #410

- **Was ist:** Neun Anbindungen benutzen inzwischen den gemeinsamen Baustein ganz oder teilweise. MusicBrainz nimmt davon nur das Lesen der Antwort, die Bilder nur einen Teil, Navidrome und der Versand von Meldungen nichts. Umleitungen regeln alle vier selbst, das Tempo alle außer Navidrome, die Größengrenze Navidrome und die Bilder. Navidrome schneidet eine zu große Antwort weiterhin still ab und meldet sie als unlesbar; dasselbe Verhalten bemängelte das letzte Audit bei anderen Diensten.
- **Was es kostet:** Eine neue Regel für Anfragen nach außen trifft diese vier nicht.
- **Vorschlag:** Zuerst Navidrome und die Meldungen umstellen, dann MusicBrainz mit seinen Wiederholungen auf den Baustein setzen; bei den Bildern nur das Lesen teilen, weil ihre Regeln für Umleitungen eigene Gründe haben. Die Meldungen behalten, was sie besonders macht: Sie erkennen, ob eine Meldung trotz Fehler ankam, und halten ihre geheime Adresse aus Fehlertexten heraus. Nachtrag: Die Meldungen bleiben eigenständig, weil sie keiner Umleitung folgen und die Antwort bewusst nicht lesen.
- **Aufwand:** mittel. **Risiko:** mittel, weil Importe an MusicBrainz hängen.
- **Beleg:** gemeinsam `internal/drivers/outside/outside.go:46-136`; selbst gebaut `internal/drivers/navidrome/navidrome.go:144-215` (Abschneiden: `:178`), `internal/drivers/musicbrainz/musicbrainz.go:66-91` und `:187-224`, `internal/drivers/coverart/coverart.go:159-216`, `internal/drivers/notify/notify.go` (`New`, `post`, `cause`).

### 11. „Tabelle leeren und neu füllen“ ist viermal ausgeschrieben.
Behoben: #405

Reste, verwaiste Liedtexte, einfache Liedtexte und Wunschordner öffnen, füllen und schließen die Datenbank je von Hand. Für den Rahmen gibt es eine gemeinsame Funktion, die an 42 anderen Stellen benutzt wird. Teurer wird die nächste solche Tabelle, weil sie eine der vier Fassungen kopiert. Vorschlag: eine kleine Funktion „ersetze den Inhalt der Tabelle“ auf Basis der vorhandenen; auch das Vergessen von Eingangsordnern nutzt dann den gemeinsamen Rahmen. Aufwand klein, Risiko gering (für das Ersetzen fehlen eigene Tests in `repos`; zuerst einen schreiben). Beleg: `internal/repos/leftovers.go:6-23`, `internal/repos/leftovers.go:30-48`, `internal/repos/leftovers.go:60-77`, `internal/repos/wanted.go:33-50`, `internal/repos/matches.go:169-185`; gemeinsam `internal/db/db.go:80-92`.

### 12. Ein Auftrag im Eingang wird Feld für Feld umkopiert.
Behoben: #411

Damit er einen Neustart übersteht, wird er in eine zweite Form übertragen und später zurück; wartet eine Vorschau auf einen neuen Versuch, kommt eine dritte Form dazu. Teurer wird jede neue Angabe an einem Auftrag: Wird sie beim Kopieren vergessen, fehlt sie erst nach einem Neustart. Auch der Vergleich „hat sich der Ordner seit dem Klick geändert?“ baut dieselben drei Werte zweimal zusammen. Vorschlag: die gespeicherte Form als Teil des Auftrags führen und den Vergleich an den Stempel hängen. Aufwand klein bis mittel, Risiko gering (Neustart-Tests vorhanden; alte gespeicherte Aufträge müssen lesbar bleiben). Beleg: `internal/services/inbox/ask.go:47-57`, `internal/services/inbox/restart.go:34-43`, `internal/services/inbox/restart.go:59`, `internal/services/inbox/restart.go:83`, `internal/services/inbox/retry.go:52-64`, `internal/services/inbox/retry.go:135`, `internal/services/inbox/retry.go:300`; Vergleich `internal/services/inbox/restart.go:106`, `internal/services/inbox/retry.go:82`.

### 13. „Gezeigte Vorschau schreiben“ steht in der Musikbibliothek dreimal.
Behoben: #411

Tags, Bilder und Dateiendungen prüfen je selbst, ob noch die gezeigte Vorschau gilt, ob sie schon geschrieben ist, und schreiben dann. Teurer wird jede neue Prüfung vor dem Schreiben: Man muss jedes Mal entscheiden, ob sie überall hingehört. Heute haben nur die Tags die Schutzprüfungen schon beim Klick; beim Schreiben selbst prüft der gemeinsame Weg geschützte Felder für alle. Vorschlag: eine Funktion „schreibe diese Vorschau, falls nicht geschehen“ mit einem Schritt danach. Aufwand klein, Risiko gering (Tests für Tags und Endungen; für die Bilder vorher prüfen). Beleg: `internal/services/library/edit.go:416-453`, `internal/services/library/covers.go:288-319`, `internal/services/library/ending.go:97-120`; gemeinsame Prüfung `internal/services/change/change.go:502-513`.

### 14. Die nächtlichen Messungen am Klang haben dreimal denselben Rahmen.
Behoben: #412

Schadensprüfung, Klangabdruck und Höhenmessung gehen je selbst Datei für Datei durch, mit eigenem Abbruch, Fehlerprotokoll und Zählen. Sie weichen schon ab: Zwei prüfen nach dem Messen, ob die Datei noch dieselbe ist, der Klangabdruck nicht. Die Folge ist klein, denn beim nächsten Einlesen wird ein solcher Abdruck verworfen. Teurer wird die nächste Messung. Vorschlag: ein gemeinsamer Durchgang, dem man nur das Messen und das Speichern gibt; er prüft immer, ob die Datei noch dieselbe ist. Aufwand klein bis mittel, Risiko gering (alle drei haben Tests). Beleg: `internal/services/library/sound.go:16-47`, `internal/services/library/doubles.go:27-62`, `internal/services/library/fakes.go:28-83`; Verwerfen `internal/repos/prints.go:14-22`.

### 15. Mehrere kleine Abläufe der Weboberfläche stehen doppelt da.
Behoben: #415

- **Was es kostet:** Jeder ist klein, wird aber zur Vorlage für die nächste Kopie.
- **Vorschlag:** Je Punkt eine gemeinsame Funktion; bei den ersten beiden gibt es sie schon.
- **Aufwand:** je klein. **Risiko:** gering.

- **Antwort mit dem Stand eines Laufs:** Die gemeinsame Funktion steht in `internal/web/bookfix.go:338-342`. Von Hand gebaut wird die Antwort in `internal/web/arrival.go:141-143`, `internal/web/loud.go:133-135`, `internal/web/originals.go:170-172`, `internal/web/scanstate.go:35-39`. Auch die Sprache des Besuchers wird an über zehn Stellen ausgeschrieben, obwohl `internal/web/errorpage.go:54` das kann.
- **Ausblenden und wieder einblenden:** Dreimal fast gleich in `internal/web/fakes.go:17-31`, `internal/web/heard.go:17-31`, `internal/web/lossy.go:35-49`. Ähnlich in `internal/web/doubles.go:91-102`.
- **Zu großes Bild beim Hochladen:** `internal/web/pictures.go:264-274`, `internal/web/bookedit.go:142-153`.
- **Aufgeklappte Stellen und Fokus behalten:** `internal/web/static/renew.js:15-40`, `internal/web/static/inplace.js:35-66`.
- **Zahlen im Menü erneuern:** einmal nach Reihenfolge, einmal nach Adresse, `internal/web/static/inbox.js:19-23`, `internal/web/static/swap.js:222-230`.

### 16. Die Seitenvorlagen packen ganze Blöcke in eine Zeile.
Behoben für den Eingang: #419. Die übrigen folgen, wenn sie ohnehin geändert werden.

- **Was ist:** 18 Zeilen sind länger als 600 Zeichen, die längste hat 1.304. Die Vorlage des Eingangs wuchs seit dem letzten Audit von 22 auf 34 KB und wurde in 39 Commits geändert.
- **Was es kostet:** Zwei Änderungen am selben Block stoßen fast immer zusammen, und im Vergleich ist kaum zu sehen, was sich geändert hat.
- **Vorschlag:** Zuerst die Vorlage des Eingangs in benannte Teile mit kurzen Zeilen zerlegen, die übrigen erst, wenn sie ohnehin geändert werden.
- **Aufwand:** mittel. **Risiko:** gering bis mittel, weil Leerraum zwischen Knöpfen das Aussehen ändern kann; Vorher-nachher-Bilder nötig.
- **Beleg:** `internal/web/templates/eingang.html:137`, `:202` und `:236`, `internal/web/templates/album.html:8` und `:17`, `internal/web/templates/parts.html:114`.

### 17. Einige Namen führen in die Irre.
Behoben: #417

- **Was ist:** In den Skripten heißen drei verschiedene Abläufe „renew“: die ganze Seite zeigen, eine Zeile ersetzen, Seite samt Menü einsetzen. „places“ steht einmal für Zeilen des Eingangs und einmal für Scrollpositionen. In der Weboberfläche tragen dieselben Dienste zwei Namen, etwa „Originals“ und „backup“; die Liste der Dienste steht dort zweimal, dazu eine Zeile zum Umkopieren.
- **Was es kostet:** Wer sucht, landet leicht an der falschen Stelle. Ein neuer Dienst braucht drei Einträge.
- **Vorschlag:** Die Abläufe nach dem benennen, was sie ersetzen, und die Weboberfläche das übergebene Bündel direkt benutzen lassen.
- **Aufwand:** klein. **Risiko:** gering.
- **Beleg:** `internal/web/static/renew.js:12`, `internal/web/static/places.js:9` und `:32`, `internal/web/static/swap.js:26` und `:222`; `internal/web/web.go:53-101`.

## Sicherheit
Behoben: #403

Sicherheitsaudit am 29.12.2026, Stand eb23b8c9. Geprüft wurden alle Eingänge und ihre Berechtigung, Anmeldung mit Passwort und OpenID Connect, HTTP-API und Tokens, Schutz vor fremden Webseiten, Ausgabe fremder Texte, die Skripte der Seiten, Hochladen samt ZIP, Bildern und Hörbüchern, Anhören, Zurückspielen der Datenbank, die Unterschiede der beiden Forks zum Original, Dockerfile und Workflow sowie bekannte Lücken in den Go-Modulen und den Paketen des Basis-Images. Geprüft wurde am Code und an einer lokalen Instanz mit erfundenen Daten. Nicht geprüft wurden ein Image von diesem Stand, die Skripte in einem echten Browser, ein echter Anmeldeanbieter, echte fremde Dienste, die Python-Pakete der Plugins und Überlast.

## Nachschau vor 0.1.0
30.12.2026, Stand 4f1761ee: geprüft wurden alle Änderungen seit eb23b8c9 (#399, #402 bis #419), Wartbarkeit und Sicherheit. Kein Fund hielt das Release auf, keine Sicherheitslücke. Behoben: #421 (Zuordnungen gingen verloren, wenn der Eingang nicht eingehängt war; `/` im Namen einer Bibliothek; Zeitgrenze von `make test`). Der Rest steht in #422. Danach kamen nur #420 (zweiter Blick in den Eingang nach dem Start) und #421 dazu; beide sind klein und einzeln in ihren Reviews geprüft, ohne offenes Wichtig; zwei ältere Schwächen stehen in #422.

## Nachschau vor 0.1.1
30.12.2026, Stand 9be2d412: Seit 0.1.0 kamen nur #424 (drei Zeilen in einem Test) und #429 (nächtliche Prüfungen sperrten sich gegenseitig aus der Datenbank). Kein eigener Durchgang: beide sind klein, #429 wurde in drei Runden geprüft, ohne offenes **Wichtig**. Keine neue Eingabe, Berechtigung oder Verbindung nach außen. Offen und in #428 notiert: das Aufräumen lässt sich beim Beenden nicht abbrechen.

## Nachschau vor 0.1.2
31.12.2026, Stand 9214a2ee: Seit 0.1.1 kam nur #431 (Warten auf die Datenbank, wenn die Platte hängt; Aufräumen ohne lange Sperre und beim Beenden abbrechbar). Wartbarkeit und Sicherheit wurden im Review von #432 geprüft, kein Fund hielt das Release auf. Keine neue Eingabe, Berechtigung oder Verbindung nach außen. Das zu 0.1.1 genannte Aufräumen beim Beenden ist damit behoben; andere Schreiber warten beim Beenden noch (#422).

## Seit dem letzten Audit
Nummern des Berichts vom 28.12.2026. Abgelehnt wurde keiner der Funde.

- **Nr. 1, versteckte Dateien:** behoben. Anhören und Umzug nutzen die gemeinsame Regel (`internal/model/audio.go:23`, `internal/files/scan/heard.go:35`, `internal/services/albumcare/move.go:464`).
- **Nr. 2, Blättern:** behoben. Es gibt einen Baustein (`internal/web/paging.go`), er zeigt hinter dem Ende die letzte Seite. Die Wartung hat ein „zurück“.
- **Nr. 3, Papierkorb:** behoben. Die Gesundheit benutzt das Zählen des Papierkorbs (`internal/services/health/measure.go:136`).
- **Nr. 4, `ARCHITECTURE.md`:** behoben. Die Sätze zu Sperren, Schreiber, Programmstart und Plugins sind berichtigt, der Weg von `services/fetch` zu `crypto` steht da.
- **Nr. 5, technische Tags:** behoben. Verlauf und Herkunft benutzen dieselbe Regel (`internal/web/origin.go:38`).
- **Nr. 6, Zusammenbau und Größengrenze:** behoben. Es gibt eine Tabelle der Warteschlangen (`cmd/kontor/queues.go`), die Hauptdatei hat 382 statt 800 Zeilen, das Ändern von Musik und das Einlesen sind geteilt. An der Grenze stehen jetzt die gemeinsamen Begriffe (Fund 4), und die Hauptfunktion des Programms hat wieder 79 von 80 Zeilen.
- **Nr. 7, kleine Abläufe:** weitgehend behoben. Gemeinsam sind jetzt gemerkte Antworten, Regeln laden und speichern, einmal Ausrechnen, die Suche im Eingang, ähnliche Künstler, das Zurücknehmen und der Aufruf fremder Programme. Beim Fortschritt blieb ein Rest (Fund 15).
- **Nr. 8, fremde Dienste und Listen aus der Datenbank:** behoben. Alle sieben genannten Anbindungen benutzen den gemeinsamen Baustein, das Lesen aus der Datenbank läuft über einen (`internal/repos/rows.go:15-21`). Vier damals nicht genannte Anbindungen stehen in Fund 10.
- **Nr. 9, beschreibbare Bibliothek:** behoben. Das merkt sich der Baustein für Änderungen (`internal/services/change/writable.go`).
- **Nr. 10, zu große Bausteine:** behoben. Die Musikbibliothek hat noch 34 Dateien mit rund 5.600 Zeilen statt 50 mit rund 10.600. Läufe über viele Alben und Originale sind eigene Dienste, zwei Entscheidungen zogen aus der Weboberfläche in die Dienste (`internal/services/health/order.go`, `internal/services/lyrics/manytask.go`).

Neu sind alle Funde außer den Resten in 10 und 15. Fund 7 wurde durch das neue Bearbeiten und durch #397 größer.
