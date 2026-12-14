# PR Release CLI

`pr-release` automates release preparation for any GitHub repository. It inspects conventional commits, determines the next semantic version, generates changelog entries with `git-cliff`, and orchestrates the Git and GitHub steps needed to open or update a release pull request.

## Overview

The tool wraps the end-to-end release workflow:

- Calculates the next semantic version based on commits since the last tag
- Generates changelogs via `git-cliff`
- Generates current release bodies and historical release notes from scoped changelogs plus optional `.release-notes/*.md` content
- Creates or updates release branches and tags
- Manages NPM package version bumps when a `tools/` workspace is present
- Produces ready-to-merge release pull requests with rollback support
- Validates explicit beta, stable, and legacy release inputs as one machine-readable plan
- Renders explicit release bodies from the exact predecessor-to-commit Git range

## Agent Skill

This repository ships an official agent skill at [`skills/releasepr`](skills/releasepr)
that teaches AI coding agents how to set up, run, and troubleshoot pr-release
in a consuming project.

Install it into your agent skills directory with the
[`skills`](https://www.npmjs.com/package/skills) CLI:

```bash
npx skills add https://github.com/compozy/releasepr --skill releasepr
```

## Configuration

Configuration is optional for common CI environments. The loader resolves settings in the following order:

1. Environment variables (`GITHUB_REPOSITORY`, `GITHUB_OWNER`, `GITHUB_REPOSITORY_OWNER`, `GITHUB_REPOSITORY_NAME`, `PR_RELEASE_*`, `COMPOZY_RELEASE_*`)
2. YAML configuration file (`.pr-release.yaml` or the legacy name `.compozy-release.yaml`)
3. Git remote discovery (`origin` remote)

Example configuration file:

```yaml
# .pr-release.yaml

github_token: "ghp_your_token" # Optional; falls back to environment variables
# github_owner and github_repo automatically default to the detected repository
# tools_dir defaults to "tools"
# npm_token is required only when publishing packages

npm_token: "your-npm-token"
tools_dir: "tools"
```

### Environment Variables

| Variable                                                                                             | Description                                                      | Required                   |
| ---------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- | -------------------------- |
| `GITHUB_TOKEN`, `PR_RELEASE_GITHUB_TOKEN`, `COMPOZY_RELEASE_GITHUB_TOKEN`, `RELEASE_TOKEN`           | GitHub token used for API calls                                  | Only for GitHub operations |
| `GITHUB_REPOSITORY`                                                                                  | `<owner>/<repo>` slug. Highest priority for repository detection | No                         |
| `GITHUB_OWNER`, `GITHUB_REPOSITORY_OWNER`, `PR_RELEASE_GITHUB_OWNER`, `COMPOZY_RELEASE_GITHUB_OWNER` | Explicit owner override                                          | No                         |
| `GITHUB_REPOSITORY_NAME`, `PR_RELEASE_GITHUB_REPO`, `COMPOZY_RELEASE_GITHUB_REPO`                    | Explicit repository name override                                | No                         |
| `TOOLS_DIR`, `PR_RELEASE_TOOLS_DIR`, `COMPOZY_RELEASE_TOOLS_DIR`                                     | Directory containing NPM workspaces                              | No (defaults to `tools`)   |
| `NPM_TOKEN`, `PR_RELEASE_NPM_TOKEN`, `COMPOZY_RELEASE_NPM_TOKEN`                                     | Token for publishing to NPM                                      | Required for publishing    |

## Release contexts

Use the global `--context NAME` flag to select a release train. Omit the flag for the default train.
Each named train has its own tags, release branches, labels, notes, and artifact commands.

| Key under `contexts.<name>` | Type | Behavior |
| --- | --- | --- |
| `tag_prefix` | string, required | Unique literal tag prefix. The default train reserves `v`. |
| `cliff_config` | path | git-cliff TOML file. Defaults to the root `cliff.toml`. |
| `initial_version` | string | Exact first unprefixed SemVer when the train has no tags. If omitted, git-cliff selects its initial version. |
| `changelog` | path, required | Complete changelog for this train. |
| `preserve_changelog_history` | boolean | Append committed sections whose headings are absent from the generated changelog. Defaults to `false`. |
| `release_notes` | path, required | Historical release notes for this train. |
| `release_body` | path, required | Markdown body for the current release. |
| `release_notes_dir` | path, required | Active notes and their versioned archive. |
| `release_artifacts` | list | Context-specific commands. Defaults to an empty list. |

Paths are relative to the repository root. Give each train separate output files and a separate notes directory.
Use a lowercase context name that starts with a letter and contains letters, digits, or hyphens.

For example, an SDK uses the default `v` train. The UI package has version `0.1.12` and has no tags.
Set the first UI release to `0.1.13` in `.pr-release.yaml`.

```yaml
contexts:
  ui:
    tag_prefix: ui-v
    initial_version: "0.1.13"
    cliff_config: packages/ui/cliff.toml
    changelog: packages/ui/CHANGELOG.md
    release_notes: packages/ui/RELEASE_NOTES.md
    release_body: packages/ui/RELEASE_BODY.md
    release_notes_dir: packages/ui/.release-notes
    release_artifacts:
      - name: ui-version
        command: node
        args:
          - -e
          - |
            const fs = require("node:fs");
            const path = "packages/ui/package.json";
            const pkg = JSON.parse(fs.readFileSync(path, "utf8"));
            pkg.version = process.env.PR_RELEASE_VERSION_NUMBER;
            fs.writeFileSync(path, JSON.stringify(pkg, null, 2) + "\n");
        add: [packages/ui/package.json]
        timeout_seconds: 60
```

For imported history, set `contexts.ui.preserve_changelog_history: true`.
Release preparation and previews read the configured changelog from `HEAD`.
They compare complete, case-sensitive `## ` heading lines, including dates. Generated sections replace matches.
Other committed sections follow in their original order and retain their bytes, with one blank line between sections.
The merged document keeps a single `# Changelog` title. Release notes already retain earlier versions.

Configure the path scope and headings in `packages/ui/cliff.toml`.

```toml
[changelog]
body = """
## {{ version | default(value="Unreleased") }}
{% for commit in commits %}- {{ commit.message }}
{% endfor %}
"""
trim = true

[git]
include_paths = ["packages/ui/**"]
conventional_commits = true
commit_parsers = [
  { message = "^build: (prepare )?release ui-v", skip = true },
  { message = ".*", group = "Changes" },
]

[bump]
features_always_bump_minor = false
breaking_always_bump_major = false
```

The CLI applies the tag prefix to Git queries and git-cliff. It uses the selected TOML file's
`git.include_paths` and `git.exclude_paths` for change detection and `Release-As` footers.
A matching footer accepts the unprefixed version or the selected train's tag. It can raise the computed version.
With no matching commits, the train skips release preparation. For the SDK, set its own scope in the root `cliff.toml`.

```bash
pr-release --context ui add-note --type fix --title "Dialog focus" --body "Restore focus when the dialog closes."
pr-release --context ui dry-run
pr-release --context ui pr-release --enable-rollback
pr-release --context ui plan --ref HEAD --version 0.1.13 --channel stable --format github
pr-release --context ui release-body --tag ui-v0.1.13 --initial
```

Run previews in a disposable checkout. For a named train, `dry-run` writes release documents and runs its artifact commands in the current checkout.
The default `dry-run` retains its GoReleaser snapshot and CI comment.
A UI release PR uses branch `release/ui-v0.1.13`, title `build: release ui-v0.1.13`, commit `build: prepare release ui-v0.1.13`, and labels `release-pending-ui` and `automated-ui`.
Only the default train automatically updates the root `package.json`.

### Artifact environment

| Variable | First UI release in this example |
| --- | --- |
| `PR_RELEASE_CONTEXT` | `ui`. The default train receives an empty string. |
| `PR_RELEASE_VERSION` | `ui-v0.1.13` |
| `PR_RELEASE_VERSION_NUMBER` | `0.1.13` |
| `PR_RELEASE_BRANCH` | `release/ui-v0.1.13` |
| `PR_RELEASE_PREVIOUS_TAG` | Empty for an initial release. Subsequent releases receive the previous tag from this train. |
| `PR_RELEASE_CHANGELOG_PATH` | `packages/ui/CHANGELOG.md` |
| `PR_RELEASE_BODY_PATH` | `packages/ui/RELEASE_BODY.md` |
| `PR_RELEASE_NOTES_PATH` | `packages/ui/RELEASE_NOTES.md` |
| `PR_RELEASE_DATE` | Current UTC timestamp in RFC 3339 format |
| `PR_RELEASE_GITHUB_OWNER` | Resolved GitHub owner, for example `worqio` |
| `PR_RELEASE_GITHUB_REPO` | Resolved repository name, for example `platform` |

## Commands

The CLI is built with Cobra and exposes the following commands:

| Command        | Description                                          |
| -------------- | ---------------------------------------------------- |
| `add-note`     | Create a custom release note entry                   |
| `pr-release`   | Run the full release orchestration workflow          |
| `dry-run`      | Execute release steps without pushing or opening PRs |
| `prepare`      | Generate release files for the checked-out HEAD      |
| `plan`         | Validate and emit an explicit release plan           |
| `release-body` | Render a release body from an explicit Git range     |
| `version`      | Print build metadata                                 |

Run `go run . <command> --help` for detailed flags.

## Example Usage

### CLI (prebuilt release)

```bash
# Fetch the latest tag from the releases API (requires jq)
VERSION=$(curl -sSf https://api.github.com/repos/compozy/releasepr/releases/latest | jq -r .tag_name)

# Map local OS/Arch to the archive naming used by GoReleaser
OS=$(uname | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$ARCH" in
  x86_64) ARCH="x86_64" ;;
  amd64) ARCH="x86_64" ;;
  arm64 | aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" && exit 1 ;;
esac

# Download and extract the published binary
curl -L "https://github.com/compozy/releasepr/releases/download/${VERSION}/pr-release_${VERSION}_${OS}_${ARCH}.tar.gz" \
  -o pr-release.tgz
tar -xzf pr-release.tgz

# Verify the installation
./pr-release/pr-release version

# Run the orchestrator
GITHUB_TOKEN=... ./pr-release/pr-release pr-release --dry-run --enable-rollback
```

### Add a custom release note

```bash
./pr-release/pr-release add-note \
  --title "Shared layout package" \
  --type feature
```

Use `--body` to provide the markdown inline instead of opening `$EDITOR`.

The generated files live in `.release-notes/` and are archived automatically to
`.release-notes/archive/vX.Y.Z/` after a release branch is prepared.

> Prefer not to use `jq`? Head to the [Releases](https://github.com/compozy/releasepr/releases) page,
> pick the desired tag manually, and substitute it for `${VERSION}` in the snippet above.

### Prepare release files in CI

Use a disposable checkout with full history and tags (`fetch-depth: 0` in
GitHub Actions). Install git-cliff and the tools required by your configured
artifact commands. Run one of these commands at the repository root.

```bash
pr-release prepare --format json
pr-release --context ui prepare --format github >> "$GITHUB_OUTPUT"
```

`prepare` uses local tags, scoped changes, version calculation and `Release-As`
footers for the selected context. It works on detached HEAD and needs no
GitHub token. It updates the default train's root package.json when present,
writes the changelog, historical notes and release body, then runs
`release_artifacts`. Named contexts use those commands to update their own
manifests. `PR_RELEASE_BRANCH` is the current branch or `HEAD` when detached.
Keep artifact commands local and side-effect free outside the checkout.
The CLI leaves notes unarchived and does not stage, commit, switch or create
branches, push, tag, open a PR or publish. A failure can leave partial files.

JSON is the default. GitHub format emits the same keys as single-line
`key=value` records. Diagnostics go to stderr. With no changes, the command
exits successfully without writing files and returns only `{"has_changes":false}`
or `has_changes=false`. With changes, stdout contains these fields.

```json
{
  "has_changes": true,
  "release_version": "0.1.15",
  "release_tag": "ui-v0.1.15",
  "release_commit": "0123456789abcdef0123456789abcdef01234567",
  "release_previous_tag": "ui-v0.1.13",
  "release_body": "packages/ui/RELEASE_BODY.md"
}
```

The version has no prefix. The commit is the full checked-out HEAD SHA.
The previous tag is empty for the initial release. The body path is relative
to the repository root.

### Plan an explicit release

Use `plan` when a workflow supplies the release ref, version, and channel instead
of deriving them from commits or branch names:

```bash
pr-release plan \
  --ref refs/heads/main \
  --version 0.3.0-beta.1 \
  --channel beta
```

The command is read-only. It requires the ref to resolve to the checked-out
`HEAD`, rejects an existing local or remote tag, derives `v0.3.0-beta.1` once,
and returns the version, tag, commit, predecessor tag, Git range, and
publication policy as JSON. The version must be strict SemVer without a
leading `v`. Every channel selects the nearest strict semantic-version tag on
the first-parent release line, prereleases included, so a stable release that
follows a beta line publishes only the changes since the last beta.
A bridge tag on a side branch can supersede that predecessor only when its
merge-base with `HEAD` is on the first-parent line and newer than the existing
predecessor. The closest such fork wins; tags at the same fork use the highest
semantic version. Merged side tags and older forks do not displace the existing
release line. `initial_release` is true only when neither selection finds a tag.

For an explicit retry after tag creation, add `--allow-existing-tag`. Recovery
is accepted only when the existing local or remote tag is annotated and
resolves to the planned commit. The resumed tag is excluded when selecting the
predecessor. Without the flag, any existing tag remains an error.

For GitHub Actions, write deterministic outputs directly to the step output
file:

```yaml
- name: Plan release
  id: release_plan
  run: >-
    go run "${{ env.PR_RELEASE_MODULE }}" plan
    --ref "${{ inputs.ref }}"
    --version "${{ inputs.version }}"
    --channel "${{ inputs.channel }}"
    --format github >> "$GITHUB_OUTPUT"
```

`beta` produces GitHub prerelease intent, npm tag `beta`, and a Homebrew skip.
`stable` and `legacy` produce stable/latest intent, npm tag `latest`, and a
Homebrew publish. The consuming workflow creates the tag and performs the
publishing from these outputs; it must not infer or normalize them again.

Render the body before creating the tag and pass the planned range unchanged:

```bash
pr-release release-body \
  --tag "$RELEASE_TAG" \
  --range "$RELEASE_GIT_RANGE" > release-body.md
```

The command writes Markdown only to stdout. `git-cliff` receives the exact
range. Custom notes include every pending file in `.release-notes/`, even when
added before the predecessor, plus notes moved into the target core archive
within that range by release preparation. Previously archived notes and other
cores are excluded. This keeps PR and publication bodies identical after archival. When `release_initial` is true, pass `--initial` instead
of `--range`; omitting both selectors fails closed.

### From source (optional)

```bash
go install github.com/compozy/releasepr@latest
~/go/bin/releasepr version
```

### GitHub Actions

```yaml
name: Release Dry Run

on:
  workflow_dispatch:

jobs:
  release:
    runs-on: ubuntu-latest
    env:
      GITHUB_TOKEN: ${{ secrets.RELEASE_TOKEN }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.25.9"
      - name: Run pr-release dry run
        run: go run . pr-release --dry-run --ci-output
```

## Architecture Highlights

- **`cmd/`** – CLI commands and dependency injection container
- **`internal/orchestrator/`** – High-level workflows coordinating repositories and services
- **`internal/usecase/`** – Business logic for atomic release steps
- **`internal/repository/`** – Git, GitHub, filesystem adapters
- **`internal/service/`** – Integrations such as `git-cliff`, `npm`, and GoReleaser
- **`internal/config/`** – Configuration loading, validation, and repository detection

## Environment Reference

The release workflow relies on additional secrets when running in CI:

| Secret           | Purpose                    |
| ---------------- | -------------------------- |
| `GORELEASER_KEY` | GoReleaser Pro license key |
| `AUR_KEY`        | AUR publishing             |
| `NPM_TOKEN`      | Publish packages to npm    |

## GitHub Actions

The repository ships with `ci.yml` for validation and `release.yml` for automated release pull requests, dry-run verification, and production releases. These workflows assume the same environment variables described above and do not embed repo-specific defaults.

Production releases are published from `RELEASE_BODY.md`. The release workflow wires GoReleaser with:

- `--release-notes=RELEASE_BODY.md`
- `--release-header-tmpl=.goreleaser.release-header.md.tmpl`
- `--release-footer-tmpl=.goreleaser.release-footer.md.tmpl`

Release PR generation uses the same predecessor resolution as `plan` and the same
range renderer as `release-body`, including prerelease and bridge tags. The
current release body is scoped to that range; full `CHANGELOG.md` generation
retains its existing history behavior.

`RELEASE_BODY.md` contains only the current release section. `RELEASE_NOTES.md` is the committed historical document and prepends the current release while preserving older release sections.

---

For more details on contributing or extending the CLI, inspect the orchestrator and use case packages, and review the `.cursor/rules/` guidelines that define coding and testing standards for the project.

### Superseded release PRs

After creating or updating a release PR, `pr-release` closes other owned release PRs
into `main`, leaving one open release PR after a successful run. Ownership requires
a head branch in the same repository named `release/v<semver>` and either the
`release-pending` label or the matching `build: release v<semver>` title. Fork PRs,
unrelated branches, and unmarked release branches with other titles are untouched.
Each closed PR receives a comment linking its replacement. Branches are retained
to preserve history and allow manual recovery.

Supersession runs only after the replacement is successfully published (and after
the saga commits when rollback is enabled). It is explicitly excluded from rollback:
a cleanup failure returns an error without undoing the replacement or reopening
already superseded PRs. Rerun to finish remaining closures. A comment may be repeated
if commenting succeeded but closing failed. Explicit later rollback does not reopen
superseded PRs. `pr-release --dry-run` lists planned closures without commenting or
closing PRs; `--skip-pr` also skips this cleanup. Serialize release jobs per repository;
this guarantee describes a completed run, not an atomic transaction across concurrent runs.

If the base branch HEAD has the computed version's release title or preparation
commit subject (including GitHub's squash-merge PR-number suffix), or a standard
GitHub merge subject with the matching release branch and title, and its tag is
not yet available locally, `pr-release` logs that it is waiting for the tag and
exits without preparing another same-version PR. This also applies with `--force`.
Consumer workflows should still avoid triggering release preparation on release merges.

This repository's release workflow accepts both `build: release v<semver>` and
`build: prepare release v<semver>` merge subjects. GitHub may use the latter when
squashing a single-commit release PR. Both subjects trigger publication and are
excluded from release-PR preparation.
