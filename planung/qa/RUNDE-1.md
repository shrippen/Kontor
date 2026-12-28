# QA-Runde 1 (Probelauf), Kontor, 28.12.2026, Stand 58f02280

Eine Testperson (P1 Tarek, Neuling), drei Aufgaben, 48 Aktionen, erfundene Alben. Jeder Fund ist am
Stand 627fc3dc in einer frischen Sitzung nachgespielt, wo nicht anders vermerkt.

## Kurz

Tarek hat alle drei Aufgaben geschafft, jede mit Umweg. Seine Dateien blieben heil. Am meisten stört,
dass der Eingang nicht sagt, wann etwas fertig ist: Er wartete bis zu drei Minuten auf etwas, das
längst fertig war.

## Die wichtigsten Funde

1. **Q1-01** Der Eingang meldet nicht, dass etwas fertig ist.
2. **Q1-02** Der Knopf „Einlagern“ steht unter einer langen technischen Liste.
3. **Q1-03** Ein Album kommt ohne Cover in die Sammlung, ohne dass es vorher gesagt wird.
4. **Q1-04** Dass vor dem Einlagern eine Vorschau nötig ist, erkennt man nicht.
5. **Q1-05** Im Verlauf fehlt „Rückgängig“, ohne dass dort steht, warum.
6. **Q1-06** Fachwörter ohne Erklärung.

## Aufgaben

| Aufgabe | Persona | Ausgang |
|---|---|---|
| A01 Neues Album aufnehmen | P1 | mit Umweg: Seite zweimal neu aufgerufen; welches Album neu ist, geraten |
| A02 Album vom Laptop auf den Server bringen | P1 | mit Umweg: ZIP selbst entpackt, Seite mehrfach neu aufgerufen, Cover von Hand geholt |
| A03 Letztes Album ungeschehen machen | P1 | mit Umweg: erst das Cover, dann das Album zurückgenommen |

## Funde

Bildnummern: Tareks Sitzung. Status überall: offen.

### Q1-01 Der Eingang meldet nicht, dass etwas fertig ist

- **Art, Stufe:** Fehler, hoch
- **Wo:** A01, A02; nach „Vorschau“, „Einlagern“ und „Hochladen“
- **Gesehen:** „Vorschau wird berechnet“ über 3 Minuten, „In Arbeit“ 100 Sekunden, nach dem Hochladen 2 Minuten dieselbe Liste. Nach einem Klick ins Menü war alles sofort fertig.
- **Erwartet:** Die Seite sagt es selbst. Das Lastenheft verlangt es (A-06: „Fortschritt erscheint von selbst“).
- **Beleg:** Bilder 13, 14, 17, 18, 22, 23
- **Nachgeprüft:** ja
- **Einordnung:** Von selbst läuft nur das Einlesen der Sammlung und der Nachschub weiter. Der Eingang hat nichts dergleichen, die Suche nach Covern nur den Verweis „Seite neu laden“.

### Q1-02 „Einlagern“ steht unter einer langen technischen Liste

- **Art, Stufe:** Reibung, mittel
- **Wo:** A02, Vorschau von „Quartett im Nebel“
- **Gesehen:** Vier Dateien mit allen Tags aufgeklappt; der Knopf kommt nach rund 3.800 Pixeln.
- **Erwartet:** Knopf sofort sichtbar, wie bei „Slow Light“.
- **Beleg:** Bilder 15, 27, 30
- **Nachgeprüft:** ja
- **Einordnung:** Die Liste klappt nur bei vielen Zeilen zu. Hier sind es wenige Dateien mit je sehr vielen Tags.

### Q1-03 Ein Album kommt ohne Cover, ohne Hinweis

- **Art, Stufe:** greift nicht ineinander, mittel
- **Wo:** A02
- **Gesehen:** „Sicher · 100 %“, danach graue Fläche im Regal. Das Cover kostete sieben weitere Schritte.
- **Erwartet:** Cover kommt mit, oder es wird vorher gesagt.
- **Beleg:** Bilder 24, 31 bis 38
- **Nachgeprüft:** ja
- **Einordnung:** Beim Einlagern nimmt Kontor nur Bilder aus dem Ordner oder den Dateien. Die Suche im Netz gibt es, aber nur danach und von Hand.

### Q1-04 Die Vorschau als nötiger Schritt ist nicht erkennbar

