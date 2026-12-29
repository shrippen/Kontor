# QA-Runde 2, Kontor, 29.12.2026, Stand 0f6f4710

Drei Testpersonen (P1 Tarek, P2 Ines, P3 Renate am Handy), 17 Aufgaben, 89 bis 107 Aktionen je
Person, erfundene Alben und Bücher. Funde mit „ja“ sind am Stand 86241f4b in frischer Sitzung nachgespielt,
„Bild“ heißt: nicht nachgespielt, weil am Bild der Testperson und am Code eindeutig (14 Funde).

## Kurz

8 Aufgaben gelangen direkt, 5 auf Umwegen, 3 halb, eine gar nicht. Keine Datei ging verloren. Am
meisten stört dasselbe wie in Runde 1, nur an anderen Stellen: Eine Seite sagt nicht von selbst,
dass etwas fertig ist. Der Eingang für Musik kann es inzwischen; Hörbuch, Verlauf, Cover und
Durchgang noch nicht.

## Die wichtigsten Funde

1. **Q2-02** Eine Rücknahme bleibt auf „Wartet“ stehen, obwohl sie fertig ist.
2. **Q2-04** Beim Hörbuch fehlt nach „Die Vorschau ist fertig“ der Knopf „Einlagern“.
3. **Q2-03** Cover, Durchgang und Hörbuch zeigen das Ergebnis erst nach „Seite neu laden“.
4. **Q2-09** Das Album wandert nach „Vorschau erstellen“ und klappt zu.
5. **Q2-07** Von „Doppelt“ führt kein Weg zur Entscheidung.
6. **Q2-10** Eine alte Auswahl bleibt unbemerkt bestehen.
7. **Q2-24** Findet Kontor nichts, sind die nächsten Schritte für Neulinge unverständlich.

## Aufgaben

| Aufgabe | Persona | Ausgang |
|---|---|---|
| A01 Neues Album aufnehmen | P1 | erreicht |
| A02 Album auf den Server bringen | P1 | erreicht, ZIP direkt |
| A03 Letztes Album ungeschehen machen | P1 | erreicht |
| A04 Fehlendes Bild | P1 | mit Umweg: einziges Bild nicht vorgewählt, zweimal neu geladen |
| A05 Ausgabe wählen | P1 | mit Umweg: „Wählen“ bei nur einem Treffer, dafür „Sicher“ bei zweien |
| K01 Album, anderes Bild, nur Bild zurück | P1 | erreicht |
| A07 Genre für einen Künstler | P2 | erreicht |
| A08 Doppeltes Album | P2 | mit Umweg: über „Doppelte Titel“ statt „Doppelt“ |
| A09 Überblick | P2 | erreicht, Zahlen passen nicht zusammen |
| A10 Jahr hinter den Titel | P2 | erreicht |
| A11 Eingang ohne Maus | P2 | halb: Kürzel geraten, Vorschau für zwei Alben erstellt, nichts eingelagert |
| K02 Vereinheitlichen und zurück | P2 | erreicht |
| A12 Buch aus Einzelteilen | P3 | mit Umweg: erst das falsche geöffnet |
| A13 Angaben ergänzen | P3 | mit Umweg: zweimal neu geladen |
| A14 Reihe und nächster Band | P3 | halb: Bände gefunden, nächster nicht |
| A15 Tut es noch etwas? | P3 | nicht gefunden |
| K03 Buch, Bild, zurück | P3 | halb: nahm ein Album statt eines Buchs und wieder zurück; fand keine Stelle für ein eigenes Bild |

## Funde

T, I, R = Bild aus Tareks, Ines' oder Renates Sitzung.

