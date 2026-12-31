# Code-Audit Kontor, 31.12.2026, Stand cd03ac12

## Urteil
Kontor ist wartbar, und kein Fund gefährdet Musik oder Hörbücher. Seit dem letzten Audit kamen rund 14.000 Zeilen dazu, darunter die Seite „Konzerte“; die Ordnung hat gehalten, die alten Funde sind bis auf kleine Reste behoben. Es bleibt das Muster vom letzten Mal: Gemeinsame Bausteine gibt es, aber ältere Stellen zogen nicht alle um, und neue Dienste kopieren Abläufe, die sich schon verschieden verhalten. Für den Nutzer spürbar sind die Funde 1 bis 3.

## Kennzahlen
| | letztes Audit | jetzt |
|---|---|---|
| Quelldateien | 1446 | 1532 |
| Einträge in der Bestandsliste | 0 | 0 |
| größte Datei (Zeilen) | 800 | 800 (ein Test; größte Programmdatei 686, vorher 798) |
| längste Funktion (Zeilen) | 80 | 80 (der Zusammenbau, vorher 79) |

Gezählt wie im letzten Audit. Zwei Prüfer haben je einen Bereich gelesen, manches nur in Stichproben. Die Tests liefen dabei nicht.

## Funde
Auswahl (Eigentümer, 31.12.2026): alle 16. Plan und Stand: Issue #443.
### 1. Konzerte der meistgehörten Künstler hängen unbemerkt an „Entdecken“.
Behoben: #446

- **Was ist:** Die Seite „Konzerte“ sucht für beobachtete und für die 50 meistgehörten Künstler. Die Hörzahlen aus Navidrome liest aber nur der Lauf für „Entdecken“. Steht `discover: false`, läuft er nie. Dann fehlen die meistgehörten Künstler ganz, oder es gelten für immer die alten Zahlen. Die Seite für Konzerte läuft trotzdem weiter. Die Beispielkonfiguration deutet den Zusammenhang nur in einer Klammer an.
- **Was es kostet:** Wer „Entdecken“ ausschaltet, bekommt weniger oder veraltete Konzerte, ohne Hinweis. Wer „Entdecken“ ändert, ändert ungewollt auch die Konzerte.
- **Vorschlag:** Das Lesen der Hörzahlen wird ein eigener kleiner Schritt, den beide Läufe benutzen. Er läuft, sobald Navidrome eingerichtet ist und einer der beiden an ist.
- **Aufwand:** klein. **Risiko:** gering. Ein Test für „Entdecken aus, Konzerte an“ gehört dazu.
- **Beleg:** Einziges Lesen `internal/services/discover/discover.go:128-145`; kein Lauf ohne Quellen `internal/services/discover/discover.go:88-94`; Navidrome nur bei eingeschaltetem „Entdecken“ `cmd/kontor/wireoutside.go:123-143`; Nutzung `internal/services/concerts/artists.go:59-83`; Hinweis `kontor.example.yaml:273-275`.

### 2. Lange Listen enden auf drei Seiten nach 200 Einträgen, ohne Weiterblättern.
Behoben: #447

- **Was ist:** Für lange Listen gibt es einen Baustein zum Blättern, und `ARCHITECTURE.md` schreibt ihn vor. Die geänderten MusicBrainz-Einträge, „Neues“ mit „Angekündigt“ und die Ordneransicht (fremde Dateien, leere Ordner) schneiden stattdessen nach 200 ab und nennen nur die Zahl der übrigen.
- **Was es kostet:** An den 201. Eintrag kommt man auf diesen Seiten erst, wenn vordere erledigt oder ausgeblendet sind. Wer eine neue Liste baut, findet zwei Vorbilder.
- **Vorschlag:** Diese Seiten auf den Baustein umstellen. Die Probeläufe der Regeln schneiden ebenso ab, dürfen aber so bleiben: Sie zeigen nur eine Vorschau.
- **Aufwand:** klein. **Risiko:** gering.
- **Beleg:** `internal/web/revised.go:49`, `internal/web/news.go:19` und `:63-66`, `internal/web/folders.go:75-79`; Baustein `internal/web/paging.go:57`, Regel `ARCHITECTURE.md:171`; Probeläufe `internal/web/rules.go:168`, `internal/web/artistrules.go:25`.

