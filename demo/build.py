#!/usr/bin/env python3
"""Makes the demo's folders from world.json and extra.yaml: build.py ORDNER [--lang de|en]

    library/   most albums, some with flaws      inbox/preview/   four albums, two books
    audiobooks/Audiobooks/   three books         upload/          a folder and a ZIP to upload
    covers/ services.yaml    what net.py answers with
"""
import argparse
import json
import shutil
import zipfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import yaml

import catalog
import media

HERE = Path(__file__).resolve().parent
WORKERS = 8
FOLDERS = ("library", "inbox/auto/Audiobooks", "inbox/preview/Audiobooks", "inbox/prepare", "inbox/bootleg",
           "trash", "trash-books", "audiobooks/Audiobooks", "upload", "covers", "config", "home")
BAD_ARTIST = "VA"
LYRIC_SECONDS = 20
# As if measured already: the maintenance shows the flaws the demo means, not 15 of one kind.
LOUDNESS = {"REPLAYGAIN_TRACK_GAIN": "-4.00 dB", "REPLAYGAIN_TRACK_PEAK": "0.200000",
            "REPLAYGAIN_ALBUM_GAIN": "-4.00 dB", "REPLAYGAIN_ALBUM_PEAK": "0.200000",
            "REPLAYGAIN_REFERENCE_LOUDNESS": "-23.00 LUFS"}


def load():
    world = json.loads((HERE / "world.json").read_text(encoding="utf-8"))
    extra = yaml.safe_load((HERE / "extra.yaml").read_text(encoding="utf-8"))
    return world, extra


def album_tags(album, track):
    """The tags a well kept file has."""
    total = len(album.on_disc(track.disc))
    return {"TITLE": track.title, "ARTIST": album.artist, "ALBUM": album.title, "ALBUMARTIST": album.artist,
            "DATE": album.year, "GENRE": album.genre, "TRACKNUMBER": track.number, "TRACKTOTAL": total,
            "DISCNUMBER": track.disc, "DISCTOTAL": album.discs(),
            "MUSICBRAINZ_ALBUMID": album.release_id(), "MUSICBRAINZ_RELEASEGROUPID": album.group_id,
            "MUSICBRAINZ_ARTISTID": album.artist_id, "MUSICBRAINZ_ALBUMARTISTID": album.artist_id,
            "MUSICBRAINZ_TRACKID": album.recording_id(track), "RELEASETYPE": "album", **LOUDNESS}


