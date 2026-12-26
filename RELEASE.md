# Release steps

In this order (`X.Y.Z` the new version). A release is published: the owner confirms it in words.

The image is `git.arianw.de/shrippen/kontor`, made by the job `image` in `.gitea/workflows/ci.yml` after green checks: `edge` from `main`, `X.Y.Z`, `X.Y`, `X` (from 1.0 on) and `latest` from a tag. Anyone may pull it, although the repository is private (owner, 26.12.2026). It needs the secret `REGISTRY_TOKEN` in this repository (Settings, Actions, Secrets): a token with `write:package`.

1. Audit, if the skill `release-changelog` asks for one.
2. On a branch: in `CHANGELOG.md` turn `[Unreleased]` into `## [X.Y.Z] — YYYY-MM-DD`; check with `scripts/release-notes.sh --check` and `scripts/release-notes.sh X.Y.Z`. No version in the code: the image gets it from the tag.
3. PR, review, merge on Gitea.
4. `git tag vX.Y.Z <merge commit> && git push origin vX.Y.Z`. A tag like `vX.Y.Z-rc1` never becomes `latest`; it needs a section of its own in `CHANGELOG.md`.
5. Check the run, then the image: `docker run --rm --pull always git.arianw.de/shrippen/kontor:X.Y.Z version` prints `X.Y.Z`, and `docker manifest inspect git.arianw.de/shrippen/kontor:X.Y.Z` names amd64 and arm64.
6. Release on Gitea, notes only: `scripts/release-notes.sh X.Y.Z > notes.md`, then `gt release create vX.Y.Z --repo shrippen/Kontor --title "Kontor X.Y.Z" --notes-file notes.md --no-input`.
7. No deploy from here: `docker compose pull; docker compose up -d` where it runs. The database moves forward by itself; before going back to an older version restore the copy in `backups/`.

There is no landing page while the repository is private.

`scripts/release-notes.sh` is a copy from Kante (`tools/release-notes.sh`): change it only there.
