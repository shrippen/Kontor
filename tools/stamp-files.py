#!/usr/bin/env python3
"""Gives every file and folder of the checkout a time that follows from its content.

Go runs a test again if a file the test read has another time than before. A
checkout gives all files the time of the checkout, so tests that read files of
the repository always ran again. Same content, same time: only what a change
touches runs. Not for a working copy: editors and make go by the real times.
"""
import os
import subprocess

DIGITS = 7  # of the hash: at most 2**28 s, a day before 1979


def main():
    tree = ["git", "ls-tree", "-r", "-t", "-z", "HEAD"]
    for row in subprocess.run(tree, capture_output=True, check=True).stdout.split(b"\0"):
        if not row:
            continue
        about, name = row.split(b"\t", 1)  # "100644 blob <hash>\t<path>"
        time = int(about.split()[2][:DIGITS], 16)
        os.utime(name, (time, time), follow_symlinks=False)


if __name__ == "__main__":
    main()
