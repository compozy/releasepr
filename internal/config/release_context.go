package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/compozy/releasepr/internal/domain"
	"github.com/spf13/viper"
)

// ReleaseContext defines the Git identity, history, and outputs of one release train.
type ReleaseContext struct {
	Name                     string                   `mapstructure:"-"`
	TagPrefix                domain.TagPrefix         `mapstructure:"tag_prefix"`
	InitialVersion           string                   `mapstructure:"initial_version"`
	CliffConfig              string                   `mapstructure:"cliff_config"`
	PreserveChangelogHistory bool                     `mapstructure:"preserve_changelog_history"`
	Changelog                string                   `mapstructure:"changelog"`
	ReleaseNotes             string                   `mapstructure:"release_notes"`
	ReleaseBody              string                   `mapstructure:"release_body"`
	ReleaseNotesDir          string                   `mapstructure:"release_notes_dir"`
	ReleaseArtifacts         []ReleaseArtifactCommand `mapstructure:"release_artifacts"`
	includePaths             []string
	excludePaths             []string
	defaultTagPattern        string
	ignoreTags               string
}

var contextNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var tagPrefixPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*[A-Za-z_-]$|^[A-Za-z]$`)

func defaultReleaseContext() ReleaseContext {
	return ReleaseContext{
		TagPrefix:       domain.DefaultTagPrefix,
		Changelog:       "CHANGELOG.md",
		ReleaseNotes:    "RELEASE_NOTES.md",
		ReleaseBody:     "RELEASE_BODY.md",
		ReleaseNotesDir: ".release-notes",
	}
}

func (c *Config) Release() *ReleaseContext {
	if c.selected.TagPrefix == "" {
		r := defaultReleaseContext()
		r.ReleaseArtifacts = c.ReleaseArtifacts
		return &r
	}
	return &c.selected
}

// SelectReleaseContext resolves the flag after Cobra parses the command line.
func (c *Config) SelectReleaseContext(name string) error {
	selected := defaultReleaseContext()
	selected.ReleaseArtifacts = c.ReleaseArtifacts
	if name != "" {
		entry, ok := c.Contexts[name]
		if !ok {
			return fmt.Errorf("unknown release context %q", name)
		}
		selected = entry
		selected.Name = name
	}
	if err := selected.loadCliffScope(); err != nil {
		return err
	}
	c.selected = selected
	return nil
}

func (r *ReleaseContext) loadCliffScope() error {
	path := r.CliffConfig
	if path == "" {
		path = "cliff.toml"
	}
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		if os.IsNotExist(err) && r.CliffConfig == "" {
			r.defaultTagPattern = `^v[0-9]+\.`
			return nil
		}
		return fmt.Errorf("read git-cliff config %q: %w", path, err)
	}
	r.includePaths = v.GetStringSlice("git.include_paths")
	r.excludePaths = v.GetStringSlice("git.exclude_paths")
	pattern := v.GetString("git.tag_pattern")
	switch {
	case pattern == "" || pattern == ".*" || pattern == "^.*$":
		r.defaultTagPattern = `^v[0-9]+\.`
	case strings.HasPrefix(pattern, "v"):
		r.defaultTagPattern = "^(" + pattern + ")"
	default:
		r.defaultTagPattern = pattern
	}
	r.ignoreTags = v.GetString("git.ignore_tags")
	return nil
}

func (r *ReleaseContext) HasPathScope() bool {
	return len(r.includePaths)+len(r.excludePaths) != 0
}

func (r *ReleaseContext) GitPaths() []string {
	paths := make([]string, 0, len(r.includePaths)+len(r.excludePaths))
	for _, pattern := range r.includePaths {
		paths = append(paths, ":(top,glob)"+pattern)
	}
	for _, pattern := range r.excludePaths {
		paths = append(paths, ":(top,glob,exclude)"+pattern)
	}
	return paths
}

func (r *ReleaseContext) CliffArgs() []string {
	var args []string
	if r.Name == "" && r.defaultTagPattern != "" {
		args = append(args, "--tag-pattern", r.defaultTagPattern)
		// Preserve the configured tag_pattern, including stricter SDK policies.
		ignore := "^[^v]|^v[^0-9]"
		if r.ignoreTags != "" {
			ignore += "|(?:" + r.ignoreTags + ")"
		}
		args = append(args, "--ignore-tags", ignore)
	} else if r.Name != "" {
		args = append(
			args,
			"--tag-pattern",
			"^"+regexp.QuoteMeta(string(r.TagPrefix))+`[0-9]+\.[0-9]+\.[0-9]+(?:[-+].*)?$`,
		)
	}
	if r.CliffConfig != "" {
		args = append(args, "--config", r.CliffConfig)
	}
	for _, path := range r.includePaths {
		args = append(args, "--include-path="+path)
	}
	for _, path := range r.excludePaths {
		args = append(args, "--exclude-path="+path)
	}
	return args
}

func (r *ReleaseContext) outputPaths() []string {
	return []string{r.Changelog, r.ReleaseNotes, r.ReleaseBody, r.ReleaseNotesDir}
}

func validateContexts(contexts map[string]ReleaseContext) error {
	outputs := make(map[string]string)
	defaults := defaultReleaseContext()
	for _, path := range defaults.outputPaths() {
		outputs[path] = "default"
	}
	prefixes := map[domain.TagPrefix]string{domain.DefaultTagPrefix: "default"}
	for name := range contexts {
		entry := contexts[name]
		if !contextNamePattern.MatchString(name) || !tagPrefixPattern.MatchString(string(entry.TagPrefix)) {
			return fmt.Errorf("invalid release context %q or tag_prefix %q", name, entry.TagPrefix)
		}
		if previous, ok := prefixes[entry.TagPrefix]; ok {
			return fmt.Errorf("contexts %s and %s share tag_prefix %q", previous, name, entry.TagPrefix)
		}
		prefixes[entry.TagPrefix] = name
		paths := entry.outputPaths()
		for _, path := range paths {
			if previous, ok := outputs[path]; ok {
				return fmt.Errorf("release contexts %q and %q share output path %q", previous, name, path)
			}
			outputs[path] = name
		}
		if err := entry.validate(); err != nil {
			return fmt.Errorf("contexts.%s: %w", name, err)
		}
	}
	return nil
}

func (r *ReleaseContext) validate() error {
	if r.InitialVersion != "" {
		if _, err := semver.StrictNewVersion(r.InitialVersion); err != nil {
			return fmt.Errorf("initial_version: %w", err)
		}
	}
	paths := r.outputPaths()
	if r.CliffConfig != "" {
		paths = append(paths, r.CliffConfig)
	}
	for _, path := range paths {
		if !filepath.IsLocal(path) || filepath.Clean(path) != path || path == "." {
			return fmt.Errorf("expected a repository-relative path, got %q", path)
		}
	}
	return validateReleaseArtifacts(r.ReleaseArtifacts)
}

func (r *ReleaseContext) Label(base string) string {
	if r.Name == "" {
		return base
	}
	return base + "-" + r.Name
}

func (r *ReleaseContext) GitKeepPath() string {
	return filepath.Join(r.ReleaseNotesDir, ".gitkeep")
}

func (r *ReleaseContext) VersionNumber(tag string) string {
	return strings.TrimPrefix(tag, string(r.TagPrefix))
}
