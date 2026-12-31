"""The demo's internet: an HTTP(S) proxy that answers for MusicBrainz, the Cover Art
Archive, LRCLIB, Audible, Audnexus, ListenBrainz, Deezer and Ticketmaster itself and refuses everything
else. It never connects anywhere.

    Kontor ──CONNECT host──► Proxy ──TLS with its own CA──► answer from services.yaml
                               └─ unknown host: 403, a line "DENY host" in net.log
"""
import json
import re
import ssl
import subprocess
import threading
import unicodedata
from datetime import date, timedelta
from http import HTTPStatus
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlsplit

import yaml

import build
import catalog

# Audible's path of a product; below it the ASIN of one.
PRODUCTS = "/1.0/catalog/products"

MB = "musicbrainz.org"
ARCHIVE = "coverartarchive.org"
LRCLIB = "lrclib.net"
AUDIBLE = "api.audible.de"
AUDNEXUS = "api.audnex.us"
PICTURES = "m.media-amazon.com"
LISTENBRAINZ = "labs.api.listenbrainz.org"
DEEZER = "api.deezer.com"
TICKETMASTER = "app.ticketmaster.com"
HOSTS = (MB, ARCHIVE, LRCLIB, AUDIBLE, AUDNEXUS, PICTURES, LISTENBRAINZ, DEEZER, TICKETMASTER)
# Invented places near the spot of kontor.yaml: name, city, latitude, longitude.
VENUES = (("Nebelhalle", "Musterstadt", 50.1, 10.1), ("Kellerklub Ost", "Beispielheim", 49.8, 10.4),
          ("Alte Weberei", "Probstfeld", 50.4, 9.6))
# Invented artists the demo lacks, named as similar to those it has.
SIMILAR = ("Kupferwald", "Marit Sollberg", "Die Hafenboten", "Nachtkiosk", "Oleander Park", "Feldpost Neun")
SIMILAR_EACH = 3
CERT_DAYS = "3650"
# A search result: how much of the asked words a name must have.
ENOUGH = 0.6
BEST_SCORE = 100


def openssl(*args):
    subprocess.run(["openssl", *args], check=True, capture_output=True)


class Certs:
    """A CA made at the start and one certificate per host."""

    def __init__(self, folder):
        folder.mkdir(parents=True, exist_ok=True)
        self.ca = folder / "ca.pem"
        key, extensions = folder / "ca.key", folder / "leaf.ext"
        openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", str(key), "-out", str(self.ca),
                "-days", CERT_DAYS, "-subj", "/CN=Kontor demo CA",
                "-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign")
        self.contexts = {}
        for host in HOSTS:
            leaf, request = folder / f"{host}.pem", folder / f"{host}.csr"
            extensions.write_text(f"subjectAltName=DNS:{host}\nextendedKeyUsage=serverAuth\n")
            openssl("req", "-newkey", "rsa:2048", "-nodes", "-keyout", str(folder / f"{host}.key"),
                    "-out", str(request), "-subj", f"/CN={host}")
            openssl("x509", "-req", "-in", str(request), "-CA", str(self.ca), "-CAkey", str(key),
                    "-CAcreateserial", "-days", CERT_DAYS, "-extfile", str(extensions), "-out", str(leaf))
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            context.load_cert_chain(leaf, folder / f"{host}.key")
            self.contexts[host] = context


def words(text):
    plain = unicodedata.normalize("NFKD", str(text)).encode("ascii", "ignore").decode().lower()
    return set(re.findall(r"[a-z0-9]+", plain))


def share(asked, there):
    asked = words(asked)
    return len(asked & words(there)) / len(asked) if asked else 0.0


def field(query, name):
    """The value of name:"..." or name:(...) or name:word in a Lucene query."""
    found = re.search(rf'(?<![a-z]){name}:(?:"((?:[^"\\]|\\.)*)"|\(([^)]*)\)|(\S+))', query)
    if not found:
        return ""
    return next(g for g in found.groups() if g is not None).replace("\\", "")


