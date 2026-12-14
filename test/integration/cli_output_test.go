// Contract: CLI diagnostics use stderr while command payloads remain clean on stdout.
// Owning layer: compiled CLI process boundary.
// Canonical suite: this file; no existing process-level CLI output suite exists.
// Rationale: plan and release-body stdout are consumed as public automation APIs.
package integration_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIOutputContract(t *testing.T) {
	t.Parallel()

	repositoryRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	binaryPath := filepath.Join(t.TempDir(), "pr-release")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binaryPath, ".")
	build.Dir = repositoryRoot
	buildOutput, err := build.CombinedOutput()
	require.NoError(t, err, string(buildOutput))

	t.Run("Should bump the scoped default release from a tag outside its paths", func(t *testing.T) {
		checkScopedDefaultRelease(t, binaryPath)
	})

	t.Run(
		"Should isolate UI releases in a repository with SDK tags",
		func(t *testing.T) { checkReleaseContexts(t, binaryPath) },
	)

	t.Run("Should keep initialization logs out of command stdout", func(t *testing.T) {
		t.Parallel()

		command := exec.CommandContext(t.Context(), binaryPath, "version")
		command.Dir = repositoryRoot
		command.Env = []string{"GITHUB_REPOSITORY=compozy/releasepr"}
		var stdout, stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
		require.NoError(t, command.Run())
		assert.Contains(t, stdout.String(), "Version:")
		assert.NotContains(t, stdout.String(), `"logger":`)
		assert.Contains(t, stderr.String(), "cmd.container")
	})

	t.Run("Should expose release-body without GitHub repository configuration", func(t *testing.T) {
		t.Parallel()

		command := exec.CommandContext(t.Context(), binaryPath, "release-body", "--help")
		command.Dir = repositoryRoot
		command.Env = []string{}
		var stdout, stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
		require.NoError(t, command.Run(), stderr.String())
		assert.Contains(t, stdout.String(), "Render a release body from an explicit Git range")
	})
}

func newReleaseRepo(t *testing.T, binary string) (string, func(string, ...string) string, func(string, string)) {
	t.Helper()
	dir := t.TempDir()
	run := func(program string, args ...string) string {
		t.Helper()
		command := exec.CommandContext(t.Context(), program, args...)
		command.Dir = dir
		command.Env = append(os.Environ(), "GITHUB_REPOSITORY=test/releases", "GITHUB_TOKEN=local-fixture",
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if program == binary && slices.Contains(args, "prepare") {
			command.Env = append(
				command.Env,
				"GITHUB_TOKEN=",
				"RELEASE_TOKEN=",
				"PR_RELEASE_GITHUB_TOKEN=",
				"COMPOZY_RELEASE_GITHUB_TOKEN=",
			)
		}
		var stdout, stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
		require.NoError(t, command.Run(), "%s %v: %s", filepath.Base(program), args, stderr.String())
		return stdout.String()
	}
	write := func(path, data string) {
		t.Helper()
		fullPath := filepath.Join(dir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(fullPath), 0755))
		require.NoError(t, os.WriteFile(fullPath, []byte(data), 0644))
	}
	run("git", "init", "-b", "main")
	run("git", "config", "user.email", "release@example.org")
	run("git", "config", "user.name", "Release Test")
	origin := filepath.Join(t.TempDir(), "origin.git")
	run("git", "init", "--bare", origin)
	run("git", "remote", "add", "origin", "file://localhost"+origin)
	return dir, run, write
}

func checkScopedDefaultRelease(t *testing.T, binary string) {
	t.Helper()
	dir, run, write := newReleaseRepo(t, binary)
	write("cliff.toml", `[changelog]
body = """## {{ version }}
{% for commit in commits %}- {{ commit.message }}
{% endfor %}"""
[git]
include_paths = ["sdk.txt"]
conventional_commits = true
[bump]
initial_tag = "v0.1.0"
`)
	run("git", "add", "cliff.toml")
	run("git", "commit", "-m", "build: configure releases")
	write("sdk.txt", "original")
	run("git", "add", ".")
	run("git", "commit", "-m", "feat: sdk enhancement", "-m", "Release-As: 0.2.2")
	assert.Contains(t, run(binary, "prepare"), "v0.2.2")
	run("git", "tag", "v0.2.2")
	write("ci.yml", "updated")
	run("git", "add", "ci.yml")
	run("git", "commit", "-m", "build: update CI")
	run("git", "tag", "v0.2.3")
	write("ci.yml", "updated again")
	run("git", "add", "ci.yml")
	run("git", "commit", "-m", "build: configure SDK", "-m", "Release-As: 9.0.0")
	write("sdk.txt", "patched")
	run("git", "add", "sdk.txt")
	run("git", "commit", "-m", "fix: patch sdk")
	head := strings.TrimSpace(run("git", "rev-parse", "HEAD"))
	require.JSONEq(t, `{"has_changes":true,"release_version":"0.2.4","release_tag":"v0.2.4",
    "release_commit":"`+head+`","release_previous_tag":"v0.2.3","release_body":"RELEASE_BODY.md"}`, run(binary, "prepare"))
	sdkBody, err := os.ReadFile(filepath.Join(dir, "RELEASE_BODY.md"))
	require.NoError(t, err)
	assert.Contains(t, string(sdkBody), "patch sdk")
	assert.NotContains(t, string(sdkBody), "sdk enhancement")
	assert.NotContains(t, string(sdkBody), "configure SDK")
}

