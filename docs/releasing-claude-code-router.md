# Releasing claude-code-router

How to ship a new version of claude-code-router, including the Homebrew cask.

## Two surfaces

| Surface | Versioned by | Consumed by |
|---|---|---|
| **Binary** | git tag `vX.Y.Z` + matching `## vX.Y.Z` section in `CHANGELOG.md` | Homebrew (`brew install bborbe/tap/claude-code-router`), `go install github.com/bborbe/claude-code-router@vX.Y.Z` |

`.maintainer.yaml` sets `release.autoRelease: true`: after every merge to `master` with a non-empty `## Unreleased` section, `github-releaser-agent` rewrites `## Unreleased` → `## vX.Y.Z`, commits, tags, and pushes.

## GitHub Release (manual — when to surface a milestone)

A **GitHub Release** is a separate, deliberate act — distinct from the tag. Publishing a Release also ships the Homebrew cask: `.github/workflows/release.yml` triggers on `release: published`, runs GoReleaser, which builds darwin/linux archives (`claude-code-router_{darwin,linux}_{amd64,arm64}.tar.gz` + `checksums.txt`), attaches them to the Release, and pushes `Casks/claude-code-router.rb` to [`bborbe/homebrew-tap`](https://github.com/bborbe/homebrew-tap).

**A tag alone never reaches brew.** Publishing a Release is what makes `brew install bborbe/tap/claude-code-router` serve the new version.

Create a Release **only after**:

1. `make precommit` is green on the tagged tree.
2. The `CHANGELOG.md` entry summarises what users should care about — not the internal commit log.

How:

```bash
TAG=$(git describe --tags --abbrev=0)
gh release create "$TAG" \
  --target master \
  --title "$TAG" \
  --notes "$(awk -v tag="## $TAG" '$0 == tag {f=1; next} /^## v/ {f=0} f' CHANGELOG.md)"
```

Do not "simplify" that `awk` into a range like `awk "/^## $TAG/,/^## v/"`. A range
evaluates its END pattern on the same record where the START matched, and the
`## vX.Y.Z` heading matches `^## v` itself — so the range opens and closes on that
one line, yielding **empty notes**.

Verify the cask actually shipped — publishing the Release only *starts* the workflow:

```bash
# 1. The release workflow ran and succeeded
gh run list --workflow=release.yml --limit 1

# 2. goreleaser attached archives to THIS release
gh release view "$TAG" --json assets --jq '.assets[].name'

# 3. The cask landed in the tap at the new version
gh api repos/bborbe/homebrew-tap/contents/Casks/claude-code-router.rb --jq '.content' \
  | base64 -d | grep -E '^\s*version'

# 4. End-to-end: brew actually serves it
brew update && brew install bborbe/tap/claude-code-router && claude-code-router --version
```

If step 1 shows no run, the Release was created as a **draft** — drafts do not fire `release: published`. Publish it (`gh release edit "$TAG" --draft=false`) and the workflow will trigger.

## Prerequisites

- `HOMEBREW_TAP_TOKEN` secret on `bborbe/claude-code-router`: fine-grained PAT with `Contents: Read and write` on `bborbe/homebrew-tap` only, stored in TeamVault key `BwjRpw`. Set it with the pipe form in `65 Runbooks/Add a Go CLI to the Homebrew tap.md` § Prerequisites.
- The build embeds the React frontend (`assets.go`: `go:embed all:frontend/dist`), so the GoReleaser `before` hook runs `make types frontend` — the workflow sets up Node 22 for that.
