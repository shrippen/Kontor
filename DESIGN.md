# Design

Klickbare Skizze: [skizzen/index.html](skizzen/index.html), Daten erfunden.

## Idee

**Das Regal.** Die Sammlung steht als Plattenregal da: ein Brett je Jahrzehnt (ist es voll,
weitere), ein Rücken je Album, breiter mit mehr Titeln, wo Platz ist, in der Farbe seines Covers. Umgefärbt nach Qualität oder
Lyrics wird dasselbe Bild zur Zustandskarte: Man sieht sofort, wo etwas fehlt.

**Die Cover bringen die Farbe.** Die Oberfläche selbst bleibt in Kante, dunkel und kantig. Auf
der Albumseite leuchtet das Cover den Kopf aus.

## Grundsätze

1. **Immer ein nächster Schritt.** Kein Zustand ohne Knopf oder Termin („sucht 27.12.“).
2. **Gründe statt Prozente.** „1 Titel heißt anders, Jahr: 2024 statt 2025“.
3. **Erst zeigen, dann ändern.** Vor jedem Schreiben steht der Plan, danach der Verlauf.
4. **Nichts verschwindet.** Papierkorb und Rückgängig überall.

## Fünf Regeln gegen Textwüsten

1. **Ein Satz pro Abschnitt.** Alles Weitere klappt unter „Gut zu wissen“ auf. Was vor Schaden
   schützt, steht zusätzlich in der Rückfrage.
2. **Oben steht, was du tun kannst,** mit einem gelben Knopf je Abschnitt; was sich je Zeile oder Cover wiederholt, ist nie gelb. Eine aufgeklappte Zeile zählt als Abschnitt. Seltenes liegt unter „Mehr“.
3. **Zustände sind kurze Etiketten** („Autor fehlt“), die Erklärung steht erst beim Eintrag.
4. **Alt → neu statt technischer Pfade,** der neue Teil hervorgehoben: `Eingang/…`, nie `inbox:…`.
5. **Leere Seiten** sagen in einem Satz, was hier erscheinen wird, und bieten den nächsten Schritt an.

## Menü

Regal · Musik · Hörbücher · Eingang · Neues · Entdecken · Wartung · Verlauf, „Abmelden“ abgesetzt am Ende.
Welche Seite zu welchem Punkt gehört, sagt `menuOf` in `internal/web/menu.go`.
Die Version steht am Fuß jeder Seite und führt zu „Über Kontor“ (`/ueber`); nicht auf der Anmeldeseite, die jeder sieht, und auf Fehlerseiten, die allein stehen.
Daneben das Aussehen: „Wie das Gerät“ (Vorgabe), „Hell“, „Dunkel“. Die Wahl gilt je Browser, auch auf Anmeldung und Fehlerseiten; ohne JavaScript fehlt der Schalter.

- „Hörbücher“ erscheint, wenn es eine solche Bibliothek gibt; mehrere wechseln über Reiter.
- „Neues“ hat vier Reiter mit eigener Adresse: Erschienen, Angekündigt, Beobachtet, Holen.
- „Entdecken“ hat zwei Reiter mit eigener Adresse: Musik, Konzerte.
- Zahlen, für Musik und Hörbücher zusammen, bei 0 keine: Eingang = was dort wartet, Neues =
  erschienen und nicht ausgeblendet, Wartung = Alben, Bücher und Ordner mit Befund, jeder einmal.
  Die Seite dahinter nennt dieselbe Zahl, in ihre Teile zerlegt. Scheitert das Zählen, fehlen nur die Zahlen.
  Bei „Wartung“ kommen die Warnungen von „Gesundheit“ dazu; die Wartung nennt sie beim Link dorthin.
- „Nichts zu tun“ oder „nichts gefunden“ sagt eine Seite nur, wenn `Gaps` des Dienstes alles bekannt nennt.
- Unter 640 px stehen vier Punkte unten, der Rest unter „Mehr“.
- Neben „Suchen“ steht auf jeder Breite ein Etikett: „–“ ruhig, „▶ 4“, solange etwas läuft oder wartet. Es führt zu „Was Kontor tut“ (`/laeuft`), dort nur ansehen. Unter 640 px bleibt der Kopf einzeilig, „Abmelden“ steht dort unter „Mehr“.

## Bausteine

In `internal/web/templates/blocks.html`, aus Teilen von Kante:

| Baustein | Wofür | Aus Kante |
|---|---|---|
| `know` | „Gut zu wissen: …“ zum Aufklappen | `.fold` |
| `empty` | Leere Seite oder Liste mit nächstem Schritt | `.empty` |
| `move` | Alt → neu, der neue Teil hervorgehoben | `.diff` |
| `unread` | Nicht ganz gelesene Alben oder Bücher, mit Link | `.fold` |
| `unknown` | Statt „nichts da“, solange die Musik nicht ganz bekannt ist | `.empty` |
| `disc-head` | Überschrift über den Titeln einer CD | `.group-row` |
| `menu-item` | Menüpunkt mit Zahl | `.count` |
| `appearance` (in `layout.html`) | Aussehen am Fuß: Gerät, hell, dunkel | `.seg` |
| `looks` | Umschalter, wie eine Liste gezeigt wird: Cover oder Liste, einzeln oder nach Reihe | `.seg` |
| `player` | Leiste unten, die beim Blättern weiterspielt: kleines Cover, Titel, darunter Künstler oder Autor, Stumm und Lautstärke (bis 900 px nur Stumm, am Handy regelt das Gerät); über dem Menü des Handys; unsichtbar, bis etwas spielt | `.player-bar`, `.player-now`, `.player-volume`, `.cover-art.is-row`, `.btn`, `.range`, `.media-icon` |
| `titled` | Cover, ohne Bild der Titel auf der Fläche | `.cover-title` |
| `send` | Knopf eines Formulars, das eine Auswahl sofort abschickt; ohne JavaScript sichtbar | `.btn` |
| `news-wall` | Neue Alben als Cover mit „Holen“ und „Ausblenden“ | `.cover-wall`, `.cover-cell` |
| `news-unsure` | Statt „nichts Neues“, solange nicht alle Auskünfte da sind | `.callout` |
| `news-tabs`, `discover-tabs`, `shelf-tabs` | Reiter über „Neues“, „Entdecken“ und über mehreren Hörbuch-Bibliotheken | `.tabs` |
| `ask`, `ask-yes` | Jede Rückfrage: was passiert und wie viele, Warnungen offen, die ersten fünf mit Namen (Rest eingeklappt mit Zahl), wie man es zurücknimmt, zwei Knöpfe | `.callout`, `.fold`, `.btn` |
| `album-cell` | Album in einer Liste, mit kleinem Cover | `.cover-art.is-row` |
| `changes` (in `parts.html`) | Änderungen nach Tagen mit Cover; ein Durchgang ist eine Zeile zum Aufklappen, ein Etikett nur für Abweichendes | `.cover-art.is-row`, `.fold`, `.pill` |

## Ansichten