| Id | Art, Stufe | Wo | Gesehen | Erwartet | Beleg | Nachgeprüft | Einordnung |
|---|---|---|---|---|---|---|---|
| Q2-01 | Fehler, mittel | alle, Eingang | Menü „Eingang 6“, Seite „5 brauchen dich“ | eine Zahl | T 12, 16, 20, 48; R 20, 43, 69 | ja | Menü zählt auch, was gerade in Arbeit ist, und zieht nicht mit |
| Q2-02 | Fehler, hoch | A03, K03, Verlauf | „Wartet“ auch nach 20 s; fertig war es längst | „Zurückgenommen“ | T 22–25; R 73, 74 | ja | Die Seite einer Änderung aktualisiert sich nicht (A-06) |
| Q2-03 | Fehler, mittel | A04, A07, A08, A13, K01, K02 | „Seite neu laden“ nach Cover, Durchgang, Suche bei Audible; nach dem Cover kein „Gespeichert“; „Nach diesem Album aufhören“ noch unter „Fertig“ | Ergebnis erscheint von selbst | T 33–36, 56–58; I 17, 23, 27, 53; R 23–30 | ja (Audible), sonst Bild | wie Q2-02 |
| Q2-04 | Fehler, mittel | A12, A13 | „Die Vorschau ist fertig.“, darunter nur „neu laden“ und „Zusammenfügen abbrechen“; Seite springt nach jedem Knopf nach oben | „Einlagern“, am selben Platz | R 13, 14, 17, 18, 37, 40, 41 | ja | „Einlagern“ kommt erst mit dem Neuladen |
| Q2-05 | Reibung, mittel | A13 | „Auswahl in die Felder übernehmen“ nur ganz unten | auch oben | R 30–36 | Bild | |
| Q2-06 | unverständlich, mittel | A09, Hörbücher | „15 Dinge fallen auf“, Posten ergeben 19; bei Hörbüchern „15 Dinge“ und „nichts zu tun“ zugleich | sagt, was gezählt wird | I 4, 29; R 9 | ja | Gezählt werden Alben, eines kann mehrere Befunde haben |
| Q2-07 | greift nicht ineinander, mittel | A08 | „Doppelt“ zeigt nur eine Tabelle | Weg zum Vergleich | I 5, 19–24 | Bild | vorhanden unter „Doppelte Titel“, aber nicht auffindbar |
| Q2-08 | Fehler, mittel | A11 | J/K überspringt Hörbücher; Enter öffnet die markierte Zeile nicht | alle Zeilen, Enter öffnet | I 40–48 | ja | Enter rechnet ungesehen eine Vorschau |
| Q2-09 | Reibung, mittel | A01, A02, A05 | Album klappt zu, wandert zu „In Arbeit“, dann zu „Bereit“ | bleibt, wo geklickt wurde | T 9, 10, 18, 43, 50 | ja | Gestaltungsfrage |
| Q2-10 | Reibung, mittel | F01, P2 | „2 Alben ausgewählt“ lange nach dem Durchgang, bei Suche unsichtbar | Auswahl weg | I 59, 61 | Bild | Absicht (mehrere Schritte), Gestaltungsfrage |
| Q2-11 | Reibung, mittel | A07 | Suche in „Musik“ wirkt erst mit Enter | beim Tippen | I 11–13, 60 | ja | |
| Q2-12 | greift nicht ineinander, niedrig | A07 | Suche zeigt 2 Alben, Filter zählen die ganze Sammlung | passend zur Liste | I 13, 61 | ja | |
| Q2-13 | fehlt in der Oberfläche, mittel | A15 | keine Stelle für „läuft gerade“ und wie weit | eine Anzeige, überall | R 16, 47, 57, 58 | Bild | Fortschritt nur auf der jeweiligen Seite |
| Q2-14 | fehlt in der Oberfläche, mittel | A13, F01 | Eingelagertes Buch ohne „Bearbeiten“ | Angaben und Bild ändern | R 45, 46, 78, 80 | Bild | bisher Absicht |
| Q2-15 | fehlt in der Oberfläche, niedrig | A14 | kein Hinweis auf den nächsten Band | nächster Band oder „Beobachten“ | R 44–55 | Bild | |
| Q2-16 | fehlt in der Oberfläche, mittel | K03 | Hochladen fragt nicht nach Musik oder Hörbuch | Auswahl | R 60, 64 | Bild | nur Musik vorgesehen, steht aber nicht da |
| Q2-17 | fehlt in der Oberfläche, niedrig | A11 | „?“ zeigt keine Kürzel | Liste der Kürzel | I 35, 36 | Bild | steht zugeklappt unter „So arbeitet der Eingang“ |
| Q2-18 | Reibung, niedrig | A04 | „Wähle zuerst ein Bild“, obwohl es nur eines gibt | vorgewählt | T 31, 32 | Bild | |
| Q2-19 | unverständlich, niedrig | A05 | „Wählen“ bei einem Treffer mit „22 %“, ohne Erklärung | „Prüfen“, Erklärung | T 39–42, 51, 52 | ja | |
| Q2-20 | unverständlich, niedrig | A02, K03 | nach dem Hochladen Hinweise zu nicht gewählten Fächern | nur zum gewählten | T 15, 66; R 61, 63 | Bild | |
| Q2-21 | kosmetisch, niedrig | A03 | Zurückgenommenes mit Textkachel und „… einlagern“ | Cover, gleicher Satzbau | T 25, 60 | ja | |
| Q2-22 | unverständlich, niedrig | K02 | Rücknahme von Tags zeigt Wege durch den Papierkorb | „Tags werden zurückgesetzt“ | I 58 | Bild | |
| Q2-23 | kosmetisch, niedrig | A14 | Titel unter „Weitere Bände“ abgeschnitten, kleine Schrift unten | lesbar | R 8, 46, 48 | Bild | Schrift gehört zu Kante |
| Q2-24 | unverständlich, mittel | F01, A05, A12, A13 | Bei „Nichts gefunden“ gibt Tarek auf: „Nenne die Ausgabe bei MusicBrainz“, „KONTOR_DISCOGS_TOKEN“, „VGMdb“, „Lesezeichen einrichten“. Dazu „ALBUMARTISTS_CREDIT“, „Audible-Nummer (ASIN) fehlt“, „m4b“, „german“, Ordnerpfade | ein Weg in einfachen Worten | T 45, 67, 69; R 6, 26, 27, 31 | Bild | setzt Q1-06 fort; seither stehen verständliche Namen vor den technischen, die Zuordnung ohne Treffer blieb |
| Q2-25 | Reibung, niedrig | A08, A11 | Leertaste scrollt, statt anzuhaken; „Vorschau für gewählte“ erst nach fünfmal Tab; der Vergleich nennt „1 weitere Datei“ ohne Namen | anhaken, kurzer Weg, Name | I 24, 42, 44 | Bild | |

