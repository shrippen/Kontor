# Release steps

In this order (`X.Y.Z` the new version). A release is published: the owner confirms it in words.

The image is `ghcr.io/shrippen/kontor`, made and signed by the job `image` in `.github/workflows/ci.yml` on the GitHub mirror after green checks: `edge` from `main`, `X.Y.Z`, `X.Y`, `X` (from 1.0 on) and `latest` from a tag. It holds GPL-3.0 code of others, so the source of each image must stay public: `github.com/shrippen/Kontor`.

1. Audit, if the skill `release-changelog` asks for one. Renew the two digests in `Dockerfile` and the three in the job `image` of `ci.yml`, in a PR of its own: `docker buildx imagetools inspect <image>:<tag>` prints that of the index. That of Go is renewed with each newer version in `go.mod` too.
2. On a branch: in `CHANGELOG.md` turn `[Unreleased]` into `## [X.Y.Z] — YYYY-MM-DD`; check with `scripts/release-notes.sh --check` and `scripts/release-notes.sh X.Y.Z`. No version in the code: the image gets it from the tag.
3. On the same branch, the page `docs/index.html` (GitHub Pages from `docs/` on `main`): the section of `CHANGELOG.md` as a new entry at the top of `#changes`, in both languages, with its date and the compare link; the version in the footer.
4. PR, review, merge on Gitea. The page is live from then on and names `latest`: go on with the tag at once.
5. `git tag vX.Y.Z <merge commit> && git push origin vX.Y.Z`. A tag like `vX.Y.Z-rc1` never becomes `latest`; it needs a section of its own in `CHANGELOG.md`.
6. Check the run on GitHub, then the image: `docker run --rm --pull always ghcr.io/shrippen/kontor:X.Y.Z version` prints `X.Y.Z`, and `docker manifest inspect ghcr.io/shrippen/kontor:X.Y.Z` names amd64 and arm64.
7. Release: on GitHub the job `release` made it from the section of `CHANGELOG.md` (check it: the page links there). On Gitea, notes only: `scripts/release-notes.sh X.Y.Z > notes.md`, then `gt release create vX.Y.Z --repo shrippen/Kontor --title "Kontor X.Y.Z" --notes-file notes.md --no-input`.
8. No deploy from here: `docker compose pull; docker compose up -d` where it runs. The database moves forward by itself; before going back to an older version restore the copy in `backups/`.

`scripts/release-notes.sh` is a copy from Kante (`tools/release-notes.sh`): change it only there.
