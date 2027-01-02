# Code-Audit Kontor, 01.01.2027, Stand a88eed5e

Zwei Prüfer haben je einen Teil gelesen: Teil A das Programm, die Seiten, Texte und Einstellungen (Funde 1 bis 8), Teil B die Dienste, Datenbank, Dateien, Anbindungen und Rechenteile (Funde 9 bis 16).

## Urteil
**Teil A:** Dieser Teil ist wartbar, und kein Fund gefährdet Musik oder Hörbücher. Er ist besser als beim letzten Audit: Die geprüften alten Funde sind behoben, der Zusammenbau des Programms hat wieder Luft, und eine Suche nach ungenutztem Code fand nur eine bekannte Funktion. Die Einstellungsseite hält die Schichten ein und verwaltet das Vorgemerkte an einer Stelle. Schwächer sind die Ränder der drei neuen Seiten: ein Link führt ins Leere, Fehler in den Einstellungen werden am Wortlaut erkannt, und der Pfad-Baukasten ist fast so groß wie erlaubt. Vor dem Release 0.2 sollten die Funde 1 und 2 behoben sein.

**Teil B:** Dieser Teil ist wartbar, und das Release muss auf keinen Fund warten. Gegenüber dem letzten Audit ist er besser: Die alten Funde sind hier bis auf eine bewusst behaltene Hilfsfunktion behoben, und die gemeinsamen Bausteine werden benutzt. Die neuen Teile sind klar geschnitten und haben Tests. Das alte Muster ist aber noch da: Neues baut manches nach, das es schon gibt, und die Fassungen verhalten sich bereits verschieden (Funde 9 bis 12).

## Kennzahlen
| | letztes Audit | jetzt |
|---|---|---|
| Dateien (nach der Strukturprüfung) | nicht so gezählt | 1624 |
| Einträge in der Bestandsliste | 0 | 0 |
| größte Datei (Zeilen) | 800 (ein Test; größte Programmdatei 686) | 800 (derselbe Test; größte Programmdatei 736, der Pfad-Baukasten) |
| längste Funktion (Zeilen) | 80 | 79 (ein Test; längste im Programm 71) |

Die neuen Teile sind ganz gelesen, ältere nur in Stichproben. Die Tests liefen dabei nicht.

## Funde
Auswahl (Eigentümer, 01.01.2027): alle Nummern vor 0.2. Plan und Stand: Issue #435.

### 1. Der Knopf zu den API-Tokens in den Einstellungen führt ins Leere.
Behoben: #483

- **Was ist:** Unter „Einstellungen“, „Anmeldung“ zeigt der Knopf auf `/zugang`. Die Seite liegt aber unter `/wartung/zugang`; der Nutzer bekommt „nicht gefunden“. Die Ursache ist allgemein: Im Programm stehen Adressen als benannte Werte, in den Seitenvorlagen und Skripten noch einmal als Text. Nichts vergleicht beide.
- **Was es kostet:** Wer eine Seite verschiebt, muss alle Vorlagen von Hand durchsuchen. Eine vergessene Stelle fällt erst beim Klicken auf.
- **Vorschlag:** Den Link berichtigen und einen Test ergänzen, der jede feste Adresse der Vorlagen und Skripte gegen die vorhandenen Seiten prüft.
- **Aufwand:** klein. **Risiko:** sehr gering.
- **Beleg:** `internal/web/templates/einstellungen.html:28`, richtig `internal/web/tokens.go:11` und `internal/web/web.go:91`; weitere feste Adressen `internal/web/static/restart.js:14`, `internal/web/static/nachschub.js:24`, `internal/web/templates/plugins.html:5`.

