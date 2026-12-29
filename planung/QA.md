# Kontor: QA-Aufgaben

Aufgaben für die Testpersonen ([`PERSONAS.md`](PERSONAS.md), Skill `qa-personas`). Eine Aufgabe nennt
das Ziel in den Worten der Persona, nie den Weg und nie den Namen eines Bedienelements. Die
Testperson bekommt nur die Spalte „Aufgabe“. Ausgang: **erreicht**, **mit Umweg**, **nicht gefunden**,
**nicht prüfbar**. Sitzung: `scripts/qa-session.sh` mit erfundenen Alben. Berichte:
`qa/RUNDE-<n>.md`.

Den Endzustand liest der Overseer in den Ordnern und der Datenbank der Sitzung.

## Abdeckung

| Id | Persona | Lastenheft | Aufgabe | Endzustand |
|---|---|---|---|---|
| A01 | P1 | E-02, A-01 | Dein Freund sagt, ein neues Album liege schon bereit. Finde es und sorge dafür, dass es zu deiner Musik kommt. | Album liegt in der Bibliothek |
| A02 | P1 | E-15 | In deinem Ordner liegt noch ein Album von einer Freundin, „Quartett im Nebel“. Bring auch das auf den Server. | Ordner im Eingang |
| A03 | P1 | A-02 | Du bist unsicher, ob das letzte Album richtig war. Mach es ungeschehen und sieh nach, ob deine Dateien noch da sind. | Import zurückgenommen, Ordner wieder im Eingang |
| A04 | P1 | C-01 | Bei einem deiner Alben fehlt das Bild. Gib ihm eines. | `cover.*` im Album |
| A05 | P1 | E-07, E-02 | Bei einem Album weiß das Programm nicht, welche Ausgabe es ist. Triff eine Wahl, mit der du dich wohlfühlst. | Eingelagert, oder begründet liegen gelassen |
| A06 | P2 | T-04 | Ein Künstler steht unter zwei Schreibweisen in der Sammlung. Mach eine daraus. | Eine Schreibweise in allen Dateien |
| A07 | P2 | T-01, L-07 | Gib allen Alben eines Künstlers dasselbe Genre, ohne jedes einzeln anzufassen. | Genre an allen Alben, ein Durchgang im Verlauf |
| A08 | P2 | Z-06, E-10 | Ein Album hast du doppelt, einmal schlechter. Finde heraus, welches, und entscheide, was bleibt. | Schlechtere Fassung benannt (und im Papierkorb, wenn es einen Weg gibt) |
| A09 | P2 | L-09, Z-01 | Verschaffe dir einen Überblick: Was ist an deiner Sammlung nicht in Ordnung? | Mängel genannt (Beobachtung) |
| A10 | P2 | S-01, S-02 | Du willst das Jahr im Ordnernamen hinter dem Albumtitel statt davor. Sieh nach, was sich ändern würde, ohne etwas zu ändern. | Vorschau gesehen, Dateien unverändert |
| A11 | P2 | A-11 | Geh den Eingang durch, ohne die Maus zu benutzen. | Ein Ordner nur mit Tastatur eingelagert |
| A12 | P3 | G-06, G-04 | Ein neues Hörbuch besteht aus vielen Einzelteilen. Mach ein Buch daraus. | Eine m4b mit Kapiteln in der Bibliothek |
| A13 | P3 | G-03, G-07 | Bei einem Buch fehlen Angaben. Finde es und ergänze, was du kannst. | Angaben ergänzt |
| A14 | P3 | G-08 | Du willst wissen, welche Bände einer Reihe du schon hast und welcher als nächster kommt. | Reihe gefunden (Beobachtung) |
| A15 | P3 | A-06 | Sieh nach, ob das Programm gerade noch etwas tut und wie weit es ist. | Laufende Arbeit gefunden (Beobachtung) |

## Kette

| Id | Persona | Lastenheft | Aufgabe | Endzustand |
|---|---|---|---|---|
| K01 | P1 | E-02, C-01, A-02 | Nimm ein Album auf, gib ihm ein anderes Bild, und mach danach nur das Bild wieder rückgängig. | Album da, erstes Cover |
| K02 | P2 | T-04, S-03, A-02 | Vereinheitliche einen Künstler, sorge dafür, dass seine Ordner dazu passen, und nimm alles zurück. | Dateien und Ordner wie vorher |
| K03 | P3 | G-06, G-03, A-02 | Nimm ein Buch auf, gib ihm ein Bild, merke, dass es das falsche Buch war, und nimm es zurück. | Buch wieder im Eingang |

## Frei

| Id | Persona | Aufgabe |
|---|---|---|
| F01 | alle | Zehn Minuten: Was würdest du als Nächstes versuchen? |

## Runde 1 (Probelauf)

P1 mit A01, A02 und A03.

## Runde 2

P1 mit A01 bis A05 und K01, P2 mit A07 bis A11 und K02, P3 mit A12 bis A15 und K03; dazu F01. Bericht:
`qa/RUNDE-2.md`.