func checkReleaseContexts(t *testing.T, binary string) {
	t.Helper()
	dir, run, write := newReleaseRepo(t, binary)
	write(".pr-release.yaml", `contexts:
  ui:
    tag_prefix: ui-v
    cliff_config: ui-cliff.toml
    initial_version: 0.1.13
    changelog: packages/ui/CHANGELOG.md
    preserve_changelog_history: true
    release_notes: packages/ui/RELEASE_NOTES.md
    release_body: packages/ui/RELEASE_BODY.md
    release_notes_dir: packages/ui/.release-notes
    release_artifacts:
      - name: ui-version
        command: node
        args: [scripts/sync-ui.cjs]
        add: [packages/ui/package.json]
`)
	write("scripts/sync-ui.cjs", `const fs = require("node:fs");
const path = "packages/ui/package.json";
const pkg = JSON.parse(fs.readFileSync(path));
if (process.env.PR_RELEASE_CONTEXT !== "ui") throw Error("wrong context");
if (process.env.PR_RELEASE_VERSION !== "ui-v" + process.env.PR_RELEASE_VERSION_NUMBER) throw Error("wrong tag");
pkg.version = process.env.PR_RELEASE_VERSION_NUMBER;
fs.writeFileSync(path, JSON.stringify(pkg) + "\n");
`)
	write("package.json", `{"version":"0.2.1"}`)
	run("git", "add", ".")
	run("git", "commit", "-m", "feat: sdk setup")
	run("git", "tag", "v0.2.1")
	assert.JSONEq(t, `{"has_changes":false}`, run(binary, "prepare"))
	assert.Empty(t, run("git", "status", "--porcelain"))
	// The config is present before the package has any matching commits.
	write("ui-cliff.toml", `[changelog]
body = """## {{ version }}
{% for commit in commits %}- {{ commit.message }}
{% endfor %}"""
[git]
include_paths = ["packages/ui/**"]
conventional_commits = true
`)
	run("git", "add", ".")
	run("git", "commit", "-m", "build: configure UI", "-m", "Release-As: 9.9.9")
	run(binary, "pr-release", "--context", "ui", "--dry-run", "--skip-pr")
	assert.Equal(t, "main\n", run("git", "branch", "--show-current"))
	assert.Equal(t, "has_changes=false\n", run(binary, "--context", "ui", "prepare", "--format", "github"))
	const changelogPath = "packages/ui/CHANGELOG.md"
	const legacy = "## v0.1.12 (2026-11-21)\n\nPrior UI fix.\n\n## v0.1.11\n\nFirst import.\n"
	write(changelogPath, "# Changelog\n\n"+legacy)
	write("packages/ui/package.json", `{"name":"@worqio/ui","version":"0.1.12"}`)
	run(
		binary,
		"--context",
		"ui",
		"add-note",
		"--title",
		"UI note",
		"--type",
		"fix",
		"--body",
		"Only the UI should include this.",
	)
	run("git", "add", ".")
	run("git", "commit", "-m", "fix: improve dialog")
	plan := func(version string) string {
		return run(
			binary,
			"plan",
			"--context",
			"ui",
			"--ref",
			"HEAD",
			"--version",
			version,
			"--channel",
			"stable",
			"--format",
			"github",
		)
	}
	head := strings.TrimSpace(run("git", "rev-parse", "HEAD"))
	assert.Equal(
		t,
		"release_ref=HEAD\nrelease_commit="+head+"\nrelease_version=0.1.13\nrelease_tag=ui-v0.1.13\nrelease_previous_tag=\nrelease_git_range=\nrelease_initial=true\nrelease_channel=stable\ngithub_prerelease=false\ngithub_make_latest=true\nnpm_tag=latest\nhomebrew_skip_upload=false\n",
		plan("0.1.13"),
	)
	assert.Equal(t, "has_changes=true\nrelease_version=0.1.13\nrelease_tag=ui-v0.1.13\nrelease_commit="+head+
		"\nrelease_previous_tag=\nrelease_body=packages/ui/RELEASE_BODY.md\n", run(binary, "--context", "ui", "prepare", "--format", "github"))
	assert.Equal(t, head+"\n", run("git", "rev-parse", "HEAD"))
	assert.Equal(t, "main\n", run("git", "branch", "--show-current"))
	assert.Equal(t, "v0.2.1\n", run("git", "tag"))
	body := run(binary, "--context", "ui", "release-body", "--initial", "--tag", "ui-v0.1.13")
	assert.Contains(t, body, "## ui-v0.1.13")
	assert.Contains(t, body, "improve dialog")
	assert.Contains(t, body, "##### UI note")
	assert.NotContains(t, body, "sdk setup")
	write(changelogPath, "## Uncommitted draft\n")
	run(binary, "--context", "ui", "dry-run")
	preview, err := os.ReadFile(filepath.Join(dir, changelogPath))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(preview), "# Changelog\n\n## ui-v0.1.13"))
	require.True(t, strings.HasSuffix(string(preview), "\n\n"+legacy))
	require.NotContains(t, string(preview), "Uncommitted draft")
	run(binary, "--context", "ui", "dry-run")
	rerun, err := os.ReadFile(filepath.Join(dir, changelogPath))
	require.NoError(t, err)
	require.Equal(t, preview, rerun)
	run(binary, "--context", "ui", "pr-release", "--skip-pr")
	assert.Equal(t, string(preview), run("git", "show", "HEAD:"+changelogPath))
	assert.Equal(t, "release/ui-v0.1.13\n", run("git", "branch", "--show-current"))
	assert.Equal(t, "build: prepare release ui-v0.1.13\n", run("git", "log", "-1", "--format=%s"))
	assert.Equal(t, `{"version":"0.2.1"}`, run("git", "show", "HEAD:package.json"))
	assert.Contains(t, run("git", "show", "HEAD:packages/ui/package.json"), `"version":"0.1.13"`)
	assert.Contains(t, run("git", "show", "HEAD:packages/ui/RELEASE_BODY.md"), "##### UI note")
	assert.Contains(
		t,
		run("git", "ls-tree", "-r", "--name-only", "HEAD"),
		"packages/ui/.release-notes/archive/ui-v0.1.13/",
	)
	run("git", "tag", "ui-v0.1.13")
	write("sdk.txt", "sdk")
	run("git", "add", ".")
	run("git", "commit", "-m", "feat: sdk enhancement", "-m", "Release-As: 8.0.0")
	run("git", "tag", "v0.2.2")
	run("git", "tag", "sdk/go/v0.8.6")
	before := run("git", "rev-parse", "HEAD")
	run(binary, "--context", "ui", "pr-release", "--skip-pr")
	assert.Equal(t, before, run("git", "rev-parse", "HEAD"))
	write("packages/ui/dialog.ts", "export const dialog = true")
	run("git", "add", ".")
	run("git", "commit", "-m", "fix: close dialog", "-m", "Release-As: 0.1.15")
	head = strings.TrimSpace(run("git", "rev-parse", "HEAD"))
	assert.JSONEq(t, `{"has_changes":true,"release_version":"0.1.15","release_tag":"ui-v0.1.15",
    "release_commit":"`+head+`","release_previous_tag":"ui-v0.1.13","release_body":"packages/ui/RELEASE_BODY.md"}`,
		run(binary, "--context", "ui", "prepare", "--format", "json"))
	prepared, err := os.ReadFile(filepath.Join(dir, "packages", "ui", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(prepared), `"version":"0.1.15"`)
	next := plan("0.1.15")
	assert.Contains(t, next, "release_previous_tag=ui-v0.1.13\nrelease_git_range=ui-v0.1.13..")
	assert.Contains(t, next, "release_initial=false\n")
	run(binary, "--context", "ui", "dry-run")
	assert.Equal(t, "release/ui-v0.1.13\n", run("git", "branch", "--show-current"))
	pkg, err := os.ReadFile(filepath.Join(dir, "packages", "ui", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(pkg), `"version":"0.1.15"`)
	body = run(binary, "--context", "ui", "release-body", "--range", "ui-v0.1.13..HEAD", "--tag", "ui-v0.1.15")
	assert.Contains(t, body, "close dialog")
	assert.NotContains(t, body, "sdk enhancement")
	assert.NotContains(t, body, "##### UI note")
	run("git", "tag", "v0.2.3")
	write("sdk.txt", "next")
	run("git", "add", "sdk.txt")
	run("git", "commit", "-m", "feat: next sdk", "-m", "Release-As: 1.2.3")
	head = strings.TrimSpace(run("git", "rev-parse", "HEAD"))
	run("git", "switch", "--detach", "HEAD")
	refs := run("git", "show-ref")
	assert.JSONEq(t, `{"has_changes":true,"release_version":"1.2.3","release_tag":"v1.2.3",
    "release_commit":"`+head+`","release_previous_tag":"v0.2.3","release_body":"RELEASE_BODY.md"}`, run(binary, "prepare"))
	assert.Equal(t, refs, run("git", "show-ref"))
	assert.Empty(t, run("git", "branch", "--show-current"))
	manifest, err := os.ReadFile(filepath.Join(dir, "package.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":"1.2.3"}`, string(manifest))
}