### 2. Landing Page und Release-Anleitung kennen die neuen Seiten nicht.
- **Was ist:** Die Landing Page sagt, die Regeln stünden in `kontor.yaml`, und lässt beim Einrichten die Datei ändern und neu starten. Einstellungsseite, Pfad-Baukasten und Plugin-Seite fehlen. Die Bilder sind vom 30.12., der Baukasten vom 01.01. Die Release-Anleitung nennt für die Landing Page nur Änderungsliste und Versionsnummer.
- **Was es kostet:** Die Seite beschreibt nach 0.2 eine ältere Bedienung, und bei jedem Release kann das wieder passieren.
- **Vorschlag:** Texte und Bilder vor 0.2 nachziehen und den Schritt in `RELEASE.md` aufnehmen.
- **Aufwand:** klein. **Risiko:** keines für das Programm.
- **Beleg:** `docs/index.html` (Abschnitte „Path rules“ und „Install“), `docs/shots/rules-de.webp`, `RELEASE.md` Schritt 3, Bildliste `demo/shots.json`.

### 3. Welches Feld der Einstellungen falsch ist, erkennt die Seite am englischen Fehlertext.
Behoben: #496

- **Was ist:** Die Prüfung liefert nur einen Satz. Die Seite vergleicht dessen Anfang mit dem Namen des Felds und markiert es dann rot. Bei mehreren Fehlern passt das nicht, und kein Feld wird markiert: falsche Uhrzeiten, die beiden Fristen für Antworten, ineinander liegende Ordner, unvollständige Angaben zu Ort oder Anmeldedienst und alle Fehler einer Hörbuch-Bibliothek. Den verständlichen Satz dazu sucht eine zweite Tabelle, wieder am Wortlaut. Dasselbe Muster wurde beim Eingang im letzten Audit behoben (dort Fund 6).
- **Was es kostet:** Wer einen Fehlertext umformuliert, ändert das Verhalten der Seite. Jede neue Einstellung braucht einen passenden Satzanfang.
- **Vorschlag:** Der Fehler nennt die betroffenen Felder und seine Art selbst; die Seite liest nur das.
- **Aufwand:** mittel. **Risiko:** gering. Der vorhandene Test prüft die Markierung nur für ein Feld; weitere Fälle gehören vorher dazu.
- **Beleg:** Erkennen `internal/web/setup.go:216`, Sätze `internal/web/plainsettings.go:7-57`; Texte ohne passenden Anfang `internal/settings/hours.go:33` und `:42`, `internal/settings/settings.go:454`, `:487-503` und `:559`, `internal/settings/concerts.go:66`, `internal/settings/oidc.go:14`; Test `internal/web/setup_test.go:140-145`.

### 4. Die Regelseiten behandeln ein überholtes Vormerken anders als die übrigen Einstellungen.
Behoben: #483, #499, #501

- **Was ist:** Wird `kontor.yaml` von Hand geändert und passt das Vorgemerkte nicht mehr dazu, verwerfen es die Einstellungsseiten und sagen das. Die Seiten für Pfadregeln, Tag-Regeln und Künstlernamen gehen einen eigenen Weg ohne diese Prüfung. Beim Vormerken erscheint dort nach dem Code eine allgemeine Fehlerseite; ausprobiert habe ich es nicht. Die Pfadregeln der Hörbücher nutzen wieder den ersten Weg. Kommentare und Namen sprechen außerdem noch vom Schreiben in die Datei, obwohl nur vorgemerkt wird.
- **Was es kostet:** Wer am Vormerken arbeitet, muss zwei Wege kennen und beide prüfen.
- **Vorschlag:** Alle vier Regelseiten fragen das Vorgemerkte über dieselbe Prüfung ab; Namen und Kommentare angleichen.
- **Aufwand:** klein bis mittel. **Risiko:** gering. Zuerst ein Test für diesen Fall auf den drei Seiten.
- **Beleg:** Prüfung `internal/web/setup.go:180`, `internal/web/bookrules.go:45` und `:73`; ohne sie `internal/web/rules.go:69` und `:100-125`, `internal/services/library/trial.go:107-129`; der nicht behandelte Fehler entsteht in `internal/services/setup/setup.go` (`StageSection`, `keep`); alte Kommentare `internal/web/rules.go:11` und `:97`, `internal/web/tagrules.go:10`, `internal/web/artistrules.go:10`.

### 5. Der Pfad-Baukasten ist ein Skript mit vielen Aufgaben, nahe an der Größengrenze.
Behoben: #495

