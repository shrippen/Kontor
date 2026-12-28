# Changelog

Die Release-Notes von Kontor, das Neueste zuerst. Der Abschnitt einer Version ist zugleich der
Text ihres Releases auf Gitea.

## [Unreleased]

Die erste Version: Kontor nimmt neue Musik und Hörbücher an, taggt und sortiert sie ein und pflegt
die Sammlung. Jede Änderung zeigt vorher eine Vorschau und lässt sich zurücknehmen; nur sichere
Treffer in `auto` lagert Kontor von selbst ein.

#### Neu
- Eingang mit vier Fächern (`auto`, `preview`, `prepare`, `bootleg`), Suche bei MusicBrainz, auf Wunsch über den Klang (AcoustID).
- Bibliothek: Tags einzeln und für viele Alben ändern, Cover, Künstlerbilder, Liedtexte, Lautheit, Umzug nach eigenen Pfadregeln.
- Hörbücher: mehrere Dateien zu einer m4b mit Kapiteln zusammenfügen, Daten von Audible oder MusicBrainz.
- Neues: Künstler, Labels und Reihen beobachten, über Plugins holen.
- Auf Wunsch (`check_sound`) prüft Kontor nachts über AcoustID, ob die Tags zum Klang passen.
- Bessere Qualität: verlustbehaftete Alben auflisten, eine verlustfreie Fassung holen; beim Ersetzen warnt die Vorschau, was verloren ginge.
- Entdecken: ähnliche Künstler und Studioalben, die der Sammlung fehlen.
- Suche auf jeder Seite (`Strg`+`K`) nach Seiten, Alben, Künstlern, Büchern und Aktionen.
- Albumseite „Herkunft“: warum diese Ausgabe gewählt wurde und woher jedes Feld stammt.
- Verlauf mit „Rückgängig“ für jede Änderung; nach einem Absturz bringt Kontor angefangene Änderungen selbst in Ordnung.
- Anmeldung mit Passwort oder OpenID Connect, HTTP-API zum Lesen, die auch Suche und Einlesen startet und mit einem
  Token, das schreiben darf, Vorschauen einlagert und Änderungen zurücknimmt.
- Hineinhören im Browser: Alben, Eingang, doppelte Alben, Liedtexte (mit „Zeit setzen“) und Hörbuchkapitel.
- Docker-Image für amd64 und arm64.

#### Hinweis
- Voreingestellt ist `read_only: true`: Kontor ändert keine Musikdatei, bis du es ausschaltest.