class World:
    """The fake services' answers."""

    def __init__(self, root):
        self.root = root
        world, extra = build.load()
        self.series = extra["series"]
        self.albums = catalog.albums(world, extra)
        data = yaml.safe_load((root / "services.yaml").read_text(encoding="utf-8"))
        self.releases = {self.albums[r["album"]].release_id(r["edition"]): (self.albums[r["album"]], r["edition"])
                         for r in data["releases"]}
        self.lyrics = data["lyrics"]
        self.books = [{**book, "publisher": extra["publisher"]} for book in data["books"]]

    def known(self):
        return {album.id: album for album, _ in self.releases.values()}.values()

    # ---- MusicBrainz ----

    def search(self, query, limit):
        title, artist = field(query, "release"), field(query, "artist")
        group, maker = field(query, "rgid"), field(query, "arid")
        if not (title or group or maker):
            return []
        hits = []
        for album, edition in self.releases.values():
            score = share(title, album.title) if title else 1.0
            if artist:
                score = (score + share(artist, album.artist)) / 2 if share(artist, album.artist) >= ENOUGH else 0
            if score < ENOUGH or (group and group != album.group_id) or (maker and maker != album.artist_id):
                continue
            tracks = field(query, "tracks")
            fits = not tracks or int(tracks.split("^")[0]) == len(album.tracks)
            hits.append({**catalog.summary(album, edition), "score": int(score * BEST_SCORE) - (0 if fits else 10)})
        return sorted(hits, key=lambda h: -h["score"])[:limit]

    def artists(self, query):
        found = {a.artist_id: a for a in self.known() if share(query, a.artist) >= ENOUGH}
        return [{"id": i, "name": a.artist, "country": catalog.COUNTRY, "score": BEST_SCORE} for i, a in found.items()]

    # ---- Concerts ----

    def events(self, query):
        """One concert of each artist asked for, at one of VENUES."""
        out = []
        for artist in re.findall(r"arid:([0-9a-f-]+)", query):
            n = sum(artist.encode())
            name = VENUES[n % len(VENUES)][0]
            out.append({"id": catalog.mbid("event", artist), "name": f"Live: {name}", "time": "20:00:00",
                        "life-span": {"begin": upcoming(n)},
                        "relations": [{"type": "main performer", "artist": {"id": artist}},
                                      {"type": "held at", "place": {"id": catalog.mbid("place", name), "name": name}}]})
        return {"count": len(out), "events": out}

    def places(self, query):
        out = [{"id": catalog.mbid("place", name), "name": name, "area": {"name": city},
                "coordinates": {"latitude": str(lat), "longitude": str(lon)}}
               for name, city, lat, lon in VENUES if catalog.mbid("place", name) in query]
        return {"count": len(out), "places": out}

    def ticketmaster(self, path, query):
        if path.endswith("/attractions.json"):
            name = query.get("keyword", "")
            return {"_embedded": {"attractions": [{"id": catalog.mbid("attraction", name), "name": name}]}}
        if not path.endswith("/events.json"):
            return None
        ident = query.get("attractionId", "")
        n = sum(ident.encode())
        name, city, lat, lon = VENUES[(n + 1) % len(VENUES)]
        show = {"id": ident, "name": "Tour", "url": f"https://www.example.org/{ident}",
                "dates": {"start": {"localDate": upcoming(n + 40), "localTime": "19:30:00"}, "status": {"code": "onsale"}},
                "_embedded": {"venues": [{"name": name, "city": {"name": city}, "country": {"countryCode": "DE"},
                                          "location": {"latitude": str(lat), "longitude": str(lon)}}]}}
        return {"_embedded": {"events": [show]}, "page": {"totalPages": 1}}

    def musicbrainz(self, path, query):
        parts = path.removeprefix("/ws/2/").split("/")
        kind, ident = parts[0], parts[1] if len(parts) > 1 else ""
        if kind == "event":
            return self.events(query.get("query", ""))
        if kind == "place":
            return self.places(query.get("query", ""))
        if ident:
            return self.one(kind, ident)
        if "artist" in query:
            return self.of_artist(kind, query["artist"], int(query.get("offset", "0")))
        return self.searched(kind, query.get("query", ""), int(query.get("limit", "25")))

    def one(self, kind, ident):
        if kind == "release":
            found = self.releases.get(ident)
            return catalog.release(*found) if found else None
        if kind != "artist":
            return None
        return next(({"id": ident, "name": a.artist} for a in self.known() if a.artist_id == ident), None)

    def of_artist(self, kind, artist, offset):
        if kind == "release":
            hits = [catalog.summary(a, e) for a, e in self.releases.values() if a.artist_id == artist]
            return {"release-count": len(hits), "releases": hits[offset:]}
        if kind != "release-group":
            return None
        groups = [catalog.group(a) for a in self.known() if a.artist_id == artist]
        return {"release-group-count": len(groups), "release-groups": groups[offset:]}

    def searched(self, kind, query, limit):
        if kind == "release":
            hits = self.search(query, limit)
            return {"count": len(hits), "releases": hits}
        if kind == "artist":
            return {"artists": self.artists(query.strip('"'))}
        if kind in ("label", "series", "release-group"):
            return {f"{kind}s": [], "count": 0}
        return None

    # ---- Covers, lyrics, books ----

    def picture(self, name):
        path = self.root / "covers" / f"{name}.jpg"
        return path.read_bytes() if path.is_file() else None

    def archive(self, path):
        parts = path.strip("/").split("/")
        if len(parts) < 2:
            return None
        kind, ident = parts[0], parts[1]
        if kind == "release-group":
            ident = next((r for r, (a, _) in self.releases.items() if a.group_id == ident), "")
        if ident not in self.releases:
            return None
        if len(parts) > 2:
            return self.picture(ident)
        address = f"https://{ARCHIVE}/{kind}/{parts[1]}/front-1200"
        return {"images": [{"front": True, "types": ["Front"], "comment": "", "image": address,
                            "thumbnails": {"1200": address}}]}

    def lyric(self, query):
        for song in self.lyrics:
            if share(query.get("artist_name", ""), song["artist"]) < 1 or song["title"] != query.get("track_name"):
                continue
            lines = list(enumerate(song["lines"]))
            synced = "\n".join(f"[00:{(i + 1) * song['step']:02d}.00] {line}" for i, line in lines if i < 2)
            return {"albumName": song["album"], "duration": song["seconds"], "syncedLyrics": synced,
                    "plainLyrics": "\n".join(song["lines"])}
        return None

    def audible(self, query):
        if "asins" in query:
            asked = query["asins"].split(",")
            return {"products": [p for p in map(self.shop_product, asked) if p]}
        asked = f"{query.get('author', '')} {query.get('title', '')}"
        hits = [b for b in self.books if share(asked, f"{b['author']} {b['title']}") >= ENOUGH]
        return {"products": [product(b) for b in hits]}

    def shop_product(self, asin):
        """A book of the shelf or of a series, as asked for by its ASIN."""
        for name, series in self.series.items():
            of = [{"asin": series["asin"], "title": name}]
            for volume in series["volumes"]:
                if volume["asin"] == asin:
                    return {"asin": asin, "title": volume["title"], "language": "german", "release_date": release(volume),
                            "format_type": "unabridged", "series": [{**of[0], "sequence": str(volume["part"])}]}
        return next((product(b) for b in self.books if b["asin"] == asin), None)

    def volumes(self, asin):
        """A series: the ASINs of its books and their numbers."""
        series = next((s for s in self.series.values() if s["asin"] == asin), None)
        if series is None:
            return None
        return {"product": {"asin": asin, "relationships": [
            {"asin": v["asin"], "sequence": str(v["part"]), "relationship_type": "series",
             "relationship_to_product": "child"} for v in series["volumes"]]}}

    def audnexus(self, path):
        parts = path.strip("/").split("/")
        book = next((b for b in self.books if len(parts) > 1 and b["asin"] == parts[1]), None)
        if book is None:
            return None
        if parts[-1] == "chapters":
            return {"isAccurate": False, "chapters": [], "runtimeLengthMs": book["minutes"] * 60000}
        out = {"asin": book["asin"], "title": book["title"], "authors": [{"name": book["author"]}],
               "narrators": [{"name": book["narrator"]}], "releaseDate": f"{book['year']}{catalog.DATE_TAIL}",
               "language": "german", "publisherName": book["publisher"], "summary": f"<p>{book['description']}</p>",
               "image": f"https://{PICTURES}/{book['asin']}.jpg", "runtimeLengthMin": book["minutes"]}
        if book["series"]:
            out["seriesPrimary"] = {"name": book["series"], "position": str(book["part"])}
        return out

    # ---- Similar artists ----

    def similar(self, of):
        """A few of SIMILAR, which ones depending on the artist."""
        first = sum(of.encode()) % len(SIMILAR)
        return [SIMILAR[(first + i) % len(SIMILAR)] for i in range(SIMILAR_EACH)]

    def listenbrainz(self, query):
        names = self.similar(query.get("artist_mbids", ""))
        return [{"artist_mbid": catalog.mbid("artist", n), "name": n, "score": len(names) - i}
                for i, n in enumerate(names)]

    def deezer(self, path, query):
        """A search finds exactly the name asked for; its ID stands for the name."""
        if path == "/search/artist":
            name = query.get("q", "")
            return {"data": [{"id": int(catalog.mbid("deezer", name)[:8], 16), "name": name, "nb_fan": 1000}]}
        parts = path.strip("/").split("/")
        if len(parts) == 3 and parts[0] == "artist" and parts[2] == "related":
            return {"data": [{"id": i + 1, "name": n} for i, n in enumerate(self.similar(parts[1]))]}
        return None

    def answer(self, host, path, query):
        """A dict (JSON), bytes (a picture) or None (not found)."""
        if host == MB:
            return self.musicbrainz(path, query)
        if host == ARCHIVE:
            return self.archive(path)
        if host == LRCLIB and path == "/api/get":
            return self.lyric(query)
        if host == AUDIBLE and path == PRODUCTS:
            return self.audible(query)
        if host == AUDIBLE and path.startswith(PRODUCTS + "/"):
            return self.volumes(path.rsplit("/", 1)[1])
        if host == AUDNEXUS:
            return self.audnexus(path)
        if host == LISTENBRAINZ and path == "/similar-artists/json":
            return self.listenbrainz(query)
        if host == DEEZER:
            return self.deezer(path, query)
        if host == TICKETMASTER:
            return self.ticketmaster(path, query)
        if host == PICTURES:
            return self.picture(Path(path).stem)
        return None