### 3. Schnellsuche und Player fragen den Server noch auf eigene Weise.
Behoben: #449

- **Was ist:** Rest des alten Funds 1. Der gemeinsame Abruf bricht nach 20 Sekunden ab und erkennt eine Abmeldung. Die Schnellsuche und zwei Stellen im Player rufen selbst ab, ohne Zeitgrenze. Ist man abgemeldet, sagt die Schnellsuche „Die Suche antwortet nicht“. Antwortet der Server nicht, bleibt der Knopf zum Laden einer Titelliste gesperrt, bis der Browser selbst aufgibt. Die Suche beim Tippen nutzt den gemeinsamen Abruf, hat aber eigene Wartezeiten.
- **Was es kostet:** Eine neue Regel für Störungen muss an mehreren Stellen eingebaut werden.
- **Vorschlag:** Schnellsuche und Titelliste auf den gemeinsamen Abruf stellen. Die Nachfrage, warum ein Titel nicht spielt, braucht nur die Zeitgrenze.
- **Aufwand:** klein. **Risiko:** gering. Für die Schnellsuche gibt es Browsertests; einer für „abgemeldet“ gehört dazu.
- **Beleg:** `internal/web/static/quick.js:64`, `internal/web/static/player.js:311` und `:393`, `internal/web/static/typing.js:121` und `:156`; gemeinsam `internal/web/static/live.js:11-20`.

### 4. „Einen fremden Dienst der Reihe nach fragen“ ist sechsmal gebaut.
Behoben: #452. Mit eigener Schleife bleiben der Abgleich mit MusicBrainz (`library/revised.go`) und die Suche des Eingangs (`inbox/waiting.go`): Ihre Grenzen und Meldungen bräuchten im Baustein eigene Schalter.

- **Was ist:** Einen nach dem anderen fragen, nach mehreren Fehlschlägen hintereinander aufhören, Fehlschläge später wiederholen: Das steht je eigens in Entdecken, Konzerten, Hörbuchreihen, Beobachten, beim Abgleich mit MusicBrainz und im Eingang. Entdecken und Konzerte haben auch die Auswahl der Fälligen fast wortgleich. Sie weichen schon voneinander ab: Antwortet eine Quelle und scheitert danach nur die letzte Frage, gilt sie bei Entdecken als in Ordnung, bei Konzerten als gestört.
- **Was es kostet:** Jede neue Quelle bringt eine weitere Kopie. Eine Verbesserung bei Störungen muss an sechs Stellen geschehen.
- **Vorschlag:** Ein gemeinsamer Baustein für Auswahl, Schleife und Abbruch. Zuerst ziehen Entdecken und Konzerte um, die anderen nur, wo es ohne Verrenkung passt. Vorher entscheiden, wann eine Quelle als gestört gilt.
- **Aufwand:** mittel. **Risiko:** gering bis mittel, weil sich die Meldung bei einem der beiden ändert.
- **Beleg:** `internal/services/discover/discover.go:181-240`, `internal/services/concerts/ask.go:25-111` und `:146-181`, `internal/services/volumes/volumes.go:302-338`, `internal/services/watch/watch.go:205-235`, `internal/services/library/revised.go:41-61`, `internal/services/inbox/waiting.go:38-55`.

### 5. Der Zusammenbau des Programms ist wieder voll.
Behoben: #460. Der Dienst „Konzerte“ steht weiter an mehreren Stellen; das zusammenzuziehen brauchte ein Register.

