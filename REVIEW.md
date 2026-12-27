# Review guide

Every PR is reviewed before it is merged (`RULES.md`, skill `pr-review`). The reviewer knows
nothing of the session that wrote the change: it gets the PR's intent, its diff, the repository
and this file. The owner does not read code; this review is the second reader.

## What failure looks like here

Kontor alters a music collection of 125,000 files that took years to build. In this order:

- **Loses or damages music:** a file deleted, overwritten or left half written; a step that is not
  atomic; a tag removed that nobody asked to remove.
- **Cannot be taken back:** a change past `services/change`, a step without its before state, an
  undo that takes away a later edit.
- **Acts without being asked:** writes in read-only mode, writes during a preview, moves existing
  albums because a rule changed.
- **Files it wrongly:** tags of one track on another, an album split over two folders, a path that
  differs from the owner's structure.
- **Leaks:** a secret in a log, a backup, an export or `kontor.yaml`.
- **Lies:** a preview that differs from what happens; documents the code contradicts.

## What to check in particular

- Layers (`ARCHITECTURE.md`): a longer list in `internal/arch` is a change of the structure and
  needs the owner's word.
- Every new step or state: what happens when the program dies right before, during and after it?
- Requests to MusicBrainz and others: at most one per second, with an end;
  only a MusicBrainz mirror of the owner may take more (`musicbrainz.per_second`).

## Labels

- **Wichtig:** a bug, a leak or a breach of the rules; blocks the merge.
- **Kleinigkeit:** worth fixing, does not block.
- **Bestand:** was there before the PR.