- **Was ist:** Die Datei hat 736 von 800 erlaubten Zeilen, einen Tag nach ihrer Entstehung. Sie enthält die Änderung der Regeln, die Anzeige, die Sperre, die Anfragen an den Server, die Vorschläge beim Tippen und alle Knöpfe. Die 16 Abschnitte reichen einander alles über ein gemeinsames Objekt. Der Zustand besteht aus 14 Werten, mehrere davon Ja/Nein-Schalter, die nur in bestimmten Kombinationen gelten.
- **Was es kostet:** Die nächste größere Erweiterung erzwingt das Aufteilen mitten in anderer Arbeit. Wer einen Schalter ändert, muss die ganze Datei kennen.
- **Vorschlag:** An den vorhandenen Abschnitten in drei Dateien teilen: Regeln und Knöpfe, Anfrage und Sperre, Vorschläge. Die Schalter der Sperre zu einem benannten Zustand zusammenfassen.
- **Aufwand:** mittel. **Risiko:** gering bis mittel. 23 Browsertests decken das Verhalten ab.
- **Beleg:** `internal/web/static/pathbuilder.js:21-25` (Werte), Anlage des Zustands am Dateiende, Anfragen `:270-400`, Vorschläge `:420-525`; Tests `internal/web/builder_browser_test.go`.

### 6. Skripte, die etwas senden, haben keinen gemeinsamen Abruf.
Behoben: #495

- **Was ist:** Für das Lesen gibt es seit dem letzten Audit einen gemeinsamen Abruf mit Zeitgrenze, der eine Abmeldung erkennt. Er kann nicht senden. Baukasten, Albumauswahl und Eingang senden deshalb je auf eigene Art. Ist man abgemeldet, sagt der Baukasten „erreicht Kontor nicht“. Auswahl und Eingang haben keine Zeitgrenze.
- **Was es kostet:** Jede Regel für Störungen muss an mehreren Stellen eingebaut werden, und das nächste Skript kopiert eine davon.
- **Vorschlag:** Den gemeinsamen Abruf um das Senden erweitern und zuerst den Baukasten umstellen. Beim Eingang muss bleiben, dass nie zweimal gesendet wird.
- **Aufwand:** klein. **Risiko:** gering. Ein Browsertest „abgemeldet im Baukasten“ gehört dazu.
- **Beleg:** gemeinsam `internal/web/static/live.js:11-20`; eigen `internal/web/static/pathbuilder.js:281`, `internal/web/static/pick.js:76`, `internal/web/static/held.js:34`; Text `internal/i18n/de.yaml:894-895`.

### 7. Die Plugin-Seite ist nur halb umgezogen.
Behoben: #497

- **Was ist:** Sie liegt jetzt unter den Einstellungen. An/aus, Reihenfolge, Anmeldung und Felder der Plugins laufen aber weiter über die Adressen und die Datei der Seite „Holen“. Für die Selbsterneuerung liefert sie eine stets leere Liste laufender Downloads, nur weil das gemeinsame Skript sie erwartet.
- **Was es kostet:** Wer an der Plugin-Seite arbeitet, sucht in zwei Dateien und zwei Adressbereichen.
- **Vorschlag:** Die Plugin-Knöpfe ganz zur Plugin-Seite ziehen; das Skript kommt ohne die Liste aus.
- **Aufwand:** klein. **Risiko:** gering.
- **Beleg:** `internal/web/pluginpage.go:50-54` und `:120-123`, `internal/web/fetch.go` (`fetchPlugin`), `internal/web/templates/plugins.html:27-46`, `internal/web/static/nachschub.js:25-26`.

### 8. Einige kleine Doppelungen in den neuen Seiten.
Behoben: #496, #497

