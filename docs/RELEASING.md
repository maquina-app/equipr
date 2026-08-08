# Releasing equipr

equipr releases are cut **manually and locally from a Mac** with
[GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`). There is **no release
CI workflow** — the old `.github/workflows/release.yml` was deliberately removed
so nothing publishes a release automatically.

A release produces, in one run:

- cross-compiled `equipr-<os>-<arch>` archives (darwin/linux/windows ×
  amd64/arm64; `.tar.gz`, `.zip` for windows)
- `checksums.txt` (sha256)
- `install.sh` (uploaded as a Release asset for the curl one-liner)
- `.deb` / `.rpm` packages (nfpm)
- a Homebrew **cask** pushed to the separate `maquina-app/homebrew-tap` repo

macOS binaries are ad-hoc codesigned during the build (`scripts/sign-darwin.sh`)
so they run on Apple Silicon — therefore the release **must be cut from a Mac**.

## Prerequisites (one-time)

```bash
brew install goreleaser        # GoReleaser v2
gh auth login                  # a token with `repo` scope covers both repos below
```

## Validate and dry-run

Do this before publishing. The snapshot builds every target and generates the
cask locally without touching GitHub:

```bash
make test           # or: go test ./... -race -count=1
go fmt ./...        # gofmt may realign; commit the result
make release-check  # or: goreleaser check
make release-snapshot  # or: goreleaser release --snapshot --clean (no publish)
```

## Cut a real release

```bash
# 1. Write and commit the release notes first (see below)
#    docs/releases/vX.Y.Z.md

# 2. Tag and push — the version is stamped from the tag
git tag vX.Y.Z && git push origin vX.Y.Z

# 3. Build and publish the Release, packages, and Homebrew cask
HOMEBREW_TAP_TOKEN=$(gh auth token) GITHUB_TOKEN=$(gh auth token) goreleaser release --clean

# 4. Attach the notes — GoReleaser publishes an empty release body
gh release edit vX.Y.Z --notes-file docs/releases/vX.Y.Z.md

# 5. Verify: assets present, not a draft, body populated
gh release view vX.Y.Z
```

- `GITHUB_TOKEN` needs `contents:write` on `maquina-app/equipr` (publishes the
  Release here).
- `HOMEBREW_TAP_TOKEN` needs `contents:write` on `maquina-app/homebrew-tap`
  (pushes the cask cross-repo).
- A `gh` token with `repo` scope covers both, hence `$(gh auth token)` for each.
  Plain PATs work too.

## Release notes

Notes are hand-written and live in `docs/releases/vX.Y.Z.md`. Changelog
generation is intentionally disabled (`changelog: disable: true`), so **step 4
above is required** — without it the release ships with an empty body and
GoReleaser still reports success.

Shape:

- `# equipr vX.Y.Z`, then `_Released YYYY-MM-DD_`
- `## Features` / `## Fixes`, each entry an `### Imperative headline (#PR)`
- A short paragraph on the problem the change solved, then bullets on what changed
- A closing `## Upgrading` section, even when nothing is required

Draft from merged pull-request descriptions rather than commit subjects — they
carry the reasoning:

```bash
gh pr list --state merged --json number,title,body
```
