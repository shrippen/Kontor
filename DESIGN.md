# Design

Klickbare Skizze: [skizzen/index.html](skizzen/index.html), Daten erfunden.

## Idee

**Das Regal.** Die Sammlung steht als Plattenregal da: ein Brett je Jahrzehnt, ein Rücken je
Album, so breit wie seine Titelzahl, in der Farbe seines Covers. Umgefärbt nach Qualität oder
Lyrics wird dasselbe Bild zur Zustandskarte: Man sieht sofort, wo etwas fehlt.

**Die Cover bringen die Farbe.** Die Oberfläche selbst bleibt in Kante, dunkel und kantig. Auf
der Albumseite leuchtet das Cover den Kopf aus.

## Grundsätze

1. **Immer ein nächster Schritt.** Kein Zustand ohne Knopf oder Termin („sucht 27.12.“).
2. **Gründe statt Prozente.** „1 Titel heißt anders, Jahr: 2024 statt 2025“.
3. **Erst zeigen, dann ändern.** Vor jedem Schreiben steht der Plan, danach der Verlauf.
4. **Nichts verschwindet.** Papierkorb und Rückgängig überall.

## Ansichten

| Ansicht | Inhalt |
|---|---|
| **Regal** | Start: Sammlung als Regal, was dich braucht, Zustand, zuletzt eingelagert |
| **Bibliothek** | Coverwand oder Liste, Filter mit Anzahl, Suche, Auswahl mit Sammelaktionen |
| **Album** | Titel · Lyrics (Zeilen mit Zeiten) · Tags (Datei gegen MusicBrainz) · Dateien · Verlauf |
| **Eingang** | Reiter je Ordner: `auto`, `preview`, `prepare`, `bootleg`. Links die Alben, rechts der Vergleich |
| **Nachschub** | Neu erschienen, angekündigt, Diskografie mit Lücken, Warteschlange, Durchgefallenes |
| **Pflege** | Zustand · Ordnerstruktur (Regel, Baum, Plan) · Lyrics (Abdeckung, Funde) |
| **Einstellungen** | Ordner, Schwelle, Quellen, Plugins, Navidrome (noch nicht skizziert) |

Unter 640 px wandert die Navigation nach unten, Filter klappen ein, und die Albumdetails stehen
unter der Liste.

## Was Kante noch braucht

Die Skizze zeigt diese Teile als Vorschlag in `skizzen/kontor.css`. Vor der Umsetzung kommen sie
nach Kante:

| Teil | Wofür |
|---|---|
| Regal | Viele Einträge als Rücken auf Brettern, färbbar, mit Tooltip und Legende |
| Coverwand | Quadratische Bilder mit Titel, Marke, Auswahl, „fehlt“ |
| Albumkopf | Seitenkopf, den ein Bild ausleuchtet; Text mit geprüftem Kontrast |
| Bildvergleich | Zwei Cover nebeneinander |
| Lyrics-Zeilen | Zeit und Text, aktuelle Zeile |
| Pfadblöcke und Ordnerbaum | Ordnerregel als Bausteine, Ergebnis als Baum |
| Befundkarte | Zahl, Befund, Aktion |

## Zustände

| Zustand | Farbe | Wer ist dran? |
|---|---|---|
| Wird geprüft | `--info` | Kontor |
| Sicher, bereit | `--aqua` | Kontor in `auto`, sonst du |
| Bitte wählen | `--warn` | du |
| Wartet auf MusicBrainz | neutral, mit Termin | Kontor oder du |
| Fehler | `--danger` | du |

Farbe steht nie allein; der Zustand ist immer auch ausgeschrieben.

## Tastatur

`/` suchen (wo die Seite ein Suchfeld hat), `J` / `K` nächstes / voriges Album (Bibliothek,
Eingang). Im Eingang am Album mit dem Fokus: `1` bis `9` Treffer wählen, `Enter` Vorschau, `X`
auswählen. Einlagern, Rückgängig und Löschen haben kein Kürzel. Nur `Enter` lädt die Seite neu, wie
der Knopf „Vorschau“. In Eingabefeldern und mit Strg, Alt oder Meta gilt keines.

## Sprache

Einfache Wörter: Eingang, Treffer, wartet, holen, einlagern, Regel, Plan. Keine Begriffe aus dem
Inneren (Job, Task, Score, Sync).
