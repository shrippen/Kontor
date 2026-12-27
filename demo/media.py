"""Makes the demo's files: tones with ffmpeg (cached), tags with mutagen, drawn covers."""
import hashlib
import os
import random
import shutil
import subprocess
import time
from pathlib import Path

from mutagen.flac import FLAC
from mutagen.id3 import ID3, TALB, TCOM, TCON, TDRC, TIT2, TPE1, TPE2, TPOS, TRCK, TXXX
from mutagen.mp4 import MP4, MP4FreeForm
from PIL import Image, ImageDraw, ImageFont

RATE = 4000
COVER_SIDE = 600
CHUNK_SECONDS = 60
# Files look a day old, so the inbox does not wait for them to become quiet.
AGE_SECONDS = 86400
CACHE = Path(os.environ.get("KONTOR_DEMO_CACHE") or Path.home() / ".cache/claude/kontor/demo-media")
CODECS = {
    ".flac": ["-c:a", "flac", "-compression_level", "12"],
    ".mp3": ["-c:a", "libmp3lame", "-b:a", "8k"],
    ".m4b": ["-c:a", "aac", "-b:a", "16k", "-f", "mp4"],
}
MP4_ATOMS = {"TITLE": "\xa9nam", "ARTIST": "\xa9ART", "ALBUM": "\xa9alb", "ALBUMARTIST": "aART",
             "COMPOSER": "\xa9wrt", "DATE": "\xa9day", "GENRE": "\xa9gen", "COMMENT": "\xa9cmt"}
ID3_FRAMES = {"TITLE": TIT2, "ARTIST": TPE1, "ALBUM": TALB, "ALBUMARTIST": TPE2, "COMPOSER": TCOM,
              "DATE": TDRC, "GENRE": TCON, "TRACKNUMBER": TRCK, "DISCNUMBER": TPOS}


def ffmpeg(args):
    subprocess.run(["ffmpeg", "-v", "fatal", "-nostdin", "-y", *args], check=True)


def cached(key, suffix, make):
    """The file of `key`, made once by make(path)."""
    CACHE.mkdir(parents=True, exist_ok=True)
    path = CACHE / (hashlib.sha256(key.encode()).hexdigest()[:24] + suffix)
    if path.exists():
        return path

    part = path.with_name(f"part-{os.getpid()}-{path.name}")
    make(part)
    part.rename(path)
    return path


def tune(seed):
    """Two voices that change notes twice a second, as their own for each seed: the
    same recording sounds the same, two tracks never do."""
    rnd = random.Random(seed)
    voices = [f"sin(2*PI*t*{base}*pow(2,mod(floor(t*2)*{rnd.randint(1, 11)}+{rnd.randint(0, 11)},12)/12))"
              for base in (rnd.choice((110, 147, 196)), rnd.choice((262, 330, 392)))]
    return f"0.01*({voices[0]}+0.6*{voices[1]})"


def tone(seed, seconds, suffix):
    def make(path):
        source = f"aevalsrc='{tune(seed)}':s={RATE}:d={seconds}"
        ffmpeg(["-f", "lavfi", "-i", source, *CODECS[suffix], str(path)])
    return cached(f"tone {RATE} {seed} {seconds} {suffix}", suffix, make)


def long_tone(seed, seconds, suffix, chapters, chapter):
    """Hours of a low hum, copied together from one short piece: made at once."""
    def make(path):
        piece = tone(seed, CHUNK_SECONDS, suffix)
        listing = path.with_suffix(".list")
        listing.write_text(f"file '{piece}'\n" * (seconds // CHUNK_SECONDS))
        inputs = ["-f", "concat", "-safe", "0", "-i", str(listing)]
        marks = path.with_suffix(".marks")
        if chapters:
            marks.write_text(";FFMETADATA1\n" + "".join(
                f"[CHAPTER]\nTIMEBASE=1/1\nSTART={seconds * i // chapters}\nEND={seconds * (i + 1) // chapters}\n"
                f"title={chapter} {i + 1}\n" for i in range(chapters)))
            inputs += ["-i", str(marks), "-map_metadata", "1", "-map_chapters", "1"]
        ffmpeg([*inputs, "-map", "0:a", "-c", "copy", "-f", "mp4" if suffix == ".m4b" else "mp3", str(path)])
        listing.unlink()
        marks.unlink(missing_ok=True)
    return cached(f"long {RATE} {seed} {seconds} {suffix} {chapters} {chapter}", suffix, make)


def write_tags(path, tags):
    """Vorbis names for all formats; anything unknown to a format goes in as free text."""
    if path.suffix == ".flac":
        audio = FLAC(path)
        audio.delete()
        audio.update({name: [str(value)] for name, value in tags.items()})
        audio.save()
        return
    if path.suffix == ".mp3":
        audio = ID3(path)
        audio.clear()
        for name, value in tags.items():
            frame = ID3_FRAMES.get(name)
            audio.add(frame(encoding=3, text=str(value)) if frame else TXXX(encoding=3, desc=name, text=str(value)))
        audio.save(path)
        return
    audio = MP4(path)
    audio.clear()
    for name, value in tags.items():
        if name in MP4_ATOMS:
            audio[MP4_ATOMS[name]] = [str(value)]
            continue
        audio["----:com.apple.iTunes:" + name] = [MP4FreeForm(str(value).encode())]
    audio.save()


def aged(path):
    stamp = time.time() - AGE_SECONDS
    os.utime(path, (stamp, stamp))


def put(source, target, tags):
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(source, target)
    write_tags(target, tags)
    aged(target)


def cover(path, seed, title, artist):
    """Stripes, a disc and the names, in colours of the album's own."""
    rnd = random.Random(seed)
    hue = rnd.randint(0, 255)
    image = Image.new("HSV", (COVER_SIDE, COVER_SIDE), (hue, 150, 90)).convert("RGB")
    draw = ImageDraw.Draw(image)
    accent = Image.new("HSV", (1, 1), ((hue + 110) % 256, 140, 230)).convert("RGB").getpixel((0, 0))
    for step in range(rnd.randint(4, 9)):
        y = 60 + step * rnd.randint(34, 48)
        draw.line([(0, y), (COVER_SIDE, y + rnd.randint(-90, 90))], fill=accent, width=rnd.randint(3, 14))
    radius = rnd.randint(60, 140)
    x, y = rnd.randint(160, 440), rnd.randint(150, 330)
    draw.ellipse([x - radius, y - radius, x + radius, y + radius], fill=accent)

    draw.rectangle([0, 440, COVER_SIDE, COVER_SIDE], fill=(18, 18, 22))
    draw.text((28, 462), title, fill=(240, 236, 226), font=ImageFont.load_default(size=36))
    draw.text((28, 522), artist, fill=accent, font=ImageFont.load_default(size=28))
    path.parent.mkdir(parents=True, exist_ok=True)
    image.save(path, quality=85)
    aged(path)