def plain_tags(album, track):
    """The tags of a file as it comes: names and numbers only."""
    keep = ("TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "DATE", "TRACKNUMBER")
    return {k: v for k, v in album_tags(album, track).items() if k in keep}


def rip_tags(album, track):
    return {"TITLE": f"track{track.number:02d}", "ARTIST": BAD_ARTIST,
            "ALBUM": f"{album.title} (Rip) [320]", "TRACKNUMBER": track.number}


def cover_of(target, album, edition=0):
    media.cover(target, f"{album.id} {edition}" if edition else album.id, album.title, album.artist)


def write_album(folder, album, suffix, tags, name, skip=()):
    for track in album.tracks:
        if track.number in skip:
            continue
        source = media.tone(f"{album.id} {track.disc} {track.number}", track.seconds, suffix)
        media.put(source, folder / (name(track) + suffix), tags(album, track))


def filed(track):
    return f"{track.disc:02d}.{track.number:02d} - {track.title}"


def numbered(track):
    return f"{track.number:02d} {track.title}"


def shelved(root, album):
    """Where the default path rules put an album."""
    return root / "library" / album.artist / f"[{album.year}] {album.title}"


def library(root, albums, roles):
    elsewhere = {*roles["inbox"].values(), roles["upload_folder"], roles["upload_zip"]}
    missing = roles["missing_track"]
    for album in albums.values():
        if album.id in elsewhere:
            continue
        folder = shelved(root, album)
        skip = (missing["track"],) if album.id == missing["album"] else ()
        write_album(folder, album, ".flac", album_tags, filed, skip)
        if album.id != roles["no_cover"]:
            cover_of(folder / "cover.jpg", album)

    double = albums[roles["also_as_mp3"]]
    folder = shelved(root, double).with_name(f"[{double.year}] {double.title} (MP3)")
    write_album(folder, double, ".mp3", album_tags, filed)
    cover_of(folder / "cover.jpg", double)


def inbox(root, albums, roles):
    preview = root / "inbox/preview"
    wanted = roles["inbox"]
    cases = [("clear", ".flac", plain_tags, lambda a: f"{a.artist} - {a.title}"),
             ("two_editions", ".flac", plain_tags, lambda a: f"{a.title} [{a.year}]"),
             ("bad_tags", ".mp3", rip_tags, lambda a: f"{a.id}_rip_final"),
             ("unknown", ".flac", plain_tags, lambda a: a.title)]
    for case, suffix, tags, name in cases:
        album = albums[wanted[case]]
        folder = preview / name(album)
        write_album(folder, album, suffix, tags, numbered)
        if case != "bad_tags":
            cover_of(folder / "cover.jpg", album)


def uploads(root, albums, roles):
    album = albums[roles["upload_folder"]]
    folder = root / "upload" / f"{album.artist} - {album.title}"
    write_album(folder, album, ".mp3", plain_tags, numbered)
    cover_of(folder / "cover.jpg", album)

    album = albums[roles["upload_zip"]]
    packed = root / "upload/.packed" / album.title
    write_album(packed, album, ".mp3", plain_tags, numbered)
    with zipfile.ZipFile(root / "upload" / f"{album.title}.zip", "w") as archive:
        for path in sorted(packed.iterdir()):
            archive.write(path, f"{album.title}/{path.name}")
    shutil.rmtree(packed.parent)


def words(lang):
    """What the files of audiobooks say in the demo's language."""
    return {name: text[lang] for name, text in load()[1]["words"].items()}


def book_tags(book, lang):
    tags = {"ALBUM": book["title"], "ARTIST": book["author"], "ALBUMARTIST": book["author"],
            "COMPOSER": book["narrator"], "DATE": book["year"], "ASIN": book["asin"], "GENRE": words(lang)["genre"]}
    if book.get("series"):
        tags.update({"SERIES": book["series"], "SERIES-PART": book["part"]})
    if "description" in book:
        tags["COMMENT"] = book["description"][lang]
    return tags


def book_folder(root, book):
    band = f"Band {book['part']} - " if book.get("part") else ""
    name = f"{band}{book['year']} - {book['title']} {{{book['narrator']}}}"
    parts = [book["author"], *([book["series"]] if book.get("series") else []), name]
    return root.joinpath("audiobooks/Audiobooks", *parts)


def one_file(book, folder, lang):
    seconds = book["minutes"] * media.CHUNK_SECONDS
    source = media.long_tone(book["id"], seconds, ".m4b", chapters=10, chapter=words(lang)["chapter"])
    tags = {"TITLE": book["title"], "ALBUM": book["title"]} if book.get("untagged") else book_tags(book, lang)
    name = book["folder"] if book.get("untagged") else book["title"]
    media.put(source, folder / f"{name}.m4b", tags)
    if not book.get("untagged"):
        media.cover(folder / "cover.jpg", book["id"], book["title"], book["author"])


def many_files(book, folder, lang):
    name = words(lang)["chapter"]
    for chapter in range(1, book["chapters"] + 1):
        source = media.long_tone(f"{book['id']} {chapter}", book["chapter_seconds"], ".mp3", chapters=0, chapter="")
        tags = {**book_tags(book, lang), "TITLE": f"{name} {chapter}", "TRACKNUMBER": chapter}
        media.put(source, folder / f"{chapter:02d} {name} {chapter}.mp3", tags)
    media.cover(folder / "cover.jpg", book["id"], book["title"], book["author"])


def books(root, extra, lang):
    for book in extra["books"]:
        if book["place"] == "library":
            folder = book_folder(root, book)
        else:
            folder = root / "inbox" / book["place"] / "Audiobooks" / book["folder"]
        (many_files if "chapters" in book else one_file)(book, folder, lang)
        if book["place"] == "library" and not book.get("no_text"):
            (folder / "desc.txt").write_text(book["description"][lang], encoding="utf-8")


def services(root, albums, extra, lang):
    """What net.py needs to answer: covers, releases, lyrics and books."""
    releases, lyrics, shop = [], [], []
    for album in albums.values():
        for edition in range(len(album.editions)):
            cover_of(root / "covers" / f"{album.release_id(edition)}.jpg", album, edition)
        if album.id != extra["roles"]["inbox"]["unknown"]:
            releases += [{"album": album.id, "edition": e} for e in range(len(album.editions))]
        lines = extra["lyrics"].get(album.id)
        for track in album.tracks if lines else ():
            lyrics.append({"artist": album.artist, "title": track.title, "album": album.title,
                           "seconds": track.seconds, "lines": lines, "step": LYRIC_SECONDS})
    for book in extra["books"]:
        media.cover(root / "covers" / f"{book['asin']}.jpg", book["id"], book["title"], book["author"])
        minutes = book.get("minutes") or book["chapters"] * book["chapter_seconds"] // media.CHUNK_SECONDS
        said = {key: book.get(key) for key in ("asin", "title", "author", "narrator", "series", "part", "year")}
        shop.append({**said, "minutes": minutes, "description": book.get("description", {}).get(lang, "")})
    text = yaml.safe_dump({"releases": releases, "lyrics": lyrics, "books": shop}, allow_unicode=True)
    (root / "services.yaml").write_text(text, encoding="utf-8")


def tones(albums):
    """Every track's sound, made several at once: the slow part of a first start."""
    wanted = [(f"{a.id} {t.disc} {t.number}", t.seconds, ".flac") for a in albums.values() for t in a.tracks]
    with ThreadPoolExecutor(WORKERS) as pool:
        list(pool.map(lambda w: media.tone(*w), wanted))


def build(root, lang):
    world, extra = load()
    albums = catalog.albums(world, extra)
    for folder in FOLDERS:
        (root / folder).mkdir(parents=True, exist_ok=True)

    tones(albums)
    library(root, albums, extra["roles"])
    inbox(root, albums, extra["roles"])
    uploads(root, albums, extra["roles"])
    books(root, extra, lang)
    services(root, albums, extra, lang)
    return world["demo_password"]


def main():
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("dir", type=Path)
    parser.add_argument("--lang", choices=("de", "en"), default="de")
    args = parser.parse_args()
    build(args.dir.resolve(), args.lang)


if __name__ == "__main__":
    main()