| Ansicht | Inhalt |
|---|---|
| **Regal** | Start: drei Kacheln mit den Zahlen des Menüs und je einem Satz, zuletzt eingelagert (Musik und Hörbücher nach Zeit), Sammlung als Regal (ein Rücken mindestens 5 px; was nicht auf das Brett eines Jahrzehnts passt, läuft auf Brettern darunter weiter) |
| **Musik** | Coverwand oder Liste mit kleinem Cover, Filter mit Anzahl, Suche beim Tippen, Sortieren sofort, Auswahl (ein Klick aufs Cover, mit Umschalt alle dazwischen) mit Sammelaktionen und eigener Ansicht „Ausgewählt“ |
| **Album** | „Album abspielen“ im Kopf, je Titel ein Abspielknopf; Titel (Künstler nur bei Samplern, bei mehreren CDs eine Überschrift je CD) · Lyrics (Zeilen mit Zeiten, ein Klick spielt ab dort, die laufende ist markiert) · Tags (gemeinsame einmal, abweichende je Titel) · Dateien · Verlauf; „Tags ändern“ im Kopf |
| **Tags ändern** | Ganzes Album, darunter eine Zeile je Titel. Vorschau: was bei allen gleich ist, einmal; der Rest je Titel |
| **Cover** | Bilder nebeneinander mit Quelle, Maßen und Größe; wählen, Vorschau, schreiben, „Rückgängig“. Bei mehreren CDs je CD eine Wahl |
| **Künstlerbild** | Wie „Cover“, für ein Bild; erreichbar von der Seite des Künstlers |
| **Hörbücher** | Coverwand mit Suche, einzeln oder nach Reihe |
| **Buch** | Kopf mit Befunden als Weg zur Wartung, Kapitel (ab zehn eingeklappt; „Kapitel anhören“ macht daraus eine Liste mit Knöpfen, die Leiste nennt das laufende), weitere Bände, Dateien |
| **Eingang** | Reiter Alle, Musik, Hörbücher; Blöcke „Bereit“, „Braucht dich“, „In Arbeit“. Der Satz darüber nennt alle drei; zusammen die Zahl an „Alle“ und im Menü. Je Zeile Cover, Name, Etikett, seit wann, ein Knopf; im Block das Neueste oben, Boxen und Reihen beisammen. Dahinter zuerst, was dagegen spricht, und der eine Hauptknopf („Vorschau erstellen“ bzw. „Einlagern“), die Dateien zugeklappt. Ein Knopf für alle nimmt nur Alben ohne Warnung. Die Zeile, in der eine Vorschau oder das Einlagern geklickt wurde, bleibt bis zum Neuöffnen in ihrem Block, eingelagert als „eingelagert“ mit „Zum Album“ und, solange es geht, einem stillen „Rückgängig“ (Rückfrage; „Abbrechen“ führt zurück, das Ja zur Änderung); sonst als „in den Papierkorb gelegt“ oder „liegt nicht mehr im Eingang“. Bei „Nichts gefunden“ höchstens drei Schritte, der einfachste zuerst, der Rest eingeklappt. „Titel zuordnen“ führt auf eine Seite: je Datei der Titel des gewählten Releases oder „gehört nicht dazu“, dann „Vorschau erstellen“ |
| **Neues** | Erschienen und Angekündigt als Cover · Beobachtet: Suche oben, dann die Künstler, dann Vorschläge · Holen: Warteschlange, Durchgefallenes |
| **Entdecken** | Ähnliche Künstler als Tabelle mit Grund, „Beobachten“ und „Ausblenden“; fehlende Alben als Cover mit „Holen“; Ausgeblendetes eingeklappt |
| **Konzerte** | Reiter unter „Entdecken“ (neben „Musik“). Tabelle nach Datum: Künstler, Saal, Stadt, Entfernung, warum, Quellen als Links; abgesagt und verschoben als Etikett; darüber Stand und Umkreis, darunter die Zahl ohne bekannten Ort |
| **Künstler** | Unter „Musik“: eigene Alben als Cover, Konzerte in der Nähe, dann nur, was fehlt, nach Art; „Beobachten“ und „Künstlerbild“ im Kopf. Ohne MusicBrainz-Nummer statt des Fehlenden eine Suche danach |
| **Diskografie** | Für Labels und Reihen: Coverwand nach Art: Vorhandenes farbig, Fehlendes nur gestrichelt mit Etikett und „Holen“; „Nur Fehlendes“ |
| **Eintragen** | Drei Schritte: Quellen, Abweichungen (nur was nicht einig ist), Absenden; der fertige Eintrag steht daneben, alle Angaben zum Aufklappen |
| **Wartung** | Musik und Hörbücher gleich, oben umschaltbar. Links die Befunde mit Zahl, darunter die Werkzeuge; rechts die Alben oder Bücher des Befunds; Alben mit einem Knopf für den ersten Schritt (nie gelb), dessen Zielseite zum nächsten Album führt (danach gelb). Was Kontor aufhält, steht im Kopf beider Seiten |
| **Gesundheit** | Unter „Wartung“: Warnungen zuerst; Sammlung je Bibliothek, Speicher je Laufwerk und je Papierkorb mit Verlauf (eine Linie, Achse und Tooltip), andere Dienste, Kontor selbst |
| **Ordner der Bibliothek** | Auffällige Ordner und Dateien zuerst, mit Etikett; darunter der Rest ohne |
| **Pfadregeln** | Baukasten: je Regel eine Karte mit „Gilt für“ und je Ebene eine Zeile Bausteine; ein Baustein öffnet darunter seine Einstellungen (ohne Ziehen). Nach jeder Änderung außer Tippen ist er gesperrt, bis die Antwort da ist; ohne Antwort „Noch einmal“. Je Regel „Als Text bearbeiten“ mit Vorschlägen bei `$` und `%`. Daneben (bis 940 px darunter) die Vorschau: ein Album je Art als Ordnerbaum. Der Abschnitt als Text ist eingeklappt; Ausprobieren zeigt alt → neu. Ohne JavaScript: je Art ein Album (heute, mit diesen Regeln) und der Text. Jede Hörbuch-Bibliothek hat dieselbe Seite, erreichbar unter „Hörbücher“ |
| **Geänderte Einträge** | Eine Zeile je Album: „Label: alt → neu“, ab der vierten Änderung eingeklappt; „MusicBrainz“ und „Ausblenden“ am Ende |
| **Papierkorb** | Von der Wartung aus. Oben je Bibliothek der Pfad, dass nur von Hand geleert wird, wann gezählt wurde und was keine eigene Zeile hat; ein fehlender Ordner oder einer, dessen Dateien mit dem Gerät verschwanden, wird als möglicherweise nicht eingehängt genannt; je Änderung Grund, Datum, Zahl und Größe, „Zurücklegen“ oder warum nicht, offene mit Zustand und Link; Filter nach Bibliothek und Grund |
| **Verlauf** | Je Zeile, was geschehen ist („Orchard Road eingelagert“); Vergangenheit nur, wenn es fertig ist oder war (zurückgenommen, mit Etikett), sonst „einlagern“ mit Etikett. Oben Suche beim Tippen, Art und Zustand; ein Durchgang bleibt eine Zeile, passt nur ein Teil, sagt sie „Treffer: 2 von 48“ und klappt nur diese auf |
| **Änderung** | Woher, wohin und Zahlen; je Angabe eine Zeile; verschiedene alte Werte immer offen; Technisches und einzelne Dateien eingeklappt |
| **Einstellungen** | Hinter dem Zahnrad im Kopf, mit der Zahl des Vorgemerkten. Links die Themen, auf dem Handy darüber; rechts die Felder, jedes mit einem Satz. „Vormerken“ sammelt über alle Themen, „Ansehen und speichern“ zeigt bisher → neu, sagt, was der Neustart bedeutet, und fragt bei Heiklem nach dem Passwort. Danach wartet die Seite, bis Kontor wieder da ist. Auch Pfadregeln, Tag-Regeln, Künstlernamen und Plugins liegen hier; Plugins ändern sich sofort, ohne Neustart |