Status: alle gewählt (Eigentümer, 29.12.2026, #265), außer der Schriftgröße in Q2-23. Q2-10: Die Auswahl bleibt, wird aber sichtbar. Q2-24 kam nach der Auswahl dazu und fällt unter „alles ab mittel“; Q2-25 ist offen. Eigene Issues: Q2-13 #370, Q2-14 #371, Q2-15 #372, Q2-16 #373.

## Nicht bestätigt

- **„Doppelte Titel“ gruppiert verschiedene Titel (I 22):** liegt an den gleichförmigen Tönen der Beispieldaten. In einer echten Sammlung mit 1986 Titeln enthält jede der 31 Gruppen Fassungen desselben Titels.
- **„Choose File“ auf Englisch:** Text des Testbrowsers.
- **„audiobooks“ statt „Hörbücher“, „4000 Hz“ als „Hi-Res“:** Name und Dateien der Beispieldaten.

## Nicht getestet

Eigenes Bild für ein Hörbuch, Hörbuch hochladen, Suche nach einer Reihe, Liedtexte, Lautheit,
Entdecken, Papierkorb, Abmelden. A06 steckt in K02.

## Vorfälle (Testumgebung)

- Tarek sah einmal in die Liste der Prozesse, um sicherzugehen, dass kein Ton zu hören ist.
- Renate konnte die Auswahlliste „Reihe“ mit dem Testwerkzeug nicht bedienen.
