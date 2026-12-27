"""The invented music as one list: the world's albums and those of extra.yaml, each with
its releases in the form MusicBrainz answers with."""
import dataclasses
import uuid

NAMESPACE = uuid.uuid5(uuid.NAMESPACE_DNS, "kontor.demo.invalid")
COUNTRY = "DE"
DATE_TAIL = "-03-13"
MILLISECONDS = 1000


def mbid(*words):
    return str(uuid.uuid5(NAMESPACE, " ".join(map(str, words))))


@dataclasses.dataclass
class Track:
    disc: int
    number: int
    title: str
    seconds: int


@dataclasses.dataclass
class Album:
    id: str
    title: str
    artist: str
    artist_key: str  # albums with one key are by one MusicBrainz artist
    year: int
    genre: str
    tracks: list
    editions: list

    @property
    def artist_id(self):
        return mbid("artist", self.artist_key)

    @property
    def group_id(self):
        return mbid("release-group", self.id)

    def release_id(self, edition=0):
        return mbid("release", self.id, edition)

    def recording_id(self, track):
        return mbid("recording", self.id, track.disc, track.number)

    def discs(self):
        return max(t.disc for t in self.tracks)

    def on_disc(self, disc):
        return [t for t in self.tracks if t.disc == disc]


def albums(world, extra):
    found = []
    labels = extra["labels"]
    keys = {a["id"]: a["artist"] for a in world["music"]["albums"]}
    for index, a in enumerate(world["music"]["albums"]):
        tracks = [Track(1, i + 1, t["title"], t["length_s"]) for i, t in enumerate(a["tracks"])]
        found.append(Album(a["id"], a["title"], a["artist"], a["artist"], a["year"], a["genre"], tracks,
                           _editions(extra, a, labels[index % len(labels)], index)))
    for index, a in enumerate(extra["albums"]):
        tracks = [Track(d + 1, i + 1, title, seconds)
                  for d, disc in enumerate(a["discs"]) for i, (title, seconds) in enumerate(disc)]
        found.append(Album(a["id"], a["title"], a["artist"], keys[a["same_artist"]], a["year"], a["genre"], tracks,
                           _editions(extra, a, labels[index % len(labels)], 90 + index)))
    return {a.id: a for a in found}


def _editions(extra, album, label, number):
    default = [{"country": COUNTRY, "year": album["year"], "label": label,
                "catalog": f"{label[:2].upper()}-{number + 100:03d}", "format": "CD"}]
    return extra["editions"].get(album["id"], default)


def credit(album):
    artist = {"id": album.artist_id, "name": album.artist, "sort-name": album.artist, "type": "Group",
              "country": COUNTRY, "aliases": []}
    return [{"name": album.artist, "joinphrase": "", "artist": artist}]


def group(album):
    return {"id": album.group_id, "title": album.title, "primary-type": "Album", "secondary-types": [],
            "first-release-date": f"{album.year}{DATE_TAIL}", "artist-credit": credit(album),
            "genres": [{"name": album.genre.lower(), "count": 3}]}


def _track(album, edition, track):
    length = track.seconds * MILLISECONDS
    recording = {"id": album.recording_id(track), "title": track.title, "length": length,
                 "artist-credit": credit(album), "isrcs": [], "relations": []}
    return {"id": mbid("track", album.id, edition, track.disc, track.number), "position": track.number,
            "number": str(track.number), "title": track.title, "length": length,
            "artist-credit": credit(album), "recording": recording}


def release(album, edition=0):
    """A release as /ws/2/release/<id> answers."""
    this = album.editions[edition]
    media = [{"position": disc, "format": this["format"], "title": "", "track-count": len(album.on_disc(disc)),
              "tracks": [_track(album, edition, t) for t in album.on_disc(disc)]}
             for disc in range(1, album.discs() + 1)]
    return {**summary(album, edition), "status": "Official", "barcode": "", "relations": [], "genres": [],
            "text-representation": {"language": "deu", "script": "Latn"},
            "cover-art-archive": {"artwork": True, "front": True, "count": 1},
            "release-group": group(album), "media": media}


def summary(album, edition=0):
    """A release as a search lists it."""
    this = album.editions[edition]
    return {"id": album.release_id(edition), "title": album.title, "date": f"{this['year']}{DATE_TAIL}",
            "country": this["country"], "disambiguation": this.get("disambiguation", ""),
            "track-count": len(album.tracks), "artist-credit": credit(album),
            "label-info": [{"catalog-number": this["catalog"],
                            "label": {"id": mbid("label", this["label"]), "name": this["label"]}}],
            "media": [{"format": this["format"], "track-count": len(album.on_disc(disc))}
                      for disc in range(1, album.discs() + 1)]}
