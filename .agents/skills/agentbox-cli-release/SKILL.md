---
name: agentbox-cli-release
description: Cut and verify releases of the Agentbox Go CLI on GitHub Releases, including the version bump, the tag-triggered GitHub Actions workflow, checksums, install and upgrade verification, and a safe local fallback when GitHub-hosted runners are unavailable. Use for any Agentbox CLI release, release-tag operation, or release troubleshooting.
---

# Agentbox CLI Release

GitHub Releases is the only place the CLI is published. Pushing a tag does the
work: a workflow builds the binaries, tries them on every system, and publishes
them with their checksums. Installed copies then offer the new version within a
day, and `agentbox upgrade` installs it.

Release only when the user asked for it.

## Release contract

- Repository: `https://github.com/amxv/agentbox`
- Version: `internal/agentbox/version/version.go`, the only file a release changes
- Release commit: `chore: release agentbox cli X.Y.Z`
- Tag: `agentbox-cli-vX.Y.Z`, which has to match the version
- Workflow: `.github/workflows/release-cli.yml`
- Build: `packaging/cli/build-release.sh`, into the ignored `dist/release`
- Files, exactly these six:
  - `agentbox_darwin_arm64`
  - `agentbox_linux_amd64`
  - `agentbox_linux_arm64`
  - `agentbox_windows_amd64.exe`
  - `agentbox_windows_arm64.exe`
  - `SHA256SUMS`

The install scripts and every installed CLI look for these names, this tag and
GitHub's "latest" release. Plain `X.Y.Z` versions only, because they ignore
prereleases.

The install scripts are not part of a release. The dashboard serves them from
`apps/dashboard/public`, and they change when the dashboard deploys.

## Release

### 1. Preflight

Work from a clean, current `main`. Stop if the checkout is dirty or has diverged.

```bash
git status --short --branch
git fetch origin --tags
git pull --ff-only origin main
gh release list --repo amxv/agentbox --limit 5
git log --oneline "$(git tag --list 'agentbox-cli-v*' --sort=-version:refname | head -1)"..HEAD -- cmd/agentbox internal packaging/cli
go run ./cmd/agentbox --version
```

Choose the next version from what changed: a new command or flag raises the
minor version, a fix the patch version. Never reuse a version that has a tag.

```bash
go vet ./...
go test ./...
make check-cli
make package-cli
ls dist/release
```

To also try the build on every system without publishing, run
`gh workflow run release-cli.yml --repo amxv/agentbox --ref main`. On a branch it
skips the publish job.

### 2. Bump and push `main`

Change `Version` in `internal/agentbox/version/version.go`, and nothing else:

```bash
git diff
git commit -am "chore: release agentbox cli X.Y.Z"
git push origin main
```

This also deploys the backend, which reports the same version to MCP clients.

### 3. Tag and watch

```bash
git tag agentbox-cli-vX.Y.Z
git push origin agentbox-cli-vX.Y.Z
gh run list --repo amxv/agentbox --workflow release-cli.yml --limit 3
gh run watch <run-id> --repo amxv/agentbox --exit-status
```

Use the environment's background process runner for the watch; do not poll.

### 4. Verify what users get

```bash
gh release view agentbox-cli-vX.Y.Z --repo amxv/agentbox --json tagName,url,isDraft,assets --jq '{tagName, url, isDraft, assets: [.assets[].name]}'
curl -sI https://github.com/amxv/agentbox/releases/latest | grep -i '^location'
```

The release must have all six files, and the location must end in the new tag.
Then install it into a new folder, the way a user does. This leaves the copy on
this computer alone:

```bash
folder="$(mktemp -d)"
curl -fsSL https://agentbox.ashray.xyz/install.sh | AGENTBOX_INSTALL_DIR="$folder" sh
"$folder/agentbox" --version
"$folder/agentbox" upgrade
```

The last command has to say that it is the latest version. Also upgrade from the
release before this one, which is what most users will do. This works when that
release has a `SHA256SUMS` file, as all do after 0.3.0:

```bash
curl -fsSL https://agentbox.ashray.xyz/install.sh | AGENTBOX_INSTALL_DIR="$folder" AGENTBOX_VERSION=<previous> sh
"$folder/agentbox" upgrade
"$folder/agentbox" --version
```

Report the release URL, the version and any warnings.

## When a release goes wrong

- **The workflow failed before the publish job.** Nothing is public. Fix the cause
  on `main`. If the fix is not in the tagged commit, release the next patch
  version instead of moving the tag. For a fault of the runner, use
  `gh run rerun <run-id> --failed`.
- **The publish job failed.** Look with `gh release view`. gh uploads to a draft
  and publishes it last, so a partial release is a draft that users can't see.
  Delete only that draft, with `gh release delete <tag>` and without
  `--cleanup-tag`, then rerun the job.
- **A published release is broken.** Make the one before it the latest again, so
  nobody else gets it: `gh release edit <previous-tag> --repo amxv/agentbox --latest`.
  Then release a fixed, higher version. People who have the broken one get that
  with `agentbox upgrade`. Never replace the files of a published release.

## When no runner is available

Don't create another version or tag because a job is slow. A job that stays
queued for several minutes, with no steps and `runner_id: 0`, is waiting for a
runner:

```bash
gh run view <run-id> --repo amxv/agentbox --json status,conclusion,jobs,url
gh api repos/amxv/agentbox/actions/jobs/<job-id> --jq '{status, runner_id, runner_name, steps: (.steps | length)}'
```

Don't cancel other runs without the user's approval. If the user wants the
release now, publish it from this computer. First cancel the waiting run, and
confirm that the tag has no release. Then, with the tagged commit checked out and
nothing changed in it:

```bash
test -z "$(git status --porcelain)"
test "$(git rev-parse HEAD)" = "$(git rev-parse 'agentbox-cli-vX.Y.Z^{commit}')"
make check-cli
make package-cli
(cd dist/release && shasum -a 256 -c SHA256SUMS)
gh release create agentbox-cli-vX.Y.Z --repo amxv/agentbox --verify-tag --latest --title "Agentbox CLI vX.Y.Z" --generate-notes dist/release/*
```

Verify it as in step 4, and report that it was published by hand and which
systems it was not tried on.

## Rules

- Never commit binaries.
- Never publish a release without `SHA256SUMS`. Installing and upgrading refuse it.
- Publish any other kind of release in this repository with `--latest=false`.
- Don't publish to npm. `@amxv/agentbox` ended with 0.3.0.