- **Was ist:** Die Funktion, die alle Teile verbindet, hat 80 von 80 erlaubten Zeilen; beim letzten Audit waren es 79. Der Aufbau des Eingangs bekommt zwölf einzelne Angaben. Einige Schritte müssen in fester Reihenfolge stehen, was nur Kommentare sagen.
- **Was es kostet:** Die nächste Zeile dort erzwingt ein Aufteilen mitten in anderer Arbeit. Ein Dienst wie „Konzerte“ musste an sechs Stellen in vier Dateien eingetragen werden.
- **Vorschlag:** Die gemeinsam benutzten Teile (Datenbank, Einstellungen, Ordner, fremde Dienste) in einem Wert bündeln und den Aufbau nach Themen teilen: Musik, Hörbücher, Suche draußen.
- **Aufwand:** klein bis mittel. **Risiko:** gering. Der Compiler prüft das meiste, die Reihenfolge nicht.
- **Beleg:** `cmd/kontor/wire.go:196-275`, `cmd/kontor/wire.go:281`; Reihenfolge `cmd/kontor/wire.go:269-272`, `cmd/kontor/wirebooks.go:96`; Konzerte `cmd/kontor/wire.go:141` und `:391`, `cmd/kontor/wireoutside.go:153-162`, `cmd/kontor/queues.go:76`, `cmd/kontor/jobs.go:173`, `cmd/kontor/main.go:201`.

### 6. Der Eingang merkt sich den Zustand eines Ordners als englischen Satz.
Behoben: #458

- **Was ist:** Warum ein Ordner nicht weiterkommt, steht als Text in der Datenbank, etwa „a tag would be lost: Datei/Tag“. An Anfang oder genauem Wortlaut erkennt Kontor später, was los ist, und entscheidet danach, zum Beispiel ob es neu sucht.
- **Was es kostet:** Wer einen dieser Sätze umformuliert, ändert das Verhalten. Schon gespeicherte Ordner werden dann nicht mehr erkannt. Der Compiler meldet nichts.
- **Vorschlag:** Art, Datei und Zusatz in eigenen Feldern speichern und die vorhandenen Texte einmalig umwandeln. Der freie Text bleibt nur für unbekannte Fehler.
- **Aufwand:** mittel, mit Umstellung der Datenbank. **Risiko:** mittel. Erst einen Test, der jede Art speichert und wieder liest.
- **Beleg:** Erkennen `internal/services/inbox/auto.go:263-270`, `internal/services/inbox/odd.go:25-31`, `internal/services/inbox/shut.go:19-25`, `internal/services/inbox/unfit.go:15-53`, `internal/services/inbox/waiting.go:80`, `internal/services/inbox/watch.go:305`; Speichern `internal/services/inbox/auto.go:298-314`.

### 7. Der Lauf über viele Alben und der über viele Hörbücher sind zwei Fassungen desselben Ablaufs.
Behoben: #455. Geteilt ist die Schleife. Das Überspringen nach einem Neustart bleibt getrennt: Ein Album kann mehrere Stücke eines Laufs haben, deshalb lesen beide zu verschiedenen Zeiten nach.

- **Was ist:** Beide prüfen vor jedem Stück, ob geschrieben werden darf, zählen Erledigtes und Ausgelassenes und überspringen nach einem Neustart, was der Lauf schon getan hat. Sogar der Kommentar zur Schreibprüfung ist derselbe. Die Hörbücher lesen dafür bei jedem Buch die Änderungen des Laufs neu, die Alben nur einmal.
- **Was es kostet:** Eine neue Sicherung im Ablauf muss an beiden Stellen bedacht werden. Wird eine vergessen, verhalten sich Musik und Hörbücher verschieden.
- **Vorschlag:** Nur Schleife und Überspringen teilen. Anzeige und Gründe fürs Auslassen bleiben getrennt, sie unterscheiden sich zu Recht.
- **Aufwand:** mittel. **Risiko:** mittel, weil hier Dateien geändert werden. Die Tests für Abbruch und Neustart müssen vorher beide Fassungen abdecken.
- **Beleg:** `internal/services/albumcare/many_run.go:313-333`, `internal/services/bookcare/fix.go` (Funktion `all`); Überspringen `internal/services/albumcare/run_kept.go` (`madeBy`, `unless`), `internal/services/bookcare/restart.go` (`unlessPut`).