def release(volume):
    """When a volume comes out: a day, or so many days from today."""
    if "in_days" in volume:
        return (date.today() + timedelta(days=volume["in_days"])).isoformat()
    return volume["date"]


def upcoming(n):
    """A day within the next four months."""
    return (date.today() + timedelta(days=5 + n % 120)).isoformat()


def product(book):
    series = [{"title": book["series"], "sequence": str(book["part"])}] if book["series"] else []
    return {"asin": book["asin"], "content_type": "Product", "title": book["title"],
            "authors": [{"name": book["author"]}], "narrators": [{"name": book["narrator"]}], "series": series,
            "release_date": f"{book['year']}{catalog.DATE_TAIL}", "publisher_name": book["publisher"],
            "language": "german", "product_images": {"500": f"https://{PICTURES}/{book['asin']}.jpg"},
            "runtime_length_min": book["minutes"]}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    host = ""

    def note(self, *words_):
        with self.server.log_lock, open(self.server.log_file, "a") as log:
            print(*words_, file=log)

    def log_message(self, *args):
        pass

    def do_CONNECT(self):
        host, _, port = self.path.partition(":")
        context = self.server.certs.contexts.get(host)
        if context is None or port != "443":
            self.note("DENY", self.path)
            self.send_error(HTTPStatus.FORBIDDEN, "the demo has no such host")
            self.close_connection = True
            return

        self.send_response(HTTPStatus.OK)
        self.end_headers()
        self.wfile.flush()
        try:
            self.connection = context.wrap_socket(self.connection, server_side=True)
        except (OSError, ssl.SSLError) as error:
            self.note("TLS", host, error)
            self.close_connection = True
            return
        self.rfile = self.connection.makefile("rb")
        self.wfile = self.connection.makefile("wb", buffering=0)
        self.host = host
        self.close_connection = False

    def do_GET(self):
        if not self.host:  # plain HTTP through the proxy
            self.note("DENY", self.path)
            self.send_error(HTTPStatus.FORBIDDEN, "the demo has no such host")
            return
        at = urlsplit(self.path)
        query = {k: v[0] for k, v in parse_qs(at.query).items()}
        found = self.server.world.answer(self.host, unquote(at.path), query)
        if found is None:
            self.note("MISS", self.host, self.path)
            self.reply(HTTPStatus.NOT_FOUND, "application/json", b"{}")
            return
        self.note("OK", self.host, self.path)
        if isinstance(found, bytes):
            self.reply(HTTPStatus.OK, "image/jpeg", found)
            return
        self.reply(HTTPStatus.OK, "application/json", json.dumps(found).encode())

    do_POST = do_GET

    def reply(self, status, kind, body):
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def serve(root):
    """Starts the proxy on a free port; returns (port, path of the CA)."""
    certs = Certs(root / "certs")
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    server.daemon_threads = True
    server.certs, server.world = certs, World(root)
    server.log_file, server.log_lock = root / "net.log", threading.Lock()
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server.server_address[1], certs.ca
