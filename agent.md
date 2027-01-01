# Working rules for this repository

The rules for all shrippen repositories are in `RULES.md`; it is a synced copy, do not edit it
here. This file holds only what is particular to Kontor. The structure is in `ARCHITECTURE.md`,
the plan in `KONZEPT.md`, the requirements in `LASTENHEFT.md`.

## Rules of this project

- **Real music and audiobooks are never a test object.** Tests make their own files
  (`internal/testkit`). The owner's libraries and inboxes are read only, and only to compare. A run
  against them needs `read_only: true`.
- **Testbeds** (owner, 21.12.2026): copies of the library and inbox in `~/.cache/kontor-testbett/`
  (music, at most 50 GB) and `~/.cache/kontor-testbett-hoerbuch/` (audiobooks and audio dramas, at
  most 30 GB) on the owner's machine, each with its own `kontor.yaml` and database. Only there may a
  session write on its own. Every write to the real library is done by the owner; the session gives
  them the command. The copies never leave the machine (no repo, upload, screenshot).
- A new way to alter files needs the tests every step has: import and undo give the same tree, an
  error at every step, a crash before, during and after every step (`services/change`).
- **No download plugin here** (owner, 26.12.2026): neither code nor name of one, in no file, commit
  or test. Kontor is public; plugins live elsewhere and speak `plugins/README.md`.
- `make check` before every commit; of `internal/web` only the tests of what changed (`-run`), as
  the full run takes long and much memory: the CI does it. Nothing is merged while it is red.
- Export a name only if another block needs it.

## Learned

- TagLib writes into the file itself. It only ever gets a copy (`files/apply.prepare`).
- TagLib reports no error on a full disk and leaves the sound cut short. `files/audio` compares
  the sound before a copy may land. Formats it cannot read are never tagged (APE, WV, MPC).
- WMA cannot hold all tags; such an import is refused.
- ID3 (MP3, AAC, WAV, AIFF) keeps people as lists of role and person. TagLib drops a whole list
  with a role it does not know ("mastering"); such an import is refused.
- Writing turns ID3v2.3 into v2.4; frames v2.4 lacks (RVAD, TRDA ...) are lost. The
  original keeps them: it lies in the trash until the owner empties that.
- TagLib changes names and values some formats do not know. What was written is read back before
  it replaces the file.
- wrtag comes from the fork github.com/shrippen/wrtag, branch `kontor` (`replace` in `go.mod`):
  every fix Kontor needs goes there as its own branch with a test, merged into `kontor`, and is
  offered upstream (sentriz/wrtag) only after the owner's yes for each PR. Kontor keeps no
  workaround for what the fork fixes.
- go-taglib comes from the fork github.com/shrippen/go-taglib, branch `kontor`, by the same rule
  (owner, 29.12.2026): TagLib in WebAssembly could not go past 2 GiB. Its `taglib.wasm` is built
  with `build/build-docker.sh`.
- beets cleans the name before it adds the extension: `T.N.T.` becomes `T.N.T_.flac`.
- The owner's rules are in beets' syntax in `kontor.yaml`; never put a rule into the code. Their
  `%if{year,…}` is always true (`year`, not `$year`), so a missing year is `[0000]`. The same
  holds for the artist in soundtrack names.
- Tests run on a tmpfs (`TMPDIR` and `GOTMPDIR` below `/run/claude/kontor`): ZFS, on the owner's
  machine, refuses names that are not UTF-8, which some tests make.
- staticcheck: v0.8.2 is the first that reads Go 1.27 (Andon's 2026.2.1 does not).

## Repository (this project)

- CI runs on the GitHub mirror (`.github/workflows/ci.yml`, since 26.12.2026) and reports back to
  Gitea as the commit status `github / test`; the merge waits for it. No status yet means wait.
  Actions stay off in the Gitea repository: it would run the same file.
- The mirror is public: no private data in files, branches or commit messages.
- The image goes to `ghcr.io/shrippen/kontor` only.