### 8. Aufträge, die auf den Eingang warten, leihen sich das Innere der Wiederholungen.
Behoben: #456

- **Was ist:** Eine Vorschau, die auf MusicBrainz wartet, und ein Auftrag, der auf den nicht eingehängten Eingang wartet, sind zwei Mechanismen. Der zweite benutzt Speicher und Sperre des ersten und setzt dessen Merker „eine Wiederholung läuft“ selbst. Wie ein gespeicherter Auftrag wieder anläuft, steht dadurch zweimal da.
- **Was es kostet:** Wer an den Wiederholungen arbeitet, muss den anderen Mechanismus kennen. Ein neues Feld am Auftrag braucht an beiden Stellen Aufmerksamkeit.
- **Vorschlag:** Speicher und Sperre bekommen einen eigenen, neutralen Platz. Das Wiederanlaufen wird eine Funktion für Neustart und Rückkehr des Eingangs.
- **Aufwand:** klein. **Risiko:** gering bis mittel wegen der Sperren.
- **Beleg:** `internal/services/inbox/parked.go:28-30`, `:41-44` und Funktion `requeue`; `internal/services/inbox/retry.go` (`retries`, `journalOfRetries`); zweites Anlaufen `internal/services/inbox/restart.go:93-107`.

### 9. „Nach dem Formular weiter“ ist noch 19-mal ausgeschrieben.
Behoben: #451. Die Fassung der Buchdaten (`toData`) bleibt: Ein unbekannter Fehler führt dort zum Buch zurück, und die Adresse hat einen Anker.

- **Was ist:** Rest des alten Funds 15. „Bei einem Fehler melden, sonst zur Seite führen“ gibt es als gemeinsame Funktion, viele Stellen nutzen sie. 19 weitere schreiben denselben Block von Hand. Auch „bekannter Grund: auf der Seite erklären“ hat eine gemeinsame Funktion und daneben zwei eigene Fassungen.
- **Was es kostet:** Jede Änderung an diesem Schritt trifft nur einen Teil der Formulare, und neue Seiten übernehmen die lange Form.
- **Vorschlag:** Die 19 Stellen ersetzen. Von den beiden eigenen Fassungen passt die der Originale direkt; die der Buchdaten behandelt Fehler anders und braucht einen Parameter.
- **Aufwand:** klein. **Risiko:** sehr gering.
- **Beleg:** gemeinsam `internal/web/artists.go:322` und `internal/web/bookfix.go:282`; von Hand zum Beispiel `internal/web/inbox.go:217`, `:235`, `:298`, `:311` und `:371`, `internal/web/pairing.go:90` und `:149`, `internal/web/revised.go:69` und `:77`, `internal/web/compare.go:99`, `internal/web/tokens.go:74`; eigene Fassungen `internal/web/originals.go:211`, `internal/web/bookdata.go:128`.

### 10. Namen von Formularfeldern und Adressen stehen teils als Konstante, teils als Text da.
Behoben: #451

