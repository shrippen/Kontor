# Working rules for this repository

The rules for all shrippen repositories are in `RULES.md`; it is a synced copy, do not edit it
here. This file holds only what is particular to Kontor. The structure is in `ARCHITECTURE.md`,
the plan in `KONZEPT.md`, the requirements in `LASTENHEFT.md`.

## Rules of this project

- **Real music is never a test object.** Tests make their own files (`internal/testkit`). The
  owner's library and inbox are read only, and only to compare. A run against them needs
  `read_only: true`.
- A new way to alter files needs the tests every step has: import and undo give the same tree, an
  error at every step, a crash before, during and after every step (`services/change`).
- `make check` before every commit. Nothing is merged while it is red.
- Export a name only if another block needs it.

## Learned

- TagLib writes into the file itself. It only ever gets a copy (`files/apply.prepare`).
- TagLib reports no error on a full disk and leaves the sound cut short. `files/audio` compares
  the sound before a copy may land. Formats it cannot read are never tagged (APE, WV, MPC).
- WMA cannot hold all tags; such an import is refused.
- ID3 (MP3, AAC, WAV, AIFF) keeps people as lists of role and person. TagLib drops a whole list
  with a role it does not know ("mastering"); such an import is refused.
- Writing turns ID3v2.3 into v2.4; frames v2.4 lacks (RVAD, TRDA ...) are lost. The file in the
  inbox keeps them.
- TagLib changes names and values some formats do not know. What was written is read back before
  it replaces the file.
- `wrtag.WriteRelease` and `DiffRelease` crash on a release without media. Go through `wrkit`.
- beets cleans the name before it adds the extension: `T.N.T.` becomes `T.N.T_.flac`.
- The owner's rules are in beets' syntax in `kontor.yaml`; never put a rule into the code. Their
  `%if{year,…}` is always true (`year`, not `$year`), so a missing year is `[0000]`. The same
  holds for the artist in soundtrack names.
- wrtag turns the date `2003` into `2003-01-01`; `wrkit` puts back what MusicBrainz wrote.
- staticcheck: v0.8.2 is the first that reads Go 1.27 (Andon's 2026.2.1 does not).