- **Was es kostet:** Jede Stelle ist klein, wird aber zur Vorlage für die nächste Kopie.
- **Vorschlag:** Je eine gemeinsame Funktion oder ein gemeinsamer Wert. **Aufwand:** je klein. **Risiko:** gering.
- **Passwort bestätigen:** Die Zuordnung von Fehler zu Meldung steht zweimal da und weicht schon ab: Bei zu vielen Versuchen antwortet die eine Seite mit dem Code für „zu viele Anfragen“, die andere mit dem für „nicht angemeldet“ (behoben: #497). `internal/web/setup.go:392-398`, `internal/web/pluginpage.go:138-143`.
- **Antwort an ein Skript:** Derselbe Block steht sechsmal da, obwohl die API eine Funktion dafür hat (behoben: #497). `internal/web/builder.go:93`, `fetch.go:53`, `inboxlive.go:61`, `pluginpage.go:118`, `scanstate.go:42`, `setup.go:414`; vorhanden `internal/web/api.go:124`.
- **Grund aus dem Fehlertext schneiden:** dreimal (behoben: #496). `internal/web/setup.go:269`, `bookrules.go:86`, `rules.go:136`.
- **Name des Schlüssels für den Anmeldedienst:** zweimal festgelegt, obwohl `ARCHITECTURE.md` dafür nur `wire.go` vorsieht (behoben: #496). `cmd/kontor/wire.go:68`, `internal/web/setup.go:212`.
- **Pfadregeln einer neuen Hörbuch-Bibliothek:** eine Kopie der Beispieldatei; kein Test hält beide gleich (behoben: #496). `internal/settings/fields.go:274`, `kontor.example.yaml:86-90`.

### 9. Ob eine Datei beschädigt ist, entscheidet Kontor je nach Stelle verschieden.
Behoben: #500, #506 (ein Hörbuch kommt jetzt herein, wenn einer Datei nur der letzte Moment fehlt)

- **Was ist:** Manche MP3 sagen nicht, wie lang sie sind, und enden mitten in einem Stück. Die nächtliche Prüfung hört dann das Ende ab: Ist es ausgeklungen, fehlt nur der letzte Moment, und die Datei gilt nicht als beschädigt. Soll ein Album ersetzt werden, wird dieselbe Bibliotheksdatei ohne dieses Abhören geprüft und gilt als abgeschnitten. Ihre Länge zählt dann beim Zuordnen der Titel nicht. Hörbücher haben eine dritte Regel: Schon eine Datei, der nur der letzte Moment fehlt, verhindert dort die Übernahme.
- **Was es kostet:** Dieselbe Datei gilt auf einer Seite als in Ordnung und auf der nächsten als beschädigt. Jede Verbesserung der Prüfung erreicht nur einen Teil der Stellen.
- **Vorschlag:** Das Urteil samt Abhören wird ein gemeinsamer Baustein; jede Stelle entscheidet nur noch, was sie daraus macht. Der Eigentümer entscheidet vorher, ob ein fehlender letzter Moment ein Hörbuch aufhalten soll. Dass neue Musikdateien gewarnt werden, ist Absicht und bleibt.
- **Aufwand:** mittel. **Risiko:** mittel, weil sich Urteile beim Ersetzen ändern. Tests gibt es für die nächtliche Prüfung; einer für das Ersetzen mit so einer Datei kommt zuerst.
- **Beleg:** mit Abhören `internal/services/library/sound.go:52`, `internal/services/library/ends.go:28`; ohne `internal/services/prepare/upgrade.go:81-89`; Hörbücher `internal/services/books/build.go:218-224`; Absicht bei neuen Dateien `internal/model/model.go:300`.

### 10. Das Ändern der Einstellungsdatei ist zweimal gebaut, mit verschiedenem Ergebnis.
Behoben: #493

- **Was ist:** Die Einstellungsseite und der Baukasten der Pfadregeln setzen Werte in `kontor.yaml` ein und erhalten dabei die Kommentare. Jeder hat dafür eigene Funktionen zum Suchen, Setzen und Löschen. Die Datei erlaubt es, einen Abschnitt zu benennen und an anderer Stelle darauf zu verweisen. Der Baukasten löst solche Verweise auf. Die Einstellungsseite tut das nicht: Ändert man dort die benannten Regeln einer Bibliothek, lehnt sie mit „the rules do not fit into kontor.yaml“ ab. Das zeigt die Probe.
- **Was es kostet:** Jede Regel für Kommentare, Verweise oder leere Abschnitte muss zweimal gebaut werden. Wer Verweise benutzt, bekommt eine Ablehnung ohne brauchbaren Grund.
- **Vorschlag:** Die Bearbeitung liegt nur noch in `settings`, samt dem Auflösen der Verweise; der Baukasten benutzt sie.
- **Aufwand:** mittel. **Risiko:** gering. Beide Seiten haben Tests; einer für Verweise auf der Einstellungsseite fehlt.
- **Beleg:** `internal/settings/patch.go:97-215`, `internal/settings/bookrules.go:69`; `internal/paths/section.go:142-254`; der Name des Abschnitts doppelt `internal/paths/section.go:23`, `internal/settings/save.go:21`.

### 11. Die Beispielalben zu den Pfadregeln werden auf zwei Wegen gewählt und bewertet.
Behoben: #492

- **Was ist:** Die Regelseite und der neue Baukasten zeigen je Art ein Beispielalbum. Die Regelseite wählt unter Alben, die mit den neuen Regeln einen Platz bekommen, der Baukasten unter denen, die mit den heutigen einen haben. Nur die Regelseite sagt, wenn der Zielordner schon vergeben ist. Dem Baukasten fehlt diese Warnung.
- **Was es kostet:** Zu denselben Regeln können zwei verschiedene Beispiele erscheinen, und im Baukasten sieht ein Zusammenstoß wie ein gutes Ergebnis aus. Eine neue Angabe zum Beispiel muss an vier Stellen eingetragen werden.
- **Vorschlag:** Eine Funktion macht aus Album und Regeln das Beispiel, mit der Warnung. Die Auswahl bleibt getrennt, wo der Baukasten schnell antworten muss; dann steht der Unterschied im Kommentar.
- **Aufwand:** klein bis mittel. **Risiko:** gering. Eigene Tests für den Baukasten habe ich im Dienst nicht gefunden; sie kommen zuerst.
- **Beleg:** `internal/services/library/example.go:74-103` und `:127`; `internal/services/library/builder.go:170`, `:196-231` und `:234-258`; Anzeige ohne Warnung `internal/web/templates/pathbuilder.html:24-26`.

### 12. Regeltexte kommen auf zwei Wegen in den Entwurf der Einstellungen, einer davon mit Lücke.
Behoben: #486

- **Was ist:** Beim Speichern prüft Kontor, ob der Text noch der ist, den man gesehen hat. Bei den Regeln der Hörbücher geschehen Prüfen und Übernehmen in einem Zug. Bei den Regeln der Musik, den Tag-Regeln und den Künstlernamen wird dazwischen kurz freigegeben. Speichern zwei Fenster genau gleichzeitig, kann eine Änderung unbemerkt verloren gehen.
- **Was es kostet:** Der Fall ist selten. Wer einen weiteren Abschnitt baut, findet aber zwei Vorbilder, und eines ist falsch.
- **Vorschlag:** Auch der erste Weg prüft und übernimmt in einem Zug. Weil sich damit Verhalten ändert, als Fehlerbehebung mit eigenem Test.
- **Aufwand:** klein. **Risiko:** gering, Tests für den Entwurf sind da.
- **Beleg:** `internal/services/setup/setup.go:233-262`; richtig `internal/services/setup/bookrules.go:35-60`.

### 13. Das Verschlüsseln gespeicherter Zugänge ist dreimal eingerichtet.
Behoben: #491

- **Was ist:** Die Schlüssel fremder Dienste, die Zugänge der Plugins und der Zugang zum Git-Server werden mit demselben Baustein verschlüsselt. Den Rest baut jeder Dienst selbst: den Hauptschlüssel prüfen, „fehlt“ melden, „mit anderem Schlüssel gespeichert“ erkennen. Nur die Plugins unterscheiden einen fehlenden von einem zu schwachen Schlüssel. Der Fehler „kein Schlüssel“ ist dreimal angelegt, mit zwei Wortlauten.
- **Was es kostet:** Ein vierter Zugang kopiert das wieder. Ein Wechsel des Hauptschlüssels müsste drei Stellen kennen.
- **Vorschlag:** Ein kleiner gemeinsamer Tresor mit den Zuständen „fehlt“, „zu schwach“, „passt nicht“ und einem Fehler. Was gespeichert wird und wo, bleibt beim Dienst.
- **Aufwand:** klein bis mittel. **Risiko:** mittel: Die Namen, unter denen verschlüsselt ist, dürfen sich nicht ändern, sonst sind gespeicherte Zugänge unlesbar. Ein Test mit vorhandenen Daten gehört dazu.
- **Beleg:** `internal/services/setup/ring.go:54-69`, `internal/services/setup/setup.go:38` und `:439`; `internal/services/supply/supply.go:41`, `:153` und `:196-228`; `internal/services/fetch/plugins.go:40`, `:58-68` und `:186-250`.

### 14. „Liegt dieser Ordner in jenem?“ ist vielfach gebaut, zweimal mit vertauschter Reihenfolge.
Behoben: #494

- **Was ist:** Zwei Funktionen heißen gleich und tun dasselbe, erwarten aber einmal zuerst den inneren und einmal zuerst den äußeren Ordner. Daneben gibt es weitere Fassungen und viele ausgeschriebene Stellen.
- **Was es kostet:** Wer Code von einem Dienst in den anderen übernimmt, bekommt die umgekehrte Antwort, und der Compiler merkt es nicht. Von dieser Frage hängt ab, ob ein Ordner verschoben oder ersetzt werden darf.
- **Vorschlag:** Eine Funktion in `model`, deren Name die Richtung sagt. Fassungen, die Groß- und Kleinschreibung gleichsetzen, bleiben getrennt und heißen anders.
- **Aufwand:** klein. **Risiko:** gering, wenn jede Stelle einzeln umgestellt wird.
- **Beleg:** `internal/services/prepare/replace.go:63` gegen `internal/services/bookcare/care.go:210`; weitere `internal/plan/move.go:95`, `internal/services/history/trash.go:563`, `internal/services/albumcare/twice.go:340` und `:347`, `internal/services/inbox/watch.go:441`.

### 15. Die Beschreibung des Aufbaus ist für die nächste Änderung zu dicht.
Behoben: #502

- **Was ist:** `ARCHITECTURE.md` hat rund 8.800 Wörter. Einzelne Tabellenfelder sind über 1.500 Zeichen lang, das längste hat 2.261, und enthalten Abläufe und Sonderfälle statt der einen Aufgabe, die die Spalte verspricht.
- **Was es kostet:** Jede neue Sitzung liest das vor ihrer ersten Änderung. Was ein Dienst tut, ist schwer zu finden, und zwei Änderungen am selben Dienst stoßen in einer Zeile zusammen.
- **Vorschlag:** In der Tabelle bleiben ein bis zwei Sätze je Baustein. Die Abläufe ziehen in den Kopfkommentar des jeweiligen Pakets, wo viele schon stehen.
- **Aufwand:** mittel, je Dienst einzeln möglich. **Risiko:** keins für das Programm; die Regeln im Abschnitt „Layers“ bleiben unverändert.
- **Beleg:** `ARCHITECTURE.md:21`, `:25`, `:26`, `:27`.

### 16. Einige kleine Doppelungen und eine offene Stelle.
Behoben: #494, #498

- **Was es kostet:** Jede ist klein, wird aber zur Vorlage für die nächste Kopie.
- **Arbeit im Hintergrund:** Das Holen von Musik und das Holen der Plugins starten und beenden ihre Arbeit mit demselben abgeschriebenen Block (behoben: #498). `internal/services/fetch/fetch.go:171-181`, `internal/services/supply/supply.go:186-196`.
- **Dateien eines Ordners mit Prüfsumme:** zweimal dieselbe Funktion (behoben: #494). `internal/services/prepare/replace.go:79`, `internal/services/albumcare/twice_run.go:204`.
- **Innere Teile von außen erreichbar:** Drei Dienste legen ihre Bestandteile offen, darunter den Hauptschlüssel und den Speicher der Zugänge; fünf andere halten sie verborgen. Ich habe keine Stelle gefunden, die das ausnutzt (behoben: #498). `internal/services/setup/setup.go:63`, `internal/services/supply/supply.go:118`, `internal/services/health/health.go:124`; verborgen zum Beispiel `internal/services/concerts/concerts.go:67`.
- **Vorschlag:** Die offenen Bestandteile bald verbergen, den Rest mitnehmen, wenn die Stelle ohnehin geändert wird. **Aufwand:** je klein. **Risiko:** gering.

## Sicherheit
Sicherheitsaudit am 01.01.2027, Stand a88eed5e. Geprüft wurden alle Eingänge und ihre Berechtigung, besonders die Einstellungsseite (Entwurf, Passwortabfrage, Schlüssel, Neustart), der Pfad-Baukasten und die Regeln aus dem Formular, die Quelle der Plugins (Anmeldung, geholte Dateien, Auspacken) und die Sperre der Plugin-Programme, dazu Kopfzeilen, Geheimnisse im Repo, Auslieferung und bekannte Lücken in den Go-Modulen. Geprüft wurde am Code und an einer lokalen Instanz mit erfundenen Daten. Nicht geprüft wurden ältere Kernel, die Anmeldung an einem echten Git-Server, das fertige Image und die Herkunft von `taglib.wasm`.

## Seit dem letzten Audit
Nummern des Berichts vom 31.12.2026. Abgelehnt wurde keiner der Funde.

- **Nr. 1, Hörzahlen für Konzerte:** behoben, sie werden auch ohne „Entdecken“ gelesen (`cmd/kontor/wireoutside.go`, `wireDiscover`).
- **Nr. 2, Listen nach 200 Einträgen:** behoben, die genannten Seiten nutzen den Baustein zum Blättern.
- **Nr. 3, Schnellsuche und Player:** behoben. Für das Senden gilt Fund 6.
- **Nr. 4, Dienste der Reihe nach fragen:** behoben. Entdecken, Konzerte, Hörbuchreihen und Beobachten nutzen `internal/services/rounds`; die zwei Ausnahmen stehen in `ARCHITECTURE.md`.
- **Nr. 5, Zusammenbau:** behoben, nach Themen geteilt. Dass „Konzerte“ an mehreren Stellen eingetragen ist, bleibt wie vermerkt.
- **Nr. 6, Zustand als englischer Satz:** behoben, die Art steht in einem eigenen Feld (`internal/model/folderproblem.go`).
- **Nr. 7, Lauf über Alben und Hörbücher:** behoben, beide nutzen dieselbe Schleife (`internal/services/change/runall.go`).
- **Nr. 8, Aufträge, die auf den Eingang warten:** behoben, mit eigenem Speicher und einer Funktion zum Wiederanlaufen.
- **Nr. 9, nach dem Formular weiter:** behoben. Zwei Stellen schreiben den Block noch aus (`internal/web/bookfix.go:309`, `internal/web/setup.go:340`); kein eigener Fund.
- **Nr. 10, Namen von Feldern und Adressen:** im Programm weitgehend behoben. `/wartung` steht dort noch mehrfach als Text; für Vorlagen und Skripte gilt Fund 1.
- **Nr. 11, „Zu viele Anfragen“:** behoben, ein gemeinsamer Fehler und ein Muster für MusicBrainz-Nummern.
- **Nr. 12, lange Zeilen in Vorlagen:** weitgehend behoben, noch 3 Zeilen über 600 Zeichen (vorher 13), die längste hat 936. Adressen zu MusicBrainz baut jetzt eine Funktion.
- **Nr. 13, Regeln lesen:** behoben (#445), eine gemeinsame Lesefunktion und eine gemeinsame Grundliste der Ordner.
- **Nr. 14, kleine Doppelungen:** der Teil bei den Wartungshinweisen ist behoben.
- **Nr. 15, nur vom Test benutzt:** behoben bis auf das Einlesen (`internal/services/library/library.go:75`), das wie vereinbart bleibt. Weiteren Code, den nichts aufruft, fand das Werkzeug nicht.
- **Nr. 16, Themenliste:** behoben.
