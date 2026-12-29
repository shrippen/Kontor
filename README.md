# Kontor

Verwaltet eine Musiksammlung im Ganzen, auch Hörbücher: neue Musik annehmen und taggen, fehlende Releases
holen, Tags, Cover, Lyrics und Ordner pflegen. Ein Container, gedacht neben Navidrome. Go, auf
Grundlage von [wrtag](https://github.com/sentriz/wrtag).

Lizenz GPL-3.0, Quellcode auch des Images: [github.com/shrippen/Kontor](https://github.com/shrippen/Kontor).

| Datei | Inhalt |
|---|---|
| [KONZEPT.md](KONZEPT.md) | Warum, Abläufe, Technik, Plugins, Phasen, Risiken |
| [LASTENHEFT.md](LASTENHEFT.md) | Anforderungen mit Nummer und Priorität, Entscheidungen |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Bausteine, Schichten, wohin Neues gehört (Englisch) |
| [DESIGN.md](DESIGN.md) | Ansichten und Bedienung |
| [UMSTIEG.md](UMSTIEG.md) | Umstieg von beets, Schritt für Schritt |
| [skizzen/index.html](skizzen/index.html) | Klickbare Skizze (im Browser öffnen, Daten erfunden) |

## Installation

Das Image (amd64 und arm64) ist `ghcr.io/shrippen/kontor`: `latest` ist das neueste Release, `edge` der Entwicklungsstand (`main`). Bis zum ersten Release gibt es nur `edge`: `KONTOR_TAG=edge` in `.env`. Vorlage [docker-compose.example.yml](docker-compose.example.yml); mit `KONTOR_TAG=1.2` in `.env` bleibt man bei einer Version. Selbst bauen (BuildKit nötig): `docker build -t kontor .`

Das Image ist signiert. Prüfen mit [cosign](https://docs.sigstore.dev/), `<digest>` steht in der Ausgabe von `docker pull`:

    cosign verify ghcr.io/shrippen/kontor@<digest> \
      --certificate-identity-regexp '^https://github\.com/shrippen/Kontor/\.github/workflows/ci\.yml@refs/(heads/main|tags/v.*)$' \
      --certificate-oidc-issuer https://token.actions.githubusercontent.com

Vor dem ersten Start gehört `kontor.yaml` ins Konfigurationsverzeichnis (Vorlage `kontor.example.yaml`), danach setzt `docker compose exec kontor kontor password` das Passwort. Cover, Disc-Bilder und Künstlerbilder wählt man je Album bzw. Künstler nach einer Suche aus; für Künstler ohne eigenen Ordner braucht es `artist_images`. Eingang, Bibliothek und Papierkorb liegen am besten in einem Volume; wer `backup` (Originale der Hörbücher) einträgt, braucht auch dafür eines; die Wartung der Hörbücher führt dann zu „Originale“, wo geprüfte Originale in den Papierkorb kommen: eines je Knopf, oder alle angehakten einer Seite (je 200) nach einer gemeinsamen Vorschau in einem Lauf, der sich abbrechen und als Ganzes zurücknehmen lässt. Ab dem ersten Wegräumen liegt darin die leere Datei `.kontor-backup`; bitte liegen lassen: An ihr erkennt Kontor, dass die Platte eingehängt ist, ohne sie holt „Rückgängig“ nichts zurück (das nächste Wegräumen legt sie neu an). Während einer Änderung dort kommt `.kontor-open-<Nr>` dazu. Ging eine der beiden verloren, nennt die Fehlermeldung den Pfad, unter dem sie neu anzulegen ist; das nur, wenn dort wirklich die Platte der Originale eingehängt ist. Ohne Container gilt der Ordner aus `KONTOR_CONFIG`, sonst `/config`; `make run` nimmt `./config`.

**HTTPS:** Vor Kontor gehört ein Proxy mit eigenem Hostnamen (z. B. `kontor.example.org`). Er leitet an `127.0.0.1:8080` weiter, lässt `Host` unverändert, setzt `X-Forwarded-Proto: https` und überschreibt dabei einen Wert vom Client. Er muss große, lange Uploads zulassen (nginx `client_max_body_size`, Traefik `readTimeout`), sonst bricht das Hochladen ab. Kontor setzt selbst `Content-Security-Policy`, `X-Frame-Options`, `X-Content-Type-Options` und `Referrer-Policy`; setzt der Proxy sie auch, soll er sie weglassen oder durchreichen (eine zweite Richtlinie gilt zusätzlich und kann Seiten sperren). Läuft die Sitzung eines Anmeldedienstes vor Kontor (z. B. Pangolin) ab, tun Formulare samt Suche nichts, bis man die Seite neu lädt: Der Browser blockiert die Weiterleitung auf den anderen Host. Ohne HTTPS sind Passwort und Anmeldung im Netz mitlesbar. Ein eigener Hostname, weil Cookies je Hostname gelten, nicht je Port. Läuft der Proxy selbst im Container, teilt er statt `ports:` ein Docker-Netz mit Kontor (Ziel `kontor:8080`).

## Benutzung

`kontor serve` zeigt die Sammlung im Browser (Regal, Bibliothek, Albumseite, Eingang, Wartung, Verlauf; je Hörbuch-Bibliothek aus `libraries` ein Regal mit Buchseiten; Hörbücher aus `auto/<Ordner der Bibliothek>` fügt der Eingang zu einer m4b zusammen und lagert sie auf Knopfdruck ein, sichere Bücher von selbst; in `preview/<Ordner der Bibliothek>` nie von selbst; ein Buch lässt sich zwischen beiden verschieben), sonst arbeitet Kontor auf der Kommandozeile. In `kontor.yaml` stehen auch die Regeln für Ordner, Dateinamen und Tags. Jede Zeile im Eingang sagt, seit wann ihr Ordner wartet, das Neueste steht oben. Der Eingang erneuert sich im Browser selbst und sagt, wenn eine Vorschau oder ein Einlagern fertig ist; Angehaktes und Getipptes bleibt, dann bietet die Seite „Liste erneuern“ an. Was scheitert, sagt Kontor auf jeder Seite in einem Satz, auch auf den Fehlerseiten; die Meldung im Original ist zugeklappt darunter. War MusicBrainz bei einer Vorschau überlastet oder nicht erreichbar, versucht Kontor sie nach 5, 15 und 60 Minuten selbst noch einmal und nennt die Uhrzeit; ein Klick zum Ordner, eine neue Suche oder Änderungen an seinen Dateien beenden das, eingelagert wird dabei nichts. Solange `read_only: true` gilt, ändert Kontor keine Musikdatei. Lautheit und Tempo beim Import, das Nachberechnen der Lautheit sowie Kapitel und Zusammenfügen der Hörbücher brauchen `ffmpeg`, die Tonart dazu `keyfinder-cli` (beide im Container dabei). Liegt der Papierkorb auf einem anderen Dateisystem als Eingang oder Bibliothek, braucht Kontor `rsync` (auch dabei).

„Suchen“ im Kopf jeder Seite (`Strg`+`K`, am Mac `Cmd`+`K`) findet Seiten, Alben, Künstler, Bücher und Aktionen. Eine Aktion ändert nichts: Sie führt auf ihre Seite.

In der Bibliothek lassen sich viele Alben wählen, ihre Tags zusammen ändern, Liedtexte suchen und `.txt` in `.lrc` umwandeln; „Wartung → Schreibweisen“ führt verschieden geschriebene Künstler und Genres zusammen. „Pfadregeln“ zeigt je Art (Album, Single oder EP, mehrere Discs, Sampler, Soundtrack) an einem Beispiel, wohin es käme und welche Regel greift, und nennt Regeln, die nie greifen. Alben ziehen nach den Pfadregeln um („Umziehen“ am Album und in der Auswahl, „Wartung“, „Pfadregeln“), mit Liedtexten, Covern und allem anderen in ihrem Ordner. Verlangen die Regeln je CD einen Ordner und liegen CDs flach in einem Ordner, gehen Cover, `.cue` und `.log` wie beim Einlagern zur ersten CD, alles Übrige in den Albumordner darüber; ein unterbrochener Umzug lässt sich fortsetzen. Alles zeigt erst eine Vorschau und lässt sich im Verlauf als Ganzes zurücknehmen. Ändert sie mehr als fünf Alben (Tags, Schreibweisen, Lautheit, Umzug), geht auch „Erst an 5 Alben“ (nicht, wenn der Umzug von fünf allein einen Ordner in zwei Schreibweisen ließe oder bei der Lautheit noch die übrigen einer Probe warten): ansehen, bei Bedarf „Probe zurücknehmen“, dann die übrigen ändern. Die übrigen hält Kontor nur bis zur nächsten Vorschau oder zum Neustart bereit; inzwischen geänderte (etwa durch das Schreiben der Lautheit) brauchen eine neue Vorschau.

Ein Import heißt im Verlauf wie sein Album („Album – Künstler“), ohne Albumtitel wie der Ordner. Die Seite „Verlauf“ listet alle Änderungen mit der Zeit, zu der sie ausgeführt wurden oder scheiterten (sonst der ihrer Vorschau), die späteste zuerst. Wo ein Rückgängig erst nach einer anderen Änderung geht, nennt die Zeile diese. „Rückgängig“ und bei festgefahrenen Änderungen „Zustand davor herstellen“ tun nach einer Bestätigung, was `kontor undo` und `kontor retry` tun.

Die Seite „Papierkorb“ (von der Wartung aus, `/papierkorb`) zeigt je Änderung, was dort noch liegt, warum, seit wann und wie groß; „Zurücklegen“ ist dasselbe „Rückgängig“. Offene Änderungen (läuft, hängt) und solche, deren Rückgängig offen ist, stehen mit ihrem Zustand dabei; ihre Dateien nicht löschen. Was keine eigene Zeile hat, etwa Kopien einer gescheiterten Änderung, die Kontor selbst zurückgenommen hat, steht als Summe darüber. Fehlt der Ordner eines Papierkorbs oder ist von dem, was dort lag, nichts mehr da und er liegt auf einem anderen Gerät als zuvor (nach einem Neustart: er ist ganz leer), sagt die Seite, dass sein Laufwerk fehlen kann. Kontor leert nichts.

| Befehl | Aufgabe |
|---|---|
| `kontor serve` | Server starten |
| `kontor search <Ordner>` | Releases suchen, die ein Ordner im Eingang sein kann |
| `kontor preview [--replace\|--join] <Ordner> [Release-ID oder -Adresse]` | Import planen, mit MusicBrainz oder den eigenen Tags; `--replace` legt das Album, das die Seite „Eingang“ als vorhanden nennt (am Zielordner oder an derselben Veröffentlichung), im selben Schritt in den Papierkorb (der Ordner muss vorher vom laufenden Server gesucht sein; ohne Release gilt der der Seite, ein anderer wird abgelehnt); `--join` kopiert stattdessen nur die Titel, die diesem Album fehlen, in dessen Ordner |
| `kontor show <Nr>` | Schritte einer Änderung zeigen |
| `kontor apply <Nr>` | Plan ausführen; ein Import legt danach die unveränderten Originale aus dem Eingang in den Papierkorb, was er nicht mitnimmt, bleibt |
| `kontor undo <Nr>` | Zurücknehmen; geht nicht, wenn eine Datei seitdem geändert wurde |
| `kontor retry <Nr>` | Festgefahrene Änderung weiter zurücknehmen, nachdem das Hindernis weg ist |
| `kontor changes` | Verlauf |
| `kontor adopt [Name]` | Diese Bibliothek gilt (mit Name eine aus `libraries` in `kontor.yaml`, sonst die Musik): einmal bei einer leeren, bei einer mit Name immer einmal, auch nach dem Umbenennen, oder wenn ihre Datei `.kontor-library` fehlt; ein leerer Ordner bekommt keinen Namen, der noch zu einem anderen Ordner gehört (er könnte ein leerer Einhängepunkt sein); schreibt diese Datei in die Bibliothek, darum nur mit `read_only: false` |
| `kontor scan` | Neues und Geändertes in der Bibliothek einlesen, danach in jeder aus `libraries`; `kontor serve` tut das selbst beim Start und alle `scan_every` (Voreinstellung 6h). Solange der Scan der Musik läuft, warten `apply`, `undo`, `retry` und `adopt` und sagen das; bei den Hörbüchern nur, solange Kontor deren Ordner auflistet |
| `kontor rebuild` | Das Verzeichnis neu aufbauen: jedes Album und Buch neu aus den Dateien lesen, vorher eine Kopie `backups/kontor-before-rebuild.db`; nach einem Abbruch bleibt sie (mit Datum gemeldet), bis ein Lauf ganz durchläuft. Verlauf, Warteplatz, Regeln, Beobachtung, Anmeldungen und die Prüfung auf Schäden bleiben. Nur bei gestopptem Server (im Container: `docker compose run --rm <Dienst> rebuild`); eine nicht eingehängte Bibliothek bleibt, wie sie war. Abgebrochen: noch einmal aufrufen |
| `kontor restore` | Die Kopien von `kontor.db` auflisten |
| `kontor restore <Kopie>` | Eine Kopie zurückspielen, genannt mit Name oder Pfad; nur bei gestopptem Server. Die Kopie wird vorher geprüft, die bisherige Datenbank bleibt als `kontor.db.before-<Zeit>` daneben |
| `kontor beets <library.db>` | Aufnahmedatum, Quelle und Instrumental-Kennzeichen aus beets übernehmen, Abweichungen zeigen |
| `kontor token` | Tokens der HTTP-API zeigen; `kontor token new [--write] <Name>` erzeugt eines (nur jetzt angezeigt; mit `--write` darf es Vorschauen einlagern und Änderungen zurücknehmen), `kontor token revoke <Nr>` widerruft |
| `kontor password` | Passwort für die Seiten setzen (zweimal, nicht angezeigt; meldet alle ab); im Container `docker exec -it <Name> kontor password` |

**Navidrome:** Mit der Adresse unter `navidrome:` in `kontor.yaml` lässt Kontor nach Import, Ersetzen und Rückgängig die betroffenen Ordner einlesen (nicht bei `read_only`) und liest stündlich, welche Künstler dieser Benutzer als Favorit markiert hat (auch bei `read_only`; Vorschläge unter „Neues“, Reiter „Beobachtet“). Die Anmeldung eines Navidrome-Administrators steht nur in Umgebungsvariablen:

| Variable | Inhalt |
|---|---|
| `KONTOR_NAVIDROME_USER` | Benutzer |
| `KONTOR_NAVIDROME_PASSWORD` | Passwort |

**Reihen:** Unter „Hörbücher“, Ansicht „Nach Reihe“, und auf der Buchseite sagt Kontor, welche Bände fehlen und welcher wann erscheint, mit Link zur Seite bei Audible. Es fragt erst auf Knopfdruck (je Reihe oder alle) und schickt Audible dafür die ASINs der Bücher, mit dem Land der Bibliothek; einmal Gefragtes erneuert es höchstens wöchentlich in den Ruhestunden. Teilt Audible eine Reihe auf (je Zyklus), zählt Kontor jede Teilreihe für sich. Eine Reihe ohne ASIN findet es nicht.

**Künstler:** Unter „Neues“, Reiter „Beobachtet“, beobachtest du Künstler, Labels und Reihen (Vorschläge: die Favoriten des Benutzers `KONTOR_NAVIDROME_USER` in Navidrome und Albumkünstler mit mindestens 3 Alben, oder eine Suche bei MusicBrainz). Kontor fragt ihre Veröffentlichungen einmal am Tag und zeigt, was neu oder angekündigt ist und in der Bibliothek fehlt; je Künstler wählst du Arten, ab wann, und ob Kontor Neues nur meldet oder über ein Plugin sofort holt, samt Qualität. „Holen“ steht auch an jeder fehlenden Veröffentlichung. Das geht auch bei `read_only`. Sollen Meldungen hinausgehen (neue Veröffentlichungen, Treffer für Alben in `prepare`), steht die Adresse einer Apprise-API (`…/notify/<Schlüssel>`) oder eines Webhooks in `KONTOR_NOTIFY_URL`; sie ist ein Geheimnis und steht in keiner Datei. Ohne sie bleibt nur die Seite.

**Entdecken:** Der Menüpunkt „Entdecken“ schlägt nur Musik vor, die fehlt: Künstler ohne eigenes Album in der Sammlung (auch wenn sie als Gast oder auf einem Sampler vorkommen), die denen der Sammlung ähneln (ListenBrainz, Deezer, mit `KONTOR_LASTFM_KEY` auch Last.fm; dafür verlangt Last.fm ein Pro-Konto), und Studioalben, die von den eigenen Künstlern fehlen (MusicBrainz). Gewichtet wird nach den Hörzahlen aus Navidrome, sonst nach der Zahl der Alben. In `check_hours` fragt Kontor je Nacht nach höchstens 25 Künstlern und merkt sich die Antworten vier Wochen; „Jetzt suchen“ tut dasselbe sofort, auch bei `read_only`. Nach außen gehen nur MusicBrainz-ID bzw. Name der Künstler, keine Hörzahlen. Geholt oder beobachtet wird nichts von selbst; Vorschläge lassen sich ausblenden und zurückholen. Aus: `discover: false`.

**Nachschub:** Plugins liegen je in einem Ordner unter `plugins/` im Konfigurationsordner ([plugins/README.md](plugins/README.md)); der Reiter „Holen“ unter „Neues“ holt damit Alben. Geladenes prüft Kontor selbst (in `staging/`) und übergibt es an `auto` im Eingang; bei `read_only` wird nichts geholt. Anmeldungen und Einstellungen der Plugins stehen verschlüsselt in `kontor.db`, der Schlüssel nur in der Umgebung. Kontor sperrt Plugins mit Landlock in ihren Ordner ein, mit Grenzen ([plugins/README.md](plugins/README.md)): nur installieren, wenn du dem Autor traust.

| Variable | Inhalt |
|---|---|
| `KONTOR_SECRET_KEY` | Schlüssel für Geheimnisse: `openssl rand -base64 32`. Ohne ihn gehen nur Plugins ohne Anmeldung und Einstellungen |

**Falsche Dateiendung:** Passt der Inhalt einer Datei nicht zu ihrem Namen (ein FLAC namens `.mp3`), erkennt Kontor das am Dateianfang und liest sie als das, was sie ist. „Wartung“, „Falsche Dateiendung“ berichtigt je Album nur die Endung, erst mit Vorschau, im Verlauf zurückzunehmen; Tags, Ton und Dateien daneben bleiben. In eine falsch benannte Datei schreibt Kontor keine Tags. Läse Kontor unter der richtigen Endung weniger als unter dem alten Namen (etwa bei ID3-Tags davor oder dahinter), behält die Datei ihren Namen. Sie, wie auch DSF, lässt sich dann weder bearbeiten noch einlagern, bis ein anderes Programm sie umgewandelt oder das fremde Tag entfernt hat; verschieben, Papierkorb und Rückgängig gehen. Navidrome kann dabei Wertungen und Playlisten verlieren. Im Eingang behält die Datei ihren Namen und bekommt die Endung beim Einlagern; `auto` wartet auf dich. Hörbücher sind nicht dabei.

**Eingang:** Die Zahl im Menü zählt wie Reiter und Startseite alle Zeilen; der Satz darunter teilt sie in bereit, in Arbeit und „braucht dich“. `J`/`K` gehen über alle Zeilen; `Enter` klappt die markierte auf, in der offenen fragt es die Vorschau an (beim Hörbuch öffnet es seine Seite).

**Hineinhören:** Auf der Albumseite spielt ein Knopf je Titel oder das ganze Album; die Leiste unten spielt beim Blättern weiter, `P` hält an. Was der Browser nicht kann (etwa ALAC, WMA, AIFF, WavPack), wandelt `ffmpeg` beim Abspielen in MP3, höchstens zwei Titel zugleich. Ein Proxy muss dafür lange Antworten durchlassen. Navidrome erfährt davon nichts. Auch im Eingang (Titel eines Ordners, auch beim Zuordnen), bei doppelten Alben (beide Fassungen eines Titels, das Umschalten behält die Stelle), bei Liedtexten (die Zeile läuft mit, ein Klick springt, beim Bearbeiten „Zeit setzen“; Ungespeichertes bleibt im Tab, auch wenn sich die Datei ändert, bis du es übernimmst oder verwirfst) und bei Hörbüchern (Kapitel anspielen, die Leiste nennt das laufende; Kontor merkt sich keine Stelle). Versteckte Dateien und Links aus einem Ordner hinaus spielt der Eingang nicht.

**Herkunft:** Auf der Albumseite steht unter „Herkunft“, welche Ausgabe Kontor beim Einlagern genommen hat und warum, welche Kandidaten es gab und woher jedes Feld, das Cover und die Liedtextdateien stammen. Für Alben, die davor oder ohne Kontor kamen, ist nichts festgehalten.

**Instrumental:** Das Kennzeichen je Titel oder Album (keine Liedtextsuche mehr) steht nur in Kontor. Es folgt auch einer außerhalb von Kontor umbenannten Datei, wenn Größe und Änderungszeit gleich bleiben.

**Cover beim Einlagern:** Bringt ein Album weder eine Cover-Datei noch ein Bild in den Titeln mit, fragt die Vorschau das Cover Art Archive nach dem Cover genau der gewählten Ausgabe (nicht in `bootleg`) und legt es als `cover.*` dazu. Sie zeigt es vorher, oder sagt, dass es keins gibt oder das Archiv nicht antwortete; das Einlagern hält das nicht auf.

**Titel zuordnen:** Weiß Kontor nicht sicher, welche Datei welcher Titel ist, oder stimmt seine Zuordnung nicht, sagst du es im Eingang unter „Titel zuordnen“ je Datei selbst. Ein neues Album, dessen Name ein anderes Album schon trägt, bekommt den Zusatz aus `%aunique` deiner Pfadregeln; das vorhandene behält seinen Namen und steht in der Wartung.

**Ausgaben:** Passen mehrere Ausgaben eines Albums gleich gut, gilt zuerst, was die Tags nennen (Release-ID, Barcode, Katalognummer), dann `prefer_release` in `kontor.yaml` (Status, Land, Format, früheste oder neueste; Vorgabe: offiziell, früheste). Kontor sieht dafür auch die anderen Ausgaben derselben Gruppe bei MusicBrainz an. Bleiben zwei gleich und würden sie verschieden geschrieben, wartet das Album auf deine Wahl.

**Genres:** Mit einem API-Schlüssel von Last.fm in der Umgebungsvariable `KONTOR_LASTFM_KEY` bekommen Titel ohne Genre beim Import welche (`genres:`); ohne Schlüssel keine. Last.fm verlangt dafür ein Pro-Konto, sonst bleibt das Genre leer und „Gesundheit“ sagt es. Unter `tags:`, `genres:` in `kontor.yaml` führt `map` Genres zusammen („Pop Rock“ zu „Rock“) und `drop` lässt sie weg, beim Import und nach einer Vorschau auch über die Bibliothek („Wartung“, „Tag-Regeln“; im Verlauf als Ganzes zurückzunehmen).

**Fingerabdruck:** Mit zwei Schlüsseln von [AcoustID](https://acoustid.org), dem einer Anwendung in `KONTOR_ACOUSTID_KEY` und dem deines Kontos in `KONTOR_ACOUSTID_USER_KEY` (ab 1. Januar 2027 verlangt), sucht Kontor Alben, deren Tags zu keinem sicheren Treffer führen, über den Klang der Dateien (`fingerprint:`, Programm `fpcalc`; nicht in `bootleg`, höchstens 40 Dateien). Dabei gehen Fingerabdruck und Länge jeder Datei an AcoustID. Die Seite „Eingang“ nennt solche Funde; ohne Albumname und Künstler in den Tags lagert Kontor sie nie von selbst ein. Lassen Tags, Namen und Längen offen, welche Datei welcher Titel ist, hilft der Klang beim Zuordnen.

**Tags gegen den Klang:** Mit `check_sound: true` und denselben zwei Schlüsseln fragt Kontor in `check_hours` je Nacht für höchstens 100 Alben AcoustID, was die Dateien wirklich sind (Voreinstellung aus; auch bei `read_only`). Es gehen nur Fingerabdruck und Länge jeder Datei an AcoustID, keine Namen. Nennt AcoustID sicher Aufnahmen, deren Titel alle nicht gemeint sein können (kein gemeinsames Wort außer Füllwörtern, keine ähnliche Schreibweise, dieselbe Schrift; „[untitled]“ u. Ä. zählt nicht), und nicht die ID aus den Tags, steht das Album unter „Wartung“ („Klingt nach einer anderen Aufnahme“) mit dem Weg zum Abgleich; ausblenden geht. Bei gleichem Titel und Künstler meldet Kontor nur, wenn AcoustID ausschließlich Live-Veröffentlichungen kennt und weder Albumart noch Album oder Titel „live“, „unplugged“, „in concert“, „en vivo“, „Konzert“ o. Ä. sagen, oder umgekehrt ein als live geführtes Album nach Studio klingt; beides nur bei Titeln mit Aufnahme-ID. Gleicher Titel mit anderem Künstler gibt keinen Hinweis (Klassik: Komponist gegen Interpret), ein Cover unter dem Namen des Originals fällt also nicht auf. Übersetzte Titel („Der Frühling“, gehört als „Spring“) und manche Schreibweisen (Kurz- und Langzeichen, „Öl“ und „Oel“, „Part II“ und „Part Two“) erkennt Kontor nicht als gleich und meldet sie. Unveränderte Dateien fragt Kontor erst nach einem halben Jahr wieder, nicht lesbare oder vom Dienst abgelehnte nach drei Tagen, hinter den anderen.

**Abgleich:** Jedes Album lässt sich mit seinem Eintrag bei MusicBrainz oder einem anderen Release abgleichen (auf der Albumseite oder unter „Wartung“, „Geänderte Einträge“): Du wählst Feld für Feld, siehst die Vorschau und schreibst dann. „Schützen“ hält ein Feld je Album von jedem Abgleich und vom Ersetzen aus dem Eingang fern. Die Tag-Regeln änderst du unter „Wartung“, „Tag-Regeln“.

**Eigener MusicBrainz-Spiegel:** `musicbrainz:` in `kontor.yaml` (Vorlage in `kontor.example.yaml`): `url` und `per_second` (1 bis 50; bei musicbrainz.org nur 1). Zur Adresse gehört der Pfad, meist `/ws/2/`: Ohne ihn schlagen Anfragen fehl, oder Ausgaben gelten als unbekannt, was Kontor sich bis zu 30 Tage merkt. Ein Spiegel ohne Suchindex kann keine Suche beantworten. Links auf den Seiten, das Formular zum Eintragen und das Cover Art Archive bleiben bei musicbrainz.org.

**Künstlernamen:** Welchen Namen Kontor beim Einlagern schreibt und beim Abgleich vorschlägt, richtet sich nach dem Land des Künstlers bei MusicBrainz (`artist_language` in `kontor.yaml` oder „Wartung“, „Künstlernamen“): `original` lässt ihn, `script` übersetzt nur andere Schriften (久石譲 → Joe Hisaishi), `en` auch lateinische Namen (Česká filharmonie → Czech Philharmonic). Vorgabe ist `en`; DE, AT, CH und XG (DDR) behalten den Namen, englischsprachige Länder und Künstler ohne Land nur `script`. Vorhandene Alben ändern sich nicht. Die frühere Zeile `artist_language: en` startet nicht mehr: Zeile löschen (Vorgabe) oder den Abschnitt schreiben, den die Meldung nennt.

**Eintragen bei MusicBrainz:** Discogs als Quelle braucht deinen Zugangsschlüssel (Discogs, Einstellungen, Entwickler) in `KONTOR_DISCOGS_TOKEN`. VGMdb liest dein Browser mit einem Lesezeichen; Kontor zeigt unter „Eintragen …“, wie du es einrichtest.

Die Seiten antworten erst nach der Anmeldung. Nach fünf falschen Passwörtern eines Absenders (IPv4-Adresse oder IPv6-/64) in einer Viertelstunde lehnt Kontor seine Anmeldungen ab, nach 20 aus einem IPv6-/48 jede aus diesem /48, nach 100 von allen zusammen jede, solange weiter falsch geraten wird; wer angemeldet ist, bleibt es. Ein Neustart von `kontor serve` hebt die Sperre auf.

**OIDC:** Neben dem Passwort geht die Anmeldung über einen OpenID-Connect-Anbieter: `oidc:` in `kontor.yaml` (Vorlage in `kontor.example.yaml`: Issuer, Client-ID, Adresse von Kontor, wer darf), das Client-Secret nur in `KONTOR_OIDC_SECRET`. Als Rückkehr-Adresse trägt der Anbieter `<url>/anmelden/oidc/zurueck`. Wer nicht unter `allowed` steht, kommt nicht hinein; die Liste leer heißt niemand. Wer gestrichen wird, ist mit dem Neustart abgemeldet, und API-Tokens, die er so angemeldet erzeugt hat, gelten nicht mehr (`kontor token` zeigt sie als `barred`). Ist der Anbieter nicht erreichbar, geht das Passwort weiter.

**Was läuft:** Das Zeichen im Kopf jeder Seite zählt, was Kontor gerade tut; ein Klick zeigt Laufendes mit Fortschritt und Wartendes. Es aktualisiert sich selbst; auf einer ruhigen Seite kann es bis zu einer Minute dauern, bis neue Arbeit erscheint. Auch Prüfungen, Sicherung und Suchen zählen, ab einer Sekunde Dauer.

**HTTP-API:** Unter `/api/v1/` lesen Skripte Alben (`albums`, `albums/<Ordner>`), Eingang (`inbox`), Verlauf (`history`), laufende Aufträge (`jobs`), Neuigkeiten (`news`), Hörbücher (`books`, `books/<Bibliothek>/<Ordner>`) und den Zustand (`health`) als JSON und starten das Einlesen (`POST scan`) und die Suche (`POST inbox/search`). Sie kennt nur ein Token (`Authorization: Bearer …`, keine Cookies), erzeugt unter „Wartung“, „API-Zugänge“, oder mit `kontor token new`. Darf es auch schreiben (Häkchen oder `kontor token new --write`), lagert es außerdem genau die gelesene Vorschau ein (`inbox/previews/<Nr>`, dann `POST …/confirm`) und nimmt eine Änderung zurück (`POST history/<Nr>/undo`); vorhandene Tokens dürfen das nicht. Ein neues Passwort widerruft die Tokens nicht. Beschreibung: [openapi.yaml](internal/web/openapi.yaml), auch unter `/api/v1/openapi.yaml`.

```
curl -H "Authorization: Bearer $TOKEN" "https://kontor.example.org/api/v1/albums?per_page=10"
```

**Absender hinter einem Proxy:** Ohne Einstellung sieht Kontor nur den Proxy: Alle teilen sich eine Grenze, und ein Fremder kann dich aussperren. Darum in `kontor.yaml` eintragen, von welcher Adresse der Proxy bei Kontor ankommt (Adresse oder Netz):

```yaml
trusted_proxies: [172.18.0.2]
```

Nur von dort glaubt Kontor `X-Forwarded-For`. Wer hier steht, kann sich als beliebiger Absender ausgeben: am besten die feste Adresse des Proxys (Compose: `ipv4_address`), nicht das ganze Netz. Mit einem Eintrag hier den Port nie offen veröffentlichen (`-p 8080:8080`): Docker kann fremde Verbindungen mit dem Gateway als Absender weiterreichen.

| Aufbau | Eintragen |
|---|---|
| Caddy im Container, gemeinsames Docker-Netz | Adresse von Caddy |
| Pangolin: Newt oder Traefik im Docker-Netz mit Kontor | Adresse des Containers, der Kontor anspricht |
| Proxy auf dem Rechner, Kontor nur an `127.0.0.1` veröffentlicht | Gateway des Docker-Netzes |

Ohne feste Adresse die Netze (bei zwei beide eintragen, mit Komma getrennt): `docker network inspect <Netz> -f '{{range .IPAM.Config}}{{.Subnet}} {{end}}'`, für das Gateway `.Gateway` statt `.Subnet`.

Der Proxy muss `X-Forwarded-For` überschreiben oder die Adresse des Clients anhängen. Caddy und Traefik tun das selbst, nginx braucht `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`. Steht davor noch ein Proxy (CDN), muss er ebenfalls eingetragen sein, und der innere muss ihm vertrauen.

Im Zeitfenster `check_hours` (Voreinstellung 02:00 bis 06:00) liest `kontor serve` die Dateien der Bibliothek, um beschädigte zu finden; jede einmal, danach nur neue und geänderte.

**Lautheit:** Auf der Albumseite („Lautheit berechnen (gleich laut)“) oder unter „Wartung“ (Befund „Lautheit fehlt“, für alle) misst Kontor die Titel mit `ffmpeg`, zeigt je Album die Vorschau und schreibt erst auf Knopfdruck: ReplayGain zum Pegel `loudness_target`, für Opus R128 zu -23 LUFS; „Rückgängig“ im Verlauf. Die CDs eines Albums werden nur gemeinsam geschrieben; die Vorschau einer CD allein lehnt auch `kontor apply` ab.

**Gesundheit:** „Wartung“, „Gesundheit“ zeigt beschädigte Dateien, gesperrte Ordner, den letzten Scan, den freien Platz je Laufwerk (Warnung unter 50 GB) und die Größe des Papierkorbs mit Verlauf (gezählt wie auf der Seite „Papierkorb“; durfte Kontor dort Ordner nicht lesen, steht ihre Zahl dabei), wann andere Dienste zuletzt geantwortet haben, hängende Änderungen und die letzte Sicherung der Datenbank. Gemessen wird stündlich; Warnungen zählen im Menü bei „Wartung“. Antwortet ein Laufwerk nicht, startet Kontor trotzdem, nach höchstens einer halben Minute, und zeigt es hier.

**Bericht:** Mit `report: daily` oder `weekly` in `kontor.yaml` schickt Kontor um 8 Uhr (wöchentlich montags) über `KONTOR_NOTIFY_URL`, was seit dem letzten Bericht neu eingelagert, ergänzt oder ersetzt wurde und was scheiterte, was im Eingang wartet und wovor „Gesundheit“ warnt. Ohne etwas davon kommt nichts. Die Seite „Gesundheit“ zeigt eine Vorschau, den nächsten Termin und den letzten Versand. War Kontor zur Uhrzeit aus, folgt beim nächsten Start ein Bericht; höchstens einer je Tag. Nach `kontor restore` oder mit falsch gehender Uhr kann am selben Tag ein zweiter kommen.

**Fehler melden:** „Gesundheit“, „Diagnosebericht“ zeigt Fassung, Einstellungen, Zahlen und die Art der letzten Fehler als Text zum Herunterladen oder Kopieren, ohne Namen, Pfade, Adressen, Schlüssel und Fehlertexte. Kontor verschickt ihn nicht; vor dem Weitergeben ansehen.

**Doppelte Titel:** Im selben Zeitfenster nimmt `fpcalc` den Klang der ersten halben Minute jeder Datei auf, nur auf diesem Rechner, und vergleicht. Eine reine Tag-Änderung durch Kontor braucht keine neue Aufnahme. „Wartung“, „Doppelte Titel“ zeigt, was gleich klingt, auch in anderem Format oder mit anderen Tags; Gruppen lassen sich aus- und wieder einblenden. Einzelne Titel werden nie entfernt.

**Umgewandelte Dateien:** Im selben Zeitfenster misst `ffmpeg` bei verlustfreien Dateien ab 44,1 kHz, ob die Höhen scharf an einer Stelle enden, an der MP3- und AAC-Encoder abschneiden (15,5 bis 20,5 kHz). Ein einzelner Pfeifton zählt nicht. Endet so die Mehrheit der messbaren Titel eines Albums, nennt die Wartung es „Vermutlich aus MP3 oder AAC“, je Album auszublenden, bis seine Dateien anders messen. Eine Vermutung: MP3 in bester Qualität fällt oft nicht auf, ein hartes Filter beim Mastern sieht genauso aus. Bei doppelten Alben schlägt Kontor nie vor, ein unverdächtiges verlustfreies Album für ein solches zu entfernen, und ein verlustbehaftetes nicht allein wegen seines Formats; die Vergleichsseite nennt den Verdacht. Ausgeblendete gelten nicht als verdächtig.

**Bessere Qualität:** „Wartung“, „Bessere Qualität“ listet Alben mit verlustbehafteten Titeln (schlechteste Bitrate zuerst) und vermutlich umgewandelte; „So lassen“ blendet eines aus. „Bessere Fassung suchen“ fragt die Plugins nach einer verlustfreien, nur auf Klick und je Album. Das Geholte ersetzt nichts von selbst: Im Eingang wählst du „Ersetzen (Vorschau)“. Die Vorschau warnt, wenn ein Titel fehlt, schlechter oder beschädigt ist, vielleicht eine andere Aufnahme ist, keiner besser ist, eine Datei vermutlich aus MP3 oder AAC stammt oder sich das nicht messen ließ. Als derselbe Titel gilt dieselbe Aufnahme oder derselbe Name, auf 7 Sekunden gleich lang. Ein Gast in Klammern („(feat. Bo)“) darf dabei fehlen. Ohne Klammern („feat. Bo Remix“), mit Gedankenstrich oder weiterer Klammer darin („(feat. Bo – Live)“) kann dahinter eine Fassung stehen: Dann, und bei anders geschriebenen Gästen, fragt die Vorschau „andere Aufnahme?“. „(feat. Bo Remix)“ erkennt sie nicht als Fassung. Dateien ohne Titel-Tag werden am Dateinamen (ohne Akzente) oder an der Nummer erkannt. Sehr kurze oder stille Stücke, die sich nicht messen lassen, werden erst gemeldet, wenn es mehr sind als gemessene. Für einen unlesbaren oder beschädigten alten Titel zählt ein heiler neuer als besser; hat der geringere Qualität (beschädigtes FLAC, heiles MP3), warnt die Vorschau trotzdem. Ist ein unlesbarer am Dateinamen oder an der Nummer nicht wiederzuerkennen, sagt sie das. Das alte Album geht mit allen Dateien in den Papierkorb, auch Liedtexten, Cover und den Bewertungen in MP3-Dateien.

**Doppelte Alben:** „Doppelte Alben suchen“ auf derselben Seite zeigt Alben, deren jede Aufnahme auch in einem anderen Album liegt, nebeneinander, mit Vorschlag: das unbeschädigte Album, dann das mit mehr Titeln, sonst das vollständige, verlustfrei vor verlustbehaftet, mehr Bit, höhere Abtast- oder Bitrate, Studioalbum vor Sampler; sonst wählst du. Du wählst auch, wenn das zu entfernende einen Titel in besserer Fassung hat (Bitrate: mehr als 10 %). Ausnahme: Ein beschädigtes Album geht für das heile, auch mit besseren heilen Titeln; die Seite sagt das. Das gilt nicht, wenn das heile verdächtigt wird, aus MP3 oder AAC zu stammen, und das beschädigte nicht: dann geht keines. Nichts ist vorausgewählt. Was du bestätigst, geht mit allen Dateien seiner Ordner in den Papierkorb, je Album eine Änderung, zusammen rücknehmbar; übertragen wird nichts. Der Ordner über einem Disc-Ordner („CD1“) geht als Ganzes, wenn kein anderes Album darin liegt, er nicht oberste Ebene ist und wie das Album heißt, nicht wie der Künstler; die Rückfrage nennt, was mitgeht und was liegen bleibt. Leere Unterordner bleiben. Kein Vorschlag bei Bootlegs, Links, fehlendem Fingerabdruck, unlesbaren Titeln, wenn das Bleibende beschädigt wäre oder die Ordner nicht sicher ein Album sind. Beim Befund „Doppelt“ führt „Vergleichen“ (Wartung und Albumseite) in dieselbe Suche und zeigt nur dieses Album.

Solange `kontor serve` läuft, legt Kontor einmal am Tag eine Kopie von `kontor.db` in `backups/` neben die Datei und behält die letzten sieben. Jede Kopie wird ganz gelesen und geprüft, bevor sie gilt; ein Fehler steht im Log. Die Klang-Fingerabdrücke fehlen darin; sie werden nach einer Wiederherstellung neu aufgenommen. Von den Bildern zur Auswahl bleiben nur deine hochgeladenen und die einer offenen Vorschau; die gefundenen suchst du neu. Mit `database_copy` in `kontor.yaml` kommt die Kopie zusätzlich in einen zweiten Ordner, am besten auf einer anderen Platte; den Ordner muss es schon geben. Die erste Kopie legt dort die Datei `.kontor-copies` an. Fehlt sie später, ist wohl die Platte nicht eingehängt: Es gibt keine Kopie, und „Gesundheit“ zeigt den Ordner als fehlend. Ebenso bei einer anderen Platte an derselben Stelle. Ist der Ordner richtig, legst du die Datei dort leer an oder leerst sie.

**Zurückspielen:**

1. Server beenden (`docker compose stop <Dienst>`).
2. `docker compose run --rm <Dienst> restore` zeigt die Kopien, `docker compose run --rm <Dienst> restore kontor-2026-12-26.db` nimmt eine davon.
3. Server starten. Das Zurückspielen selbst bewegt keine Musik; der nächste Scan gleicht das Verzeichnis mit den Dateien ab.
4. Kontor lagert vorerst nichts von selbst ein, denn es weiß nicht mehr, was du seit der Kopie zurückgenommen hast. Sieh auf der Seite „Eingang“ nach, was in `auto` liegt, und gib es dort mit „Wieder von selbst einlagern“ frei. Bis dahin holt es auch keine neuen Alben beobachteter Künstler.
5. Downloads, die beim Anlegen der Kopie noch liefen oder warteten, stehen als „angehalten“ im Reiter „Holen“ unter „Neues“. Setze nur fort, was nicht schon gekommen ist. Was seit der Kopie geladen und zurückgehalten wurde, kennt Kontor nicht mehr; die Dateien bleiben in `staging/` neben `kontor.yaml`.

Wer hineinkommt, bleibt wie zuletzt: Es gelten das Passwort und die API-Tokens der ersetzten Datenbank, nicht die der Kopie, und alle sind abgemeldet. Ist die ersetzte beschädigt, gilt nur, was sich daraus lesen lässt: Fehlen die Tokens, brauchst du neue; fehlt das Passwort, gilt das der Kopie. Hast du es seitdem geändert, setze es mit `kontor password` neu. Jeder andere Fehler, etwa ein voller Datenträger, bricht den Befehl ab, und nichts ist geändert. Lautet die Meldung trotz freiem Platz immer wieder „nothing changed: take over who gets in“, ist `kontor.db` auf seltene Weise beschädigt: Lege sie samt `kontor.db-wal` und `kontor.db-shm` beiseite und spiele die Kopie erneut zurück; dann gelten deren Passwort und keine Tokens. Bei „the copy is damaged“ nimm eine andere Kopie.

Was Kontor nach der Kopie getan hat, fehlt im Verlauf und lässt sich dort nicht mehr zurücknehmen; die alten Dateien liegen weiter im Papierkorb. Lief beim Anlegen der Kopie gerade eine Änderung, stellt Kontor an den Dateien fest, wie sie ausging. Nur wenn sie halb getan ist, steht sie als „hängt“ im Verlauf.

War es die falsche Kopie: `kontor restore` mit dem Pfad von `kontor.db.before-<Zeit>` holt den Stand davor zurück.

## Entwickeln

Voraussetzung: Go 1.27.5 (`go.mod`), für `make lint` auch `pipx`. `make check`, `make build` (Ergebnis `bin/kontor`). Die Oberfläche kommt aus [Kante](https://git.arianw.de/shrippen/Kante); `tools/sync-kante.sh <Kante/docs/v1>` holt einen neuen Stand ins Programm.

## Lizenz

[GPL-3.0](LICENSE), wie [wrtag](https://github.com/sentriz/wrtag), auf dem Kontor aufbaut.