- **Was ist:** Das Feld für die Nummer einer Änderung hat zwei Konstanten und wird meist trotzdem als Text geschrieben. Das Feld für den Ordner hat eine Konstante und steht daneben oft als Text. Das Bestätigungsfeld hat keine. Die Adresse des Eingangs steht 41-mal als Text. Auch die Vorsilbe „war.“ hat zwei Konstanten.
- **Was es kostet:** Wer ein Feld oder eine Adresse umbenennt, muss nach Text suchen, und der Compiler meldet eine vergessene Stelle nicht.
- **Vorschlag:** Je Begriff eine Konstante, die doppelten zusammenlegen, die Texte ersetzen.
- **Aufwand:** klein. **Risiko:** sehr gering.
- **Beleg:** `internal/web/inbox.go:68` und `internal/web/twice.go:25` (beide „change“), als Text `internal/web/edit.go:109`, `internal/web/many.go:192`, `internal/web/pictures.go:355`; `internal/web/entry.go:23`, als Text `internal/web/inbox.go:217` und `:361`; „confirm“ `internal/web/arrival.go:174`, `internal/web/history.go:240`; „war.“ `internal/web/many.go:26`, `internal/web/bookform.go:21`; Eingang `internal/web/activitytexts.go:48-68`.

### 11. „Zu viele Anfragen“ meldet jede Anbindung mit einem eigenen Fehler.
Behoben: #459

- **Was ist:** Acht Anbindungen an fremde Dienste legen denselben Fehler je selbst an. Wer mehrere Dienste nutzt, muss sie einzeln aufzählen. Audible und Audnexus haben außerdem dieselbe Funktion zum Säubern von Personennamen, und das Muster einer MusicBrainz-Nummer steht zweimal da.
- **Was es kostet:** Bei einem neuen Dienst wird die Aufzählung leicht vergessen. Dann nennt die Seite einen falschen Grund, ohne dass etwas fehlschlägt.
- **Vorschlag:** Ein gemeinsamer Fehler neben dem vorhandenen für abgelehnte Schlüssel; die Dienste fragen nur noch danach. MusicBrainz behält seinen eigenen, weil dieser auch „kaputt“ und „nicht erreichbar“ umfasst.
- **Aufwand:** klein bis mittel. **Risiko:** gering. Der Wortlaut muss gleich bleiben, weil die Seiten Fehler daran erkennen.
- **Beleg:** `internal/drivers/audible/audible.go:51`, `audnexus/audnexus.go:45`, `coverart/coverart.go:65`, `deezer/deezer.go:43`, `discogs/discogs.go:38`, `lastfm/lastfm.go:43`, `listenbrainz/listenbrainz.go:35`, `ticketmaster/ticketmaster.go:41`; Aufzählung `internal/services/books/data.go:101`; Wortlaut `internal/web/plain.go:233`; Nummer `internal/drivers/acoustid/acoustid.go:186`, `internal/drivers/musicbrainz/musicbrainz.go:53`.

### 12. Die übrigen Seitenvorlagen haben weiter sehr lange Zeilen, und eine Kachel steht dreimal da.
Behoben: #457

- **Was ist:** Rest des alten Funds 16. Der Eingang ist zerlegt. Sonst sind noch 13 Zeilen länger als 600 Zeichen (vorher 18), die längste hat 1.323 (vorher 1.304). Die Knöpfe „Holen“ und „Ausblenden“ zu einem fehlenden Album stehen fast gleich in „Neues“, „Entdecken“ und der Diskografie. Adressen zu MusicBrainz sind in rund zehn Vorlagen und drei Go-Dateien der Weboberfläche fest eingetragen.
- **Was es kostet:** Änderungen an derselben Zeile stoßen zusammen, und jede Änderung an den Knöpfen ist dreimal nötig.
- **Vorschlag:** Beim Plan bleiben, Vorlagen beim nächsten Anfassen zu zerlegen, und mit den Knöpfen als gemeinsamem Teil beginnen. Für MusicBrainz eine Funktion, die aus Art und Nummer die Adresse macht.
- **Aufwand:** mittel, in kleinen Schritten möglich. **Risiko:** gering bis mittel, weil Leerraum das Aussehen ändern kann; Vorher-nachher-Bilder nötig.
- **Beleg:** `internal/web/templates/album.html:8` und `:17`; Knöpfe `internal/web/templates/blocks.html:33`, `entdecken.html:31`, `diskografie.html:25`; Adressen `internal/web/inboxnext.go:70`, `internal/web/apidiscover.go:47-48`, `internal/web/templates/album.html:54` und `:61`.

