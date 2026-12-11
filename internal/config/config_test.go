package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/stretchr/testify/require"
)

func TestPopulateRepositoryDefaultsUsesEnvSlug(t *testing.T) {
	t.Setenv("GITHUB_REPOSITORY", "acme/widgets")
	t.Setenv("GITHUB_REPOSITORY_OWNER", "")
	t.Setenv("GITHUB_REPOSITORY_NAME", "")
	cfg := Config{}
	err := populateRepositoryDefaults(&cfg)
	require.NoError(t, err)
	require.Equal(t, "acme", cfg.GithubOwner)
	require.Equal(t, "widgets", cfg.GithubRepo)
}

func TestPopulateRepositoryDefaultsFallsBackToGitRemote(t *testing.T) {
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("GITHUB_REPOSITORY_OWNER", "")
	t.Setenv("GITHUB_REPOSITORY_NAME", "")
	tmp := t.TempDir()
	repo, err := git.PlainInit(tmp, false)
	require.NoError(t, err)
	_, err = repo.CreateRemote(
		&gitconfig.RemoteConfig{Name: "origin", URLs: []string{"git@github.com:octo/widget.git"}},
	)
	require.NoError(t, err)
	wd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(tmp))
	t.Cleanup(func() { require.NoError(t, os.Chdir(wd)) })
	cfg := Config{}
	err = populateRepositoryDefaults(&cfg)
	require.NoError(t, err)
	require.Equal(t, "octo", cfg.GithubOwner)
	require.Equal(t, "widget", cfg.GithubRepo)
}

func TestParseGitRemoteURL(t *testing.T) {
	cases := []struct {
		name      string
		url       string
		wantOwner string
		wantRepo  string
	}{
		{name: "https clone", url: "https://github.com/org/project.git", wantOwner: "org", wantRepo: "project"},
		{name: "ssh", url: "git@github.com:org/project.git", wantOwner: "org", wantRepo: "project"},
		{name: "ssh without suffix", url: "git@github.com:org/project", wantOwner: "org", wantRepo: "project"},
		{name: "file path", url: filepath.Join("tmp", "org", "project"), wantOwner: "org", wantRepo: "project"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			owner, repo, err := parseGitRemoteURL(tc.url)
			require.NoError(t, err)
			require.Equal(t, tc.wantOwner, owner)
			require.Equal(t, tc.wantRepo, repo)
		})
	}
}

func TestConfigValidateReleaseArtifacts(t *testing.T) {
	t.Run("Should accept configured release artifact commands", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.GithubOwner = "compozy"
		cfg.GithubRepo = "agh"
		cfg.ReleaseArtifacts = []ReleaseArtifactCommand{
			{
				Name:           "site-changelog",
				Command:        "bun",
				Args:           []string{"run", "release:site-changelog"},
				Add:            []string{"packages/site/content/blog/changelog/*.mdx"},
				TimeoutSeconds: 120,
			},
		}

		err := cfg.Validate()
		require.NoError(t, err)
	})

	t.Run("Should reject unsafe artifact add paths", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.GithubOwner = "compozy"
		cfg.GithubRepo = "agh"
		cfg.ReleaseArtifacts = []ReleaseArtifactCommand{
			{
				Name:    "site-changelog",
				Command: "bun",
				Add:     []string{"../outside/*.mdx"},
			},
		}

		err := cfg.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "path cannot contain traversal")
	})

	t.Run("Should reject unsupported release artifact commands", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.GithubOwner = "compozy"
		cfg.GithubRepo = "agh"
		cfg.ReleaseArtifacts = []ReleaseArtifactCommand{
			{
				Name:    "site-changelog",
				Command: "sh",
				Add:     []string{"packages/site/content/blog/changelog/*.mdx"},
			},
		}

		err := cfg.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "command must be one of")
	})
}

func TestValidateGitHubToken(t *testing.T) {
	t.Run("Should accept opaque token values", func(t *testing.T) {
		tokens := []string{
			"ghs_1234567890_header.payload.signature",
			"github-enterprise-token-value",
		}
		for _, token := range tokens {
			require.NoError(t, ValidateGitHubToken(token))
		}
	})

	t.Run("Should reject empty tokens", func(t *testing.T) {
		require.ErrorContains(t, ValidateGitHubToken(""), "token cannot be empty")
		require.ErrorContains(t, ValidateGitHubToken("   "), "token cannot be empty")
	})

	t.Run("Should reject whitespace and control characters", func(t *testing.T) {
		tokens := []string{"token with space", "token\nvalue", "token\x00value"}
		for _, token := range tokens {
			require.ErrorContains(t, ValidateGitHubToken(token), "whitespace or control characters")
		}
	})
}

func TestReleaseContextConfiguration(t *testing.T) {
	t.Run("Should reject ambiguous trains before preparing a release", func(t *testing.T) {
		valid := ReleaseContext{
			TagPrefix:       "ui-v",
			Changelog:       "ui/CHANGELOG.md",
			ReleaseBody:     "ui/BODY.md",
			ReleaseNotes:    "ui/NOTES.md",
			ReleaseNotesDir: "ui/.notes",
		}
		for _, tc := range []struct {
			name   string
			change func(*ReleaseContext)
		}{
			{"reserved prefix", func(r *ReleaseContext) { r.TagPrefix = "v" }},
			{"shared root changelog", func(r *ReleaseContext) { r.Changelog = "CHANGELOG.md" }},
			{"version with prefix", func(r *ReleaseContext) { r.InitialVersion = "v0.1.13" }},
			{"missing notes directory", func(r *ReleaseContext) { r.ReleaseNotesDir = "" }},
			{"path traversal", func(r *ReleaseContext) { r.ReleaseBody = "../BODY.md" }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				entry := valid
				tc.change(&entry)
				require.Error(t, validateContexts(map[string]ReleaseContext{"ui": entry}))
			})
		}
		require.NoError(t, validateContexts(map[string]ReleaseContext{"ui": valid}))
		require.Error(t, validateContexts(map[string]ReleaseContext{"ui": valid, "other": valid}))
		cfg := DefaultConfig()
		require.ErrorContains(t, cfg.SelectReleaseContext("missing"), "unknown release context")
	})
}