- **Art, Stufe:** unverständlich, mittel
- **Wo:** A01
- **Gesehen:** Nach „Ansehen“ kein Knopf zum Übernehmen, nur „Vorschau“, „Titel zuordnen“, „Eintragen …“.
- **Erwartet:** Bei „Sicher“ ein klarer Hauptknopf.
- **Beleg:** Bilder 6, 15
- **Nachgeprüft:** ja
- **Einordnung:** Die Vorschau ist Absicht (nichts ändert sich ungesehen). Es fehlt der Hinweis, dass danach „Einlagern“ kommt, und „Vorschau“ sieht nicht wie der nächste Schritt aus.

### Q1-05 „Rückgängig“ fehlt im Verlauf ohne Grund

- **Art, Stufe:** unverständlich, mittel
- **Wo:** A03
- **Gesehen:** Bei „Quartett im Nebel eingelagert“ kein Knopf. Erst auf der Unterseite: „Erst muss diese spätere Änderung zurück: Cover von …“.
- **Erwartet:** Der Grund in der Zeile.
- **Beleg:** Bilder 38, 39
- **Nachgeprüft:** ja
- **Einordnung:** Der Grund ist bekannt, die Liste zeigt ihn nur nicht.

### Q1-06 Fachwörter ohne Erklärung

- **Art, Stufe:** unverständlich, mittel
- **Wo:** A01, A02
- **Gesehen:** „Fach: preview“, „Wartezeit (quiet_for)“, „in bootleg … in prepare“, „ASIN fehlt“, „oder ID / Adresse“, „Lautheit berechnen“, „REPLAYGAIN_TRACK_PEAK“.
- **Erwartet:** Deutsch, oder ein Satz dazu.
- **Beleg:** Bilder 5, 6, 19, 21, 27 bis 30, 32
- **Nachgeprüft:** ja
- **Einordnung:** Die Fächer heißen wie ihre Ordner. Beim Hochladen fehlt, was sie tun und dass die Vorgabe passt.

### Q1-07 Der Verlauf zeigt die falsche Uhrzeit

- **Art, Stufe:** Fehler, niedrig
- **Wo:** A03
- **Gesehen:** „Slow Light eingelagert 16:29“, geklickt um 16:33.
- **Erwartet:** Zeit der Änderung.
- **Beleg:** `actions.log`, Bild 38
- **Nachgeprüft:** ja (geklickt 16:56, angezeigt 16:55)
- **Einordnung:** Gespeichert wird nur, wann die Vorschau entstand. Liegt sie Tage, ist der Verlauf um Tage falsch.

### Q1-08 „Cover ersetzt“, obwohl keins da war

- **Art, Stufe:** Fehler, niedrig
- **Wo:** A03
- **Gesehen:** „Cover von Quartett im Nebel … ersetzt“
- **Erwartet:** „hinzugefügt“
- **Beleg:** Bilder 38, 41
- **Nachgeprüft:** ja

### Q1-09 Was zuletzt kam, ist im Eingang nicht zu sehen

- **Art, Stufe:** fehlt in der Oberfläche, niedrig
- **Wo:** A01
- **Gesehen:** Kein Datum, keine erkennbare Reihenfolge.
- **Erwartet:** Sehen, was neu ist.
- **Beleg:** Bild 5
- **Nachgeprüft:** ja

### Q1-10 Zwei Rückfragen verunsichern

- **Art, Stufe:** unverständlich, niedrig
- **Wo:** A02, A03
- **Gesehen:** „Die Originale kommen in den Papierkorb“ (meint es die Dateien auf dem Laptop?) und „Wurde eine der Dateien seitdem geändert, passiert nichts.“
- **Erwartet:** Klar, welche Dateien gemeint sind und was dann geschieht.
- **Beleg:** Bilder 30, 40
- **Nachgeprüft:** ja

## Nicht bestätigt

- **„Scherzo der Mowen“ statt „Möwen“ im Dateinamen:** kommt aus den Regeln der Sitzung, die Umlaute ersetzen (`replace`). Der Titel in den Tags stimmt.
- **„Choose File“ auf Englisch:** Text des Testbrowsers, nicht von Kontor.

## Nicht getestet

ZIP direkt hochladen, Hörbücher, Neues, Wartung, Abmelden, schmales Fenster, Tastatur.

## Vorfälle (Testumgebung)

- Tarek sah einmal in `session.log` und in das Werkzeug `qa`; bedient hat er damit nichts.
- Die Sitzung lief einen Tag, bevor er begann. Ihr Stand ist älter als der nachgeprüfte.