### 13. Regeln in den Einstellungen lesen ist dreimal gebaut.
Behoben: #445

- **Was ist:** Pfadregeln, Tag-Regeln und Künstlernamen werden mit demselben Ablauf gelesen, der dreimal ausgeschrieben ist. Welche Ordner einer Sicherung nicht in die Quere kommen dürfen, steht in zwei Listen, und nur eine nennt den Ordner der Künstlerbilder.
- **Was es kostet:** Ein vierter Abschnitt kopiert den Ablauf erneut. Ein neuer Ordner muss in beide Listen.
- **Vorschlag:** Eine gemeinsame Lesefunktion und eine gemeinsame Grundliste der Ordner. Dabei klären, ob der Unterschied bei den Künstlerbildern gewollt ist.
- **Aufwand:** klein. **Risiko:** gering.
- **Beleg:** `internal/settings/settings.go:209-237`, `internal/settings/artists.go:139-152`; Ordner `internal/settings/backup.go:46-51` und `:128-137`.

### 14. Einige kleine Doppelungen.
Behoben: #453

- **Was es kostet:** Jede Stelle ist klein, wird aber zur Vorlage für die nächste Kopie.
- **Vorschlag:** Mitnehmen, wenn die Stelle ohnehin geändert wird. **Aufwand:** je klein. **Risiko:** gering.
- **API-Suche:** Sie liest ihre Anfrage selbst statt über die gemeinsame Funktion und hat eine andere Größengrenze, die erhalten bleiben muss. `internal/web/apidata.go:218-223`, gemeinsam `internal/web/apichange.go:205`.
- **Seitenzahl in Verlauf und Papierkorb:** derselbe Block zweimal. `internal/web/history.go:58-61`, `internal/web/trash.go:58-61`.
- **Ausblenden und wieder einblenden:** weiterhin dreimal fast gleich, inzwischen sehr kurz; das kann so bleiben. `internal/web/fakes.go:17-26`, `internal/web/heard.go:17-26`, `internal/web/lossy.go:35-44`.
- **Wartungshinweise:** dreimal derselbe Durchgang. `internal/checks/hints.go:63-83`, `internal/checks/sound.go:252-260`.

### 15. Vier Funktionen benutzt nur noch der Test.
Behoben: #453, außer dem Einlesen (`library.Scan`), das viele Tests anderer Pakete brauchen.

- **Was ist:** Alben eines Ordners zählen, geschützte Felder lesen, die Bibliothek einlesen und eine Einzelvorschau planen haben je eine Funktion, die das Programm nicht mehr aufruft. Es benutzt jeweils eine andere. Außerdem liefert die Suche nach Neuem zwei Ergebnisse, die niemand liest.
- **Was es kostet:** Wer den Code liest, hält sie für benutzt.
- **Vorschlag:** „Geschützte Felder lesen“ streichen und die zwei Tests umstellen, ebenso die zwei Ergebnisse. Die anderen drei sind kurze Hüllen und können als Testhilfen umziehen. Beim Einlesen hängen viele Tests daran, dort lohnt es am wenigsten.
- **Aufwand:** klein. **Risiko:** sehr gering.
- **Beleg:** `internal/match/albums.go:24`, `internal/services/library/kept.go:25` (nur `internal/services/library/compare_test.go:274` und `internal/services/library/kept_test.go:32`), `internal/services/library/library.go:73`, `internal/services/prepare/planner.go:124`; ungelesene Ergebnisse `internal/services/watch/news.go:176`.

### 16. Die Themenliste in `ARCHITECTURE.md` nennt „Konzerte“ nicht.
Behoben: mit diesem Bericht

