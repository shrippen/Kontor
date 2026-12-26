# Lastenheft

**M** Muss, **S** Soll, **K** Kann. „Phase“ wie in [KONZEPT.md](KONZEPT.md).

## Rahmen

- Ein Nutzer, ein Server. Bibliotheken mit einer Art: Musik für Navidrome; Hörbücher und Hörspiele für audiobookshelf (G-01).
- Größe: 150.000 Titel, 10.000 Alben, 2.500 Ordner im Eingang; dazu 3.000 Bücher und Hörspiele, 3.500 Ordner im Hörbuch-Eingang.
- Browser auf Desktop und Handy. Deutsch und Englisch. Dunkel und hell.

## Sammlung

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| L-01 | Alle Musikdateien einlesen; Änderungen von außen beim Abgleich erkennen (gebaut: `kontor scan`, erstmals 68 min, danach 34 s; einen Ordner ohne Leserecht lässt es aus, behält, was daraus bekannt war, und nennt ihn auf der Seite, bis er lesbar ist) | M | 1 |
| L-02 | Aus der beets-`library.db` Aufnahmedatum, Quelle und Instrumental-Kennzeichen übernehmen (gebaut: `kontor beets`) | M | 1 |
| L-03 | Regal: alle Alben nach Jahrzehnt, färbbar nach Cover, Qualität, Lyrics (gebaut) | M | 1 |
| L-04 | Bibliothek als Coverwand und Liste; filtern, sortieren, suchen (gebaut, Sortieren wirkt sofort, #168, ohne Auswahl für Sammelaktionen) | M | 1 |
| L-05 | Albumseite mit Titeln, Lyrics, Tags, Dateien, Verlauf (gebaut; Verlauf als Reiter mit „Rückgängig“, #67) | M | 1 |
| L-06 | Künstlerseite mit Diskografie, Vorhandenes und Fehlendes (gebaut: Seite je Künstler mit Diskografie nach Art, vorhanden oder fehlend, #87; als Coverwand, „Nur Fehlendes“, #169) | M | 5 |
| L-07 | Auswahl über viele Alben, gemeinsame Aktionen | M | 4 |
| L-08 | Auswertung: Formate, Jahre, Genres, Zuwachs (gebaut: eigene Seite, von der Bibliothek verlinkt; Zustand der Sammlung, Balken für Alben je Format, Jahrzehnt und die zehn häufigsten Genres, die übrigen aufklappbar, Zuwachs der letzten 24 Monate, Alben, Titel, Gesamtdauer, #85) | K | 4 |
| L-09 | Wartung: eigene Ansicht mit Vorschlägen, was die Alben brauchen, je Art gezählt; ändern erst mit Vorschau (Eigentümer 21.12.2026: „ein Muss“) (gebaut: Ansicht mit Ordner gegen Pfadregeln, Sonderregel nicht befolgt (z. B. Soundtrack beim Künstler; Eigentümer 21.12.2026: Regel bleibt, eigene Art), nur Schreibweise anders, Tags reichen nicht für den Pfad, fehlende Titel, nicht lesbar, kein Cover, Jahr, gemischte Formate, ohne MusicBrainz-ID, dasselbe Release doppelt, gleiche ID mit anderen Titeln, Ordner ohne Musik (auch leere; Eigentümer 21.12.2026: Kontor soll auf jeden solchen Ordner hinweisen), Liedtexte am alten Ort (nach CD und Titelnummer dem Album gleichen Ordnernamens zugeordnet), Liedtexte als `.txt` (Y-06); nur lesend; ein Ziel, das schon belegt ist oder mehrere Alben wollen, ist kein Vorschlag; gleichnamige Alben trennt `%aunique`, S-06) | M | 1 |

## Eingang

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| E-01 | `auto`: importiert selbst bei sicherem Treffer, sonst wartet das Album auf eine Wahl (gebaut: nach jeder Suche, einmal je Ordner, nicht bei „nur lesen“; ein fehlgeschlagener oder zurückgenommener Import wartet auf dich, ebenso ein Ordner, den ein Rückgängig aus dem Papierkorb oder einem anderen Fach zurückbringt; Vorschau und Einlagern gehen bei den zurückgebrachten von Hand; die eingelagerten Dateien verlassen dabei den Eingang, O-7, #73; eine Vorschau von dir hält `auto` für diesen Ordner an, bis du einlagerst oder der Ordner neu geplant wird; gebaut, #73: was der Import nicht mitnimmt, bleibt im Eingang und lagert `auto` nicht ein) | M | 2 |
| E-02 | `preview`: zeigt Treffer und Plan, ändert nichts (gebaut: die Seite „Eingang“ zeigt die Treffer, ändert beim Ansehen nichts; „Vorschau“ rechnet im Hintergrund den gewählten Treffer aus, oder eine eingetragene ID oder Adresse; darunter steht die Liste der Änderungen, und „Einlagern“ führt genau diese aus) | M | 2 |
| E-03 | `bootleg`: einlagern mit vorhandenen Tags, ohne Suche, gekennzeichnet (Eigentümer 21.12.2026: Kennzeichen `RELEASESTATUS=bootleg`, eingelagert erst nach deiner Bestätigung; gebaut: die Seite „Eingang“ listet sie, „Vorschau“ und danach „Einlagern“ dort bestätigen und lagern im Hintergrund ein, `kontor preview` und `apply` gehen weiter) | M | 2 |
| E-04 | `prepare`: Warteplatz, siehe unten (gebaut: `prepare` steht auf der Seite „Eingang“, wird gesucht und kann verschoben, hochgeladen und eingelagert werden wie `preview`; #78) | M | 3 |
| E-05 | Schwelle für „sicher“ einstellbar, Standard 95 % (gebaut: `sure` in `kontor.yaml`, von 80 bis 100) | M | 2 |
| E-06 | Neue Ordner selbst erkennen; erst anfassen, wenn 30 s nichts mehr geschrieben wurde, einstellbar (Eigentümer 22.12.2026, vorher fest 60 s) (gebaut: der Server bemerkt Schreiben in `auto` und `preview` über inotify (Eigentümer 21.12.2026), sucht nach der Wartezeit (`quiet_for` in `kontor.yaml`, ab 10 s) und 5 s Zugabe ruhige neue oder geänderte Ordner und speichert die Treffer; alle 10 min sieht er trotzdem nach, für Netzlaufwerke, auf denen inotify nichts meldet; Eigentümer 21.12.2026: nur diese beiden Ordner) | M | 2 |
| E-07 | Bis zu fünf Treffer, Unterschiede je Titel sichtbar; andere ID oder URL eingeben (gebaut: `kontor search` sucht und bewertet bis zu fünf Treffer gegen die Tags, `kontor preview` nimmt ID oder Adresse; die Seite „Eingang“ zeigt je gesuchtem Ordner den besten Treffer, die Übereinstimmung, „sicher“ ab der Schwelle (E-05) und die Zahl weiterer, das Feld „oder ID / Adresse“ nimmt eine andere ID oder URL, und die Liste der Änderungen hinter „Ansehen“ bzw. „Vergleichen“ zeigt je Datei und Tag, was neu, entfernt oder geändert wird; „Vorschau“ und „Einlagern“ lagern einen Ordner ein) | M | 2 |
| E-08 | Dateien und Titel nach Name, Länge und Nummer zuordnen, von Hand änderbar; die beste Zuordnung über alle Dateien und Titel zugleich, nicht der Reihe nach (Eigentümer 21.12.2026, Idee aus music-magic) (gebaut: `match` wägt Nummer, Titel oder Dateiname und Länge jeder Datei gegen jeden Titel und nimmt die beste Zuordnung über alle; spricht etwas gegen ein Paar oder entscheidet nichts es, wird abgelehnt; von Hand ändern fehlt) | M | 2 |
| E-09 | Unvollständige Alben importieren können, Fehlendes merken (gebaut: weniger Dateien als Titel werden dem Release zugeordnet, mehr Dateien bleiben ein Fehler; die Suche bewertet die vorhandenen Titel und zeigt „fehlende Titel“; nie automatisch, auch nicht bei 100 %; der Import schreibt die Tags des Release mit der vollen TRACKTOTAL, die Wartung meldet die fehlenden Titel; #55) | M | 2 |
| E-10 | Vorhandenes Album: behalten, ersetzen, zusammenführen; vorher Qualität und Titelzahl vergleichen (gebaut: #59 erkennt ein Album, dessen Zielordner oder MusicBrainz-Release schon im Katalog liegt; `auto` lagert es nicht ein, der Ordner wartet mit dem Grund; seit #98 auch ein Album mit gleichem Künstler und Titel, etwa eine andere Ausgabe; die Seite „Eingang“ zeigt „Schon in der Bibliothek“ und eine Tabelle alt ↔ neu (Titelzahl, Format, Abtastrate, Bittiefe, Bitrate, Länge); `kontor preview` nennt das vorhandene Album; „behalten“ heißt: nichts tun; ersetzen gebaut (#60): auf der Seite „Ersetzen (Vorschau)“, `kontor preview --replace`; eine Änderung legt alle Dateien des vorhandenen Ordners in den Papierkorb und das neue Album an, „Einlagern“ führt beides aus, `kontor undo` holt das alte zurück; nur der Eigentümer, nie `auto`; zusammenführen gebaut: „Fehlende ergänzen (Vorschau)“, `kontor preview --join`, kopiert nur die fehlenden Titel in den Ordner des Albums; #70) | M | 2 |
| E-11 | Mehrere Ordner zugleich importieren, verschieben, löschen (gebaut: mehrere Ordner zugleich in die Vorschau geben und einlagern, #56; verschieben in eine andere Spur und in den Papierkorb als Änderung mit Verlauf, zurückzunehmen mit `kontor undo`, #57; vorher zeigt eine Bestätigungsseite je Ordner Quelle und Ziel und was übersprungen wird; ein eingelagerter Ordner (Import steht) geht nur in den Papierkorb, ein Import gilt nur, solange sein Ordner an seinem Pfad liegt; übersprungen werden auch Ordner mit laufender Vorschau, in der eigenen Spur, mit belegtem Zielordner und, beim Papierkorb, mit laufendem Import) | M | 2 |
| E-12 | Ordner mit mehreren Alben oder Einzeltiteln erkennen und teilen (gebaut: die Suche gruppiert die Dateien nach `MUSICBRAINZ_ALBUMID` und Albumname ohne Disc-Zusatz, leere Werte zählen nicht; auto lagert so einen Ordner nie ein, die Seite zeigt die Gruppen mit Titelzahl, Vorschau und Einlagern bleiben möglich; #61; Teilen gebaut: ein Knopf verschiebt je Album in einen eigenen Ordner `<Ordner> - <Album>` derselben Spur, mit Liedtexten und reinen Unterordnern, der Rest bleibt; eine Änderung, zurücknehmbar; #72) | S | 2 |
| E-13 | Beschädigte Dateien vor dem Import melden (gebaut: die Suche im Eingang prüft jede Datei, `auto` lagert nur heile Ordner ein, die Seite „Eingang“ nennt die beschädigten Dateien, von Hand geht es weiter; FLAC, Ogg und Opus genau, MP3 Lücken und fehlendes Ende, M4A, M4B und WAV nur fehlendes Ende, keinen Rest aus Nullen, WAV ohne Längenangabe und RF64 gar nicht; nennt eine FLAC oder MP3 ihre Länge nicht, bleibt ein Ende genau zwischen zwei Blöcken unerkannt, bei MP3 auch eine Lücke aus ganzen Blöcken; andere Formate ungeprüft; #77) | S | 2 |
| E-14 | `.lrc`, `.elrc`, `.cue`, `.log` und Cover mitnehmen; unbekannte Dateien nie löschen (`.txt`-Liedtexte: Y-06) (gebaut: jede Datei ein Kopierschritt ohne Tags, nach den Titeln, mit Prüfsumme und Undo wie die Titel; `.lrc`/`.elrc` mit dem Namen des neuen Titels, `.cue` und `.log` mit ihrem Namen, ein Bild `cover`/`folder`/`front` als `cover.<endung>`; nur aus dem Albumordner und den Disc-Ordnern; alles andere bleibt im Eingang, die Vorschau nennt es) | M | 2 |
| E-15 | Dateien im Browser hochladen (Eigentümer 22.12.2026: neuer Schreibweg, nur in den Eingang; gebaut: auf der Seite „Eingang“ einen Ordner oder Dateien wählen, dazu das Fach; der Ordner erscheint erst, wenn alles übertragen ist, nie über einem vorhandenen; bricht es ab, bleibt nichts; versteckte Dateien kommen nicht mit, Musik mit Punkt am Anfang schon; #76) | S | 2 |
| E-16 | Fingerabdruck (AcoustID), wenn Tags fehlen; auch als Hinweis für die Zuordnung (E-08) und für Alben aus `prepare` (Eigentümer 21.12.2026: übernehmen) (begonnen: Suche über AcoustID mit `KONTOR_ACOUSTID_KEY` und `KONTOR_ACOUSTID_USER_KEY`, wenn die Tags zu keinem sicheren Treffer führen, auch in `prepare`, #107; offen: Hinweis für die Zuordnung) | S | 3 |
| E-17 | Beim Import ergänzen, wie bisher in beets: Genres von Last.fm (bis 5), Lyrics, Lautheit (ffmpeg), Tonart (keyfinder), Tempo (BPM); Lyrics nur als `.lrc` (Y-03) (gebaut: Lyrics von LRCLIB beim Import, #54; Lautheit als ReplayGain bzw. R128, #69; Tonart mit `keyfinder-cli` und BPM nach dem Verfahren von BPM-Tagger, nur wo sie fehlen, #82; Genres von Last.fm mit `KONTOR_LASTFM_KEY`, einmal je Album, sonst vom Albumkünstler, nur Genre-Namen von MusicBrainz, nur wo sie fehlen, #83) | S | 2 |
| E-18 | Beim Import aufräumen, abschaltbar: Kommentar leeren, eingebettetes Cover entfernen, Cover als `cover.*` (begonnen: beim Import wird ein Cover als `cover.<endung>` mitgenommen, #52; der Schalter fehlt noch; gebaut: Einstellung `tidy` (Standard an) leert beim Import `COMMENT` und entfernt eingebettete Bilder aus der Kopie, aber nur, wenn das Album eine Cover-Datei mitbekommt; `bootleg` bleibt unberührt, die Quelle auch; die Vorschau nennt die Bilder; #58; ohne Cover-Datei wird das eingebettete Cover, Vorderseite vor erstem Bild, bis 20 MB und 64 Megapixel, als `cover.*` herausgelöst; stecken verschiedene oder mehrere Bilder in den Titeln, bleiben sie dort; eine Cover-Datei zählt nur, wenn sie ein lesbares Bild ist, sonst bleibt sie im Eingang; #63) | M | 2 |
| E-19 | IDs von Discogs, Bandcamp, Spotify, Deezer, Beatport, Tidal aus MusicBrainz übernehmen (gebaut: aus den URL-Verknüpfungen des Release, ohne zusätzliche Anfrage, als `DISCOGS_ALBUMID`, `BANDCAMP_ALBUM_ID` (Adresse), `SPOTIFY_ALBUM_ID`, `DEEZER_ALBUM_ID`, `BEATPORT_ALBUM_ID`, `TIDAL_ALBUM_ID`; ohne Verknüpfung bleibt ein vorhandenes Tag; #65) | S | 2 |

## Warteplatz und Eintragshilfe

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| W-01 | Selbst wieder suchen, Abstand einstellbar; „jetzt suchen“ jederzeit (gebaut: nach 1, 3 und 7 Tagen, dann wöchentlich, `search_again`; höchstens zehn Ordner je Durchgang; was sicher gefunden ist, eine Vorschau oder ein Problem hat, wartet auf den Eigentümer, außer Ordnern ohne Namen in den Tags, die der Fingerabdruck finden kann, E-16; „Jetzt suchen“ für gewählte Ordner; #78) | M | 3 |
| W-02 | Quell-URL am Album speichern und in MusicBrainz danach suchen (gebaut: „Quelle“ in der Zeile auf „Eingang“, gilt in jeder Spur, auch nach dem Papierkorb; jede Suche fragt MusicBrainz nach Veröffentlichungen mit dieser Adresse, auch ohne Tags; #79) | M | 3 |
| W-03 | Melden, wenn ein Treffer da ist (gebaut: die Seite „Eingang“ nennt die Ordner oben, #78; Nachricht je Ordner und Treffer einmal, #87) | M | 3 |
| W-04 | Album nach `bootleg` geben, wenn es nie einen Eintrag geben wird (gebaut: „Verschieben“, #78) | M | 3 |
| H-01 | Angaben aus Dateien: Titel, Künstler, Längen, Discs, Cover (gebaut: „Eintragen …“ am Ordner im Eingang; aus Tags, sonst aus Datei- und Ordnernamen, alles änderbar außer den Längen; liegen andere Dateien im Ordner als beim Lesen, fragt Kontor nach; die Bilder werden genannt, hochladen musst du sie bei MusicBrainz, #93) | M | 3 |
| H-02 | Harmony mit URL oder Barcode öffnen (gebaut, #93) | M | 3 |
| H-03 | VGMdb per Bookmarklet, mit Originalschrift, Umschrift und Katalognummer (gebaut: das Lesezeichen liest die offene Seite, jede Sprache ist eine Quelle, #94) | M | 3 |
| H-04 | Discogs über die API (gebaut: Ausgabe über ihre Adresse, `KONTOR_DISCOGS_TOKEN`, #94) | S | 3 |
| H-05 | Quellen nebeneinander, Wahl je Feld, von Hand änderbar (gebaut, #94; gefragt wird nur, wo sie sich unterscheiden, #169) | M | 3 |
| H-06 | Vorher auf vorhandene Einträge prüfen (gebaut: über Barcode, Quelle, Künstler und Titel, nach dem Lesen und jedem Speichern, #93) | M | 3 |
| H-07 | MusicBrainz-Formular ausgefüllt öffnen, Quelle im Bearbeitungskommentar (gebaut, #93; der ganze Eintrag steht vorher daneben, #169) | M | 3 |
| H-08 | Nach dem Absenden die neue ID übernehmen und importieren (gebaut: MusicBrainz führt zurück, dort „Vorschau mit diesem Eintrag“, #93) | M | 3 |
| H-09 | Kontor sendet nie selbst etwas an MusicBrainz ab (gebaut: das Formular schickt dein Browser, dort bestätigst du es, #93) | M | 3 |

## Pflege

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| T-01 | Tags ändern, einzeln und für viele Alben (begonnen: ein Album und seine Titel, mit Vorschau und Rückgängig; offen: viele Alben, mit L-07) | M | 4 |
| T-02 | Mit MusicBrainz abgleichen, Feld für Feld übernehmen | M | 4 |
| T-03 | Einzelne Felder vor dem Abgleich schützen | M | 4 |
| T-04 | Schreibweisen von Künstlern und Genres zusammenführen (begonnen: `artist_language: en` schreibt beim Import den englischen Namen, wo MusicBrainz einen kennt (nie den bürgerlichen, #131), Eigentümer 23.12.2026, #108; alte Alben bleiben) | S | 4 |
| C-01 | Cover suchen, vergleichen, ersetzen; als Datei und eingebettet | M | 4 |
| C-02 | Künstlerbilder verwalten: `artist.jpg` im Künstlerordner, wo es einen gibt; sonst (Soundtracks, Zusammenarbeiten) im Bilderordner für Navidromes `ArtistImageFolder` als `<MusicBrainz-ID>.jpg` (Eigentümer 21.12.2026: beides) | S | 4 |
| C-03 | Hat das Cover Art Archive kein Bild, das Cover über die ISRC eines Titels bei Deezer suchen (Eigentümer 21.12.2026, Idee aus music-magic) | S | 4 |
| C-04 | Disc-Bilder (`disc1.jpg` im Ordner der CD) für mehrteilige Alben, aus dem Cover Art Archive (Bildtyp „Medium“) | S | 4 |
| Y-01 | Lyrics suchen; unsichere Treffer erst nach deinem Ja. Quellen (Eigentümer 21.12.2026): LRCLIB, Genius, Musixmatch aus wrtag; lrc.red, lrcmux, Unison als neue Quellen im wrtag-Fork; KuGou, NetEase, QQ, Genie, stixoi, lyrics.ovh als Plugins. Kontor wählt: synchron vor Klartext, Länge ±3 s, passendes Album. Beim Import (E-17, mit der Auswahl ab Phase 4; davor nur LRCLIB) und als Wartungsvorschlag | M | 4 |
| Y-02 | Text und Zeiten ändern, alle Zeiten verschieben | M | 4 |
| Y-03 | Speichern als `.lrc` neben der Datei (Eigentümer 21.12.2026; nicht im Tag) (begonnen: beim Import als write-Schritt, #54) | M | 4 |
| Y-04 | Als instrumental markieren, dann keine Suche mehr | M | 4 |
| Y-05 | Wortgenaue Lyrics (`.elrc`) erhalten | S | 4 |
| Y-06 | Klartext-Lyrics (`.txt`, von Navidrome als Liedtext gelesen): ohne `.lrc` daneben in eine `.lrc` ohne Zeiten umwandeln; neben einer `.lrc` oder ohne Musik zum Löschen vorschlagen (Eigentümer 21.12.2026); löschen nur in den Papierkorb (A-02) und nie vor der Umwandlung. Erst als Wartungsvorschlag, schreiben mit Phase 2 (Vorschlag gebaut: je Album, wie viele `.lrc` werden und wie viele überflüssig sind) | M | 1/2 |
| S-01 | Pfadregeln in der Schreibweise von beets, mit Bedingungen je Feld; in der Oberfläche änderbar (gebaut: „Wartung“, „Pfadregeln“ schreibt den Abschnitt `paths` in `kontor.yaml`, Eigentümer 23.12.2026; die Fassung davor bleibt daneben, der Rest der Datei unverändert, neue Regeln gelten ab dem nächsten Start; #109) | M | 0/4 |
| S-05 | Tag-Regeln: nur füllen, nie anfassen, immer leeren (gebaut); in der Oberfläche änderbar | M | 0/4 |
| S-06 | `%aunique` unterscheidet gleichnamige Alben (gebaut für die Wartung, wie beets; der Eingang noch nicht. Abweichungen: `albumtype` ist bei Kontor der erste Release-Typ, bei beets oft der zusammengefasste; `releasegroupdisambig` liest Kontor aus keinem Tag, es bleibt leer; trennt kein Feld, nimmt Kontor den Anfang der Release-ID, beets die Zeilennummer seiner Datenbank) | M | 2 |
| S-02 | Regel an echten Alben vorab ansehen, Zahl der betroffenen Ordner (gebaut: Seite „Pfadregeln“ unter „Wartung“: oben ein Album als Beispiel, alt und neu; Regeln eintippen, dann stehen dort die Alben in einem anderen Ordner als heute, belegte Ordner und Alben ohne Pfad; gerechnet aus dem Katalog mit dem ersten Titel je Album, nichts wird verschoben; speichern siehe S-01; #97) | M | 4 |
| S-03 | Umzug als Plan, unterbrechbar, vollständig umkehrbar | M | 4 |
| S-04 | Ordnerbaum ansehen; leere Ordner und fremde Dateien finden (gebaut: Seite „Ordner der Bibliothek“ unter „Wartung“ mit Ordnerbaum, Auffälliges zuerst, Alben und Dateien je Ordner, Liste der fremden Dateien und der leeren Ordner, aus dem letzten Scan und nur lesend; versteckte Ordner fehlen; #99; die Wartung zeigt Ordner, die nur Liedtexte, Bilder und dergleichen halten, mit Zahl der Dateien, nur lesend) | M | 4 |
| Z-01 | Zustand: unvollständig, ohne Cover, ohne Jahr, Dubletten, doppelte Schreibweisen (gebaut in der Wartung, L-09, bis auf doppelte Schreibweisen, T-04; Dubletten nur bei gleicher MusicBrainz-ID, eine ganz fehlende CD fällt nicht auf) | M | 4 |
| Z-02 | Dateien auf Lesbarkeit prüfen, in Ruhezeiten (gebaut: `check_hours`, sonst 2 bis 6 Uhr; jede Datei einmal, danach nur neue und geänderte; Ergebnis in der Wartung; was je Format auffällt, steht bei E-13; #80) | S | 4 |
| Z-03 | Seit dem Import geänderte MusicBrainz-Einträge zeigen (gebaut: Seite „Geänderte Einträge“ unter „Wartung“, eine Zeile je Album; verglichen werden Album, Künstler, Titel, Datum, Land, Label, Nummern und ob es Eintrag und Titel noch gibt, je Album höchstens alle 30 Tage, 30 Alben je Stunde; übernehmen kommt mit T-02, #101) | S | 4 |
| Z-04 | Lautheit (ReplayGain, R128) mit ffmpeg nachberechnen | S | 4 |
| Z-05 | Vorhandene MP3-Alben in besserer Qualität suchen (gebaut: Knopf auf der Seite eines verlustbehafteten oder gemischten Albums, wenn ein Plugin suchen kann; er sucht mit Künstler und Titel unter „Neues“, „Holen“, der Treffer kommt in den Eingang, und dort steht der Vergleich mit dem vorhandenen Album; `auto` hält auch bei gleichem Künstler und Titel an, #98) | K | 5 |
| Z-06 | Doppelte Titel über den Fingerabdruck (AcoustID) finden, auch bei anderen Tags oder Formaten (Eigentümer 21.12.2026, Idee aus music-magic) | S | 4 |

## Nachschub

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| B-01 | Künstler beobachten; Vorschläge aus Bibliothek und Navidrome-Favoriten (gebaut: Vorschläge der Bibliothek und Suche bei MusicBrainz, #87; Favoriten des Navidrome-Benutzers, dessen Anmeldung Kontor hat, #95) | M | 5 |
| B-02 | Profil: Arten, ab Datum, Qualität, melden / nachfragen / sofort holen (gebaut: Arten und ab Datum, #87; Qualität, „melden, du entscheidest“ mit „Holen“ auf der Seite, oder „sofort holen“, #90) | M | 5 |
| B-03 | Release aus mehreren Quellen nur einmal melden; einzelne ausblenden (gebaut: je Veröffentlichungsgruppe einmal, „Ausblenden“; bisher ist MusicBrainz die einzige Quelle, #87) | M | 5 |
| B-04 | Meldungen über Apprise oder Webhook (gebaut: `KONTOR_NOTIFY_URL`; neue Veröffentlichungen beobachteter Künstler und Treffer im Eingang, #87) | S | 5 |
| B-05 | Labels und Reihen beobachten, etwa für Spielemusik (gebaut: Labels über die Suche von MusicBrainz ab dem Jahr des Profils, neu ab seinem Tag, Reihen von Release-Gruppen ganz, #96; offen: Reihen einzelner Releases) | S | 5 |
| P-01 | Plugins als eigene Programme, Sprache beliebig, Schnittstelle versioniert (gebaut: Treiber und Beschreibung, #84; Seite „Holen“ unter „Neues“ mit Reihenfolge, an/aus, Einstellungen und Anmeldung, #88) | M | 5 |
| P-02 | plugin-Plugin: Anmeldung, Suche, Laden, Qualität (gebaut: `plugins/plugin`, gegen ein nachgebautes plugin geprüft, nicht gegen Tidal, #92) | M | 5 |
| P-03 | Reihenfolge der Quellen; schlägt eine fehl, folgt die nächste (gebaut: Adresse und „Ersten Treffer holen“ fragen der Reihe nach, #88) | M | 5 |
| P-04 | Warteschlange mit Fortschritt, Anhalten, Wiederholen; Grenze je Plugin (gebaut: ein Abruf je Plugin, übersteht Neustarts, #88) | M | 5 |
| P-05 | Vor der Übergabe Titelzahl, Längen und Lesbarkeit prüfen; Durchgefallenes mit Begründung zurückhalten (gebaut: „Trotzdem übergeben“ oder „Löschen“, #88) | M | 5 |
| P-06 | Einzelnes Album oder URL von Hand holen (gebaut: Suche mit Trefferliste oder Adresse, #88) | M | 5 |
| P-07 | Nie laden, was schon in gleicher oder besserer Qualität da ist (gebaut: nach Künstler, Titel und Titelzahl; „Trotzdem holen“, #88) | M | 5 |

## Allgemein

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| A-01 | Vor jeder Änderung an Dateien eine Vorschau, außer in `auto` bei sicherem Treffer (gebaut: auf der Seite „Eingang“ lagert „Einlagern“ nur die Änderung ein, die die Vorschau gezeigt hat und die noch die neueste des Ordners ist; Kommandozeile: `preview`, dann `apply`) | M | 2 |
| A-02 | Verlauf aller Änderungen mit Rückgängig, außer eine spätere Änderung betrifft dasselbe; Papierkorb ohne Frist: geleert wird er nur von Hand (Eigentümer 22.12.2026) (gebaut, #67: Seite „Verlauf“ mit „Rückgängig“ und „Zustand davor herstellen“; nach Tagen, ein Durchgang als eine Zeile, #166) | M | 2 |
| A-03 | Nach einem Abbruch (Strom, Neustart) kein halb geändertes Album (gebaut: Reparatur beim Start und vor jedem Schreiben; Tests brechen jede Art von Änderung vor, in und nach jedem Schritt ab) | M | 2 |
| A-04 | `kontor.db` täglich sichern; Verzeichnis aus den Dateien neu aufbaubar (Sicherung gebaut: `backups/` neben `kontor.db`, 7 Tage) | M | 1 |
| A-05 | Seiten unter 300 ms bei voller Größe, gemessen in der CI (gebaut: `TestSpeed`, 7.000 Alben, ein eigener Schritt ohne Race-Detector) | M | 1 |
| A-06 | Keine Ansicht wartet auf Netz oder Platte; Fortschritt erscheint von selbst (gebaut: `serve` liest beim Start und alle `scan_every` neu ein, der Fortschritt steht unter der Navigation und läuft von selbst weiter) | M | 1 |
| A-07 | Navidrome nur die betroffenen Ordner scannen lassen (gebaut: `#66`, `startScan` mit `target` je geändertem Ordner, über 100 Ordner alles; ältere Navidrome-Versionen ohne `target` lesen vermutlich alles ein, nicht geprüft) | M | 2 |
| A-08 | Anmeldung mit Passwort (M), über OIDC (S) (Passwort gebaut: `kontor password`, 30 Tage angemeldet) | M/S | 1/5 |
| A-09 | Ein Docker-Image für amd64 und arm64; PUID und PGID (`Dockerfile` für beide vorbereitet, PUID und PGID gebaut; die CI übersetzt das Programm für beide, baut das Image nur für die Plattform des Runners und veröffentlicht es noch nicht) | M | 0 |
| A-10 | Zugangsdaten nie unverschlüsselt in Log, Sicherung oder Export (gebaut: Anmeldungen der Plugins liegen verschlüsselt in der Datenbank und so auch in deren Sicherung, Schlüssel von Diensten kommen aus der Umgebung und bleiben im Speicher; im Log werden sie ersetzt oder weggelassen; das eigene Passwort liegt nur als bcrypt-Hash vor; einen Export gibt es nicht) | M | 1 |
| A-11 | Oberfläche aus Kante, bedienbar mit Tastatur und am Handy (gebaut; am 23.12.2026 die Seiten bei 390 px ohne Querlauf und jedes Feld beschriftet, geprüft an Testdaten; Tastatur über die üblichen Elemente, dazu die Kürzel aus `DESIGN.md`, #105) | M | 1 |
| A-12 | Andere Dienste: Anfragegrenzen einhalten, bei Ausfall mit wachsendem Abstand wiederholen (gebaut für MusicBrainz: eine Anfrage je Sekunde; bei 429, 5xx und Netzfehlern (keine Verbindung, DNS, Zeitüberschreitung, abgebrochene Antwort) bis zu fünf Versuche mit wachsendem Abstand, mindestens so lang wie `Retry-After`, höchstens eine Minute; eine falsche Adresse oder ein ungültiges Zertifikat nur einmal) | M | 1 |
| A-13 | Dokumentierte HTTP-API | S | 5 |
| A-14 | Antworten anderer Dienste merken, auch „nichts gefunden“, mit einstellbarer Frist; vor Ablauf nicht neu fragen (Eigentümer 21.12.2026, Idee aus music-magic) (gebaut: Suche und Release von MusicBrainz, LRCLIB, Genres von Last.fm, auch „nichts gefunden“; `answers_for` (168h) und `misses_for` (24h), 0s merkt nichts; Fehler nie; `kontor search` und eine verlangte Vorschau mit Release fragen neu; #64) | M | 2 |
| A-15 | Alles bereitstellen, was Navidrome als lose Datei liest (Stand Navidrome 20.12.2026, Standardwerte): Album-Cover `cover.*`, `folder.*`, `front.*`; Disc-Bild `disc*.*`, `cd*.*`; Künstlerbild `artist.*` im Künstlerordner und bis drei Ebenen darüber, `artist.*` im Albumordner, oder im `ArtistImageFolder` nach MusicBrainz-ID oder Name; Liedtexte neben der Datei `.ttml`, `.yaml`/`.yml`, `.elrc`, `.lrc`, `.srt`, `.txt`. Biografien holt Navidrome selbst aus dem Netz (Eigentümer 21.12.2026) | M | 4 |

## Hörbücher und Hörspiele

Eigentümer 21.12.2026. Ziel: jedes Buch ist eine m4b. audiobookshelf liest die Ordner. Heute:
`Audiobooks` 695 Bücher, `AudioDrama` 788, fast alle schon eine m4b; der Eingang
`AudiobooksImport` läuft über auto-m4b (`untagged` 1.275 m4b ohne Tags, `backup` 869 GB
mp3-Originale, `To Sort` 11.152 mp3).

| Nr. | Anforderung | Prio | Phase |
|---|---|---|---|
| G-01 | Mehrere Bibliotheken in `kontor.yaml`, jede mit Art (`music`, `audiobook`), eigenen Ordnern, Eingang und Regeln; `Audiobooks` und `AudioDrama` sind zwei Hörbuch-Bibliotheken. Navidrome sieht nur Musik (begonnen: Liste `libraries` mit eigenem Ordner und Papierkorb, der Eingang ist gemeinsam; Vorschau, Ausführen, Rückgängig und Reparatur je Bibliothek, Regeln für Ordner je Bibliothek; Einlesen und Anzeigen je Bibliothek, `services/books`; ihr Eingang ist der Ordner in `auto`, der wie ihr eigener heißt, `auto/Audiobooks`; die Musik lässt ihn in Ruhe; offen: Wartung, #125) | M | 6 |
| G-02 | Ein Buch ist ein Eintrag: Autor, Sprecher, Reihe und Teil, Titel, Jahr, ASIN, Sprache, Kapitel, Länge, Cover, `desc.txt`, `reader.txt` (gebaut: ein Ordner samt `CD1`, `CD2` ist ein Buch, gelesen aus Tags wie audiobookshelf, `desc.txt` und `reader.txt` gehen vor; mehrere Dateien ohne Kapitel zählen je als eines, Kapitel einer m4b liest `ffprobe`; ohne Tags gelten die Ordnernamen) | M | 6 |
| G-03 | Tags von Audible über Audnexus (ASIN oder Autor und Titel), dazu MusicBrainz, vor allem für Hörspiele; Feld für Feld wählbar wie bei Musik (begonnen: Treiber für Audnexus, Buch und Kapitel nach ASIN und Land, #118; Suche nach Autor und Titel über Audibles eigene, nicht dokumentierte Schnittstelle (Eigentümer 23.12.2026), #135; im Eingang auf Knopfdruck: suchen oder ASIN nachschlagen, Treffer mit Länge neben der eigenen, dann Feld für Feld, Land je Bibliothek (`audible: de`), #125; Cover wählbar, geladen nur von Amazons Bild-Hosts, zu MusicBrainz aus dem Cover Art Archive (mit der Veröffentlichung, ohne eigenen Knopf; hat sie keines, das der Gruppe); Kapitel wählbar, wenn die Längen höchstens 2 s auseinanderliegen; MusicBrainz daneben auf Knopfdruck, ebenso Feld für Feld, ohne ASIN und Beschreibung, Kapitel aus den Titeln bei passender Länge, #125) | M | 6 |
| G-04 | Mehrere Dateien eines Buchs werden eine m4b mit Kapiteln (je Datei eines, oder die von Audible). AAC wird kopiert, sonst einmal nach AAC mit der Bitrate der Quelle, höchstens 128k. Neuer, sechster Schritt „umwandeln“ (Eigentümer 21.12.2026); wo ffmpeg dafür läuft, entscheidet der PR, der ihn baut: `files/apply` darf heute keinen Treiber nutzen, eine Änderung an „Layers“ braucht das Wort des Eigentümers; die Originale kommen erst in den Papierkorb, wenn die m4b geprüft ist (Länge, Kapitel, lesbar bis zum Ende) (begonnen: Zusammenfügen und Prüfen im Treiber, #86; die Änderung, die die m4b einlagert und den ganzen Eingangsordner in den Papierkorb legt, `plan.Book`; im Eingang: Zusammenfügen in `work/` neben `kontor.yaml` als eigener Lauf mit Fortschritt und Abbruch, dann Vorschau, eingelagert erst auf Knopfdruck; Kapitel von Audible zur Wahl) | M | 6 |
| G-05 | Ordner nach dem Schema von audiobookshelf: `Autor/Reihe/Band N - Jahr - Titel {Sprecher}/Titel.m4b`, ohne Reihe `Autor/Jahr - Titel {Sprecher}/…`; als Regeln in `kontor.yaml` (gebaut: `paths` je Bibliothek, das Schema in `kontor.example.yaml`, vom Eingang benutzt) | M | 6 |
| G-06 | `AudiobooksImport` ist der Hörbuch-Eingang mit `auto` und `preview`; fertige m4b (`untagged`) brauchen nur Tags und Ordner (begonnen: Kontor liest, prüft und taggt m4b, #91; der Eingang ist `auto/<Bibliothek>` im gemeinsamen Eingang (Eigentümer 23.12.2026), je Buch ein Ordner; eine fertige m4b wird nicht neu gebaut, die Felder trägt der Eigentümer ein; mehrere m4b in einem Ordner und lose Dateien werden gezeigt, nicht eingelagert; nennen die Dateien eines Ordners verschiedene Alben oder Autoren, fragt Kontor vor dem Einlagern nach (#155); ebenso bei Audiodateien neben Unterordnern, die nicht wie CDs heißen; Felder von Audible nach G-03; ein sicheres Buch lagert Kontor selbst ein (Eigentümer 24.12.2026): jede Datei nennt dieselbe ASIN, denselben Titel ohne CD oder Teil und dieselben Autoren, die Länge weicht höchstens eine Minute von Audible ab, das Kontor dafür von selbst nur mit der ASIN fragt; sonst wartet es, und die Liste nennt den Grund; offen: `preview`) | M | 6 |
| G-07 | Wartung: mehr als eine Datei oder keine m4b, keine ASIN, kein Cover, Ordner nicht nach G-05 (heute 56 mit `[ ]`, 448 mit `01.01 - `), `desc.txt` nicht in UTF-8 (heute 427 in ISO-8859-1), Originale in `backup`, deren m4b geprüft in der Bibliothek liegt (gebaut: je Bibliothek eine Seite, die alles davon zeigt außer den Originalen in `backup` (eigene Seite), dazu Bücher, deren Tags für den Ordner nicht reichen; behoben werden auf Knopfdruck `desc.txt` und der Ordner samt Namen der m4b, viele auf einmal nach einer Vorschau, einzeln oder als ganzer Durchgang zurückzunehmen; ein Buch, neben oder über dem noch eine Datei liegt, die dazugehören kann, bleibt, und die Seite nennt die Datei und was von Hand zu tun ist; gebaut: Ordner `backup` in `kontor.yaml`, je Ordner darin eine Änderung in den Papierkorb und zurück, die Seite `/wartung/originale` mit Prüflauf, einem Knopf je geprüftem Original und vielen auf einmal (angehakt, eine gemeinsame Vorschau, ein Lauf mit Abbruch, als Durchgang zurückzunehmen), und die Zuordnung Original ↔ Buch: sicher, unsicher, keine, sicher nur, was ganz belegt ist: Autor und Titel reichen nicht, wenn mehrere so heißen; unbekannte Dateien, geschätzte Längen, Widersprüche in ASIN, Name oder Zahlen und unbekannte Wörter und Ungelesenes machen unsicher) | M | 6 |
| G-08 | Seiten: Regal und Bibliothek je Bibliothek, Buchseite mit Kapiteln statt Titeln (gebaut: je Bibliothek eine Coverwand mit Suche und Ordnung nach Autor, Reihe oder Titel, die Ansicht „Nach Reihe“, und die Buchseite mit Befunden und weiteren Bänden, #168) | S | 6 |

## Nicht dabei

Player, Playlists, Videos, Podcasts, mehrere Nutzer mit eigenen Bibliotheken,
Schreiben in die Datenbank von Navidrome, Umgehen von Cloudflare oder Kopierschutz.

## Entschieden

| Frage | Antwort (20.12.2026) |
|---|---|
| Name | Kontor |
| Unterbau | wrtag, Go |
| Sichtbarkeit | vorerst privat; GPL-3.0 |
| `auto` | importiert selbst, wenn die Übereinstimmung hoch genug ist |
| `bootleg` | unverändert einlagern |
| `prepare` | Warteplatz |
| `preview` | nur Vorschau |
| `backup` | der Ordner der MusicInbox: gibt es für Kontor nicht (`AudiobooksImport/backup`: G-07) |
| Ordnerstruktur | die heutige, siehe unten; Vorhandenes zieht nicht von selbst um |
| Startseite | Regal |
| Tags | Musik: nur aus MusicBrainz, keine andere Quelle schreibt Tags (Hörbücher: G-03) |
| Regeln | Pfade, Ersetzungen und Tag-Regeln stehen in `kontor.yaml`, nichts ist fest eingebaut |
| Hörbücher (21.12.2026) | in Kontor, als Bibliotheken mit Art; Tags von Audible (Audnexus) und MusicBrainz; umwandeln nach m4b; Ordner nach audiobookshelf (G-01 bis G-08) |

## Ordnerregeln

Voreinstellung in `kontor.example.yaml`, aus der beets-Konfiguration. Gemessen an der Bibliothekskopie: 4.464 Alben entsprechen genau,
526 mit Zusatz wie `[Remastered]`, 1.582 Soundtracks liegen nicht unter `Soundtracks`, 42
weichen sonst ab.

| Art | Pfad |
|---|---|
| Album | `Albumkünstler/[Jahr] Album[ [Zusatz]]/Disc.Nr - Titel` |
| Verschiedene | `Various Artists/[Jahr] Album[ [Zusatz]]/Disc.Nr Künstler - Titel` |
| Soundtrack | `Soundtracks/[Jahr] Album/Disc.Nr ` zwei Leerzeichen, dann `Künstler - Titel` |

- Gleicher Ordnername für zwei Alben: Zusatz aus Art, Jahr, Land oder Label, wie `%aunique`.
- Im Pfad wird `_`: führender und schließender Punkt, Steuerzeichen, `/`, `<>:"?*|`. Aus è–ë wird
  e, aus ì–ï i, aus â–æ a, aus ò–ö und ø o.

Neue Soundtracks liegen damit unter `Soundtracks` (Bedingung `albumtypes: soundtrack`).

## Offen

Bis du anders entscheidest, gilt die Annahme.

| Nr. | Frage | Annahme | Nötig vor |
|---|---|---|---|
| O-2 | Wo landen Alben aus `bootleg`? | In der normalen Ordnerstruktur, gekennzeichnet | Phase 2 |
| O-6 | Bricht eine Änderung mitten im Album ab: zu Ende führen oder zurücknehmen? | Zu Ende führen; geht das nicht, zurücknehmen; geht auch das nicht, Album sperren und melden | Phase 2 |
| O-7 | Was geschieht nach dem Import mit dem Ordner im Eingang? | Entschieden (Eigentümer 22.12.2026): „Dateien werden entweder beim importieren verschoben oder manuell gelöscht. Kontor löscht nicht automatisch.“ Gebaut, #73: dieselbe Änderung kopiert in die Bibliothek und legt danach die unveränderten Originale in den Papierkorb; der Rest bleibt, ein leerer Ordner verschwindet; „Rückgängig“ holt sie zurück | Phase 2 |
| O-8 | Tags, die MusicBrainz nicht liefert: behalten oder entfernen? | Behalten; geleert werden die Liste `remove` und ein alter Zusatz, Disc-Untertitel oder Sampler-Vermerk, weil deren Fehlen etwas aussagt | Phase 2 |
| O-9 | Angaben, die nur Kontor kennt (bootleg, instrumental, Quelle), auch in die Dateien schreiben? | Ja, wenn das Album ohnehin geschrieben wird | Phase 2 |
| O-10 | Ein neues Album macht einen vorhandenen Ordnernamen mehrdeutig: umbenennen oder melden? | Nur melden | Phase 2 |
| O-5 | Wen zuerst beobachten? | Vorschlagsliste ab 3 Alben (563), du hakst ab | Phase 5 |