Unter 640 px wandert die Navigation nach unten, Filter klappen hinter einen Knopf mit der Zahl der
gesetzten (ohne Skripte bleiben sie offen), und die Albumdetails stehen unter der Liste. Bis 940 px
stehen die Filter über der Sammlung, erst darüber daneben. Ab 1313 px laufen die Cover von „Musik“
und „Hörbücher“ in den freien Rand weiter, ab 1780 px stehen dort auch die Filter der Musik; Menü
und Überschrift bleiben, wo sie sind.

## Spielen und Blättern

Solange die Leiste offen ist, holt `swap.js` Seiten selbst und tauscht ihren Inhalt, damit der Ton
weiterläuft; sonst lädt der Browser wie immer. Ein Seitenskript läuft je gezeigter Seite einmal,
meldet, was es an `window` oder `document` hängt, mit `window.pageSignal` an und endet seine
Abfragen, wenn sein Element weg ist.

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

`Strg`+`K` (Mac: `Cmd`+`K`) oder „Suchen“ im Kopf öffnet die Suche über alles: Pfeile wählen,
`Enter` öffnet, `Esc` schließt. `?` oder der Knopf „?“ im Kopf (nicht am Handy) öffnet die Liste der Kürzel, die auf der Seite gelten; ihre Zeilen stehen mit denen aus „So arbeitet der Eingang“ in `internal/web/keyhelp.go`. `/` suchen (wo die Seite ein Suchfeld hat), `J` / `K` nächstes / voriges Album (Bibliothek,
Eingang: jede Zeile, auch Hörbücher). Im Eingang an der Zeile mit dem Fokus: `Enter` klappt sie
auf, in der offenen Vorschau (beim Hörbuch: seine Seite); am Album `1` bis `9` Treffer wählen,
`X` oder Leertaste auswählen. Ist etwas ausgewählt, macht `Umschalt+Enter` die Vorschau für gewählte. `P` hält an, was spielt, und spielt es wieder; `M` schaltet es stumm und wieder laut. Beim Bearbeiten von Liedtexten setzt `Strg+Enter` im Textfeld die laufende Zeit vor die Zeile (auch als Knopf). Einlagern, Rückgängig und Löschen haben kein Kürzel. `Enter` wirkt wie
der Knopf „Vorschau erstellen“; die Seite lädt dabei nicht neu. In Eingabefeldern und mit Strg, Alt oder Meta gilt von den übrigen keines.

## Sprache

Einfache Wörter: Eingang, Treffer, wartet, holen, einlagern, Regel, Plan. Keine Begriffe aus dem
Inneren (Job, Task, Score, Sync).