Der Dienst hat dort eine eigene Zeile, fehlt aber in der Aufzählung aller Themen. Wer nur die Übersicht liest, übersieht ihn. Vorschlag: das Wort ergänzen. Aufwand sehr klein, kein Risiko. Beleg: `ARCHITECTURE.md:22`, eigene Zeile `ARCHITECTURE.md:31`.

## Sicherheit
Sicherheitsaudit am 31.12.2026, Stand cd03ac12. Geprüft wurden alle Eingänge und ihre Berechtigung, Anmeldung und Abmeldung, HTTP-API und Tokens samt den neuen Schreibwegen, die Konzerte mit ihren Quellen, der Umgang mit Schlüssel und Ort, Ausgabe fremder Texte, Hochladen samt ZIP, Zurückspielen der Datenbank, die Änderungen am Fork von TagLib, der Workflow sowie bekannte Lücken in den Go-Modulen und den Paketen des Basis-Images. Geprüft wurde am Code und an einer lokalen Instanz mit erfundenen Daten. Nicht geprüft wurden ein Image von diesem Stand, die Skripte in einem echten Browser, ein echter Anmeldeanbieter, echte fremde Dienste, die Plugins selbst und Überlast durch viele Verbindungen.

## Seit dem letzten Audit
Nummern des Berichts vom 29.12.2026. Abgelehnt wurde keiner der Funde.

- **Nr. 1, Fortschrittsbalken:** behoben. Rest bei Schnellsuche und Player (Fund 3).
- **Nr. 2, laufende Arbeiten in Seite und API:** behoben, beide lesen dieselbe Sammlung.
- **Nr. 3, Fehler ohne verständlichen Satz:** behoben. Ein Test durchsucht jetzt den Quelltext (`internal/web/plain_source_test.go`).
- **Nr. 4, volle Datei der Begriffe:** behoben, `internal/model/model.go` hat 541 Zeilen.
- **Nr. 5, Fortschritt an abgeschriebenen Namen:** behoben, er steht in der Tabelle der Beschriftungen.
- **Nr. 6, Buchdateien wie bekannt:** behoben, eine gemeinsame Prüfung (`internal/services/bookcare/move.go`).
- **Nr. 7, Felder eines Hörbuchs:** in `books` behoben, eine Tabelle für Formular, Vergleich und Übernahme (`internal/services/books/fields.go:47-61`). Den Teil in `internal/plan` habe ich nicht geprüft.
- **Nr. 8, Läufe bei Klick und Neustart:** behoben (`tasksOf` in `internal/services/bookcare/restart.go`).
- **Nr. 9, eingerichtete Dienste:** behoben. Die festen Adressen stehen weiter in einer Tabelle (`cmd/kontor/outside.go`).
- **Nr. 10, selbst gebaute Anfragen:** behoben. Navidrome und MusicBrainz nutzen den gemeinsamen Baustein, die Bilder dessen Lesen. Die Meldungen bleiben wie vereinbart eigenständig.
- **Nr. 11, Tabelle leeren und füllen:** behoben (`internal/repos/replace.go`).
- **Nr. 12, Auftrag Feld für Feld kopiert:** behoben (`previewWish` und `wish` im Eingang).
- **Nr. 13, gezeigte Vorschau schreiben:** behoben. Das Schreiben ist eine Funktion (`internal/services/library/edit.go:446`). Die kurze Prüfung beim Klick, ob die Vorschau noch gilt, steht weiter dreimal da; das ist kein eigener Fund.
- **Nr. 14, Rahmen der Messungen:** behoben (`measureEach`).
- **Nr. 15, kleine Abläufe:** weitgehend behoben. Rest in Fund 9 und beim Ausblenden (Fund 14).
- **Nr. 16, lange Zeilen in Vorlagen:** für den Eingang behoben, Rest in Fund 12.
- **Nr. 17, irreführende Namen:** behoben.
