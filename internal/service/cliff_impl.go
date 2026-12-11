package service

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/compozy/releasepr/internal/config"

	"github.com/compozy/releasepr/internal/domain"
)

type commandExecutor func(ctx context.Context, name string, args ...string) ([]byte, error)

const (
	cliffArgTag               = "--tag"
	cliffArgStrip      string = "--strip"
	cliffArgUnreleased string = "--unreleased"
	cliffCommand       string = "git-cliff"
	cliffStripAll      string = "all"
)

// cliffService is the implementation of the CliffService interface.
type cliffService struct {
	timeout  time.Duration
	executor commandExecutor
}

// NewCliffService creates a new CliffService.
func NewCliffService() FullCliffService {
	return &cliffService{
		timeout: DefaultCliffTimeout,
	}
}

// GenerateReleaseBodyChangelog renders one release body from its canonical Git range.
func (s *cliffService) GenerateReleaseBodyChangelog(
	ctx context.Context,
	tag string,
	gitRange string,
	initialRelease bool,
) (string, error) {
	if err := s.sanitizeVersion(config.FromContext(ctx).Release().VersionNumber(tag)); err != nil {
		return "", fmt.Errorf("invalid release tag: %w", err)
	}
	if err := domain.ValidateReleaseSelector(gitRange, initialRelease); err != nil {
		return "", err
	}
	args := []string{cliffArgTag, tag, cliffArgStrip, cliffStripAll}
	if initialRelease {
		args = append([]string{cliffArgUnreleased}, args...)
	} else {
		args = append(args, gitRange)
	}
	output, err := s.runCommand(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("failed to execute git-cliff: %w", err)
	}
	return s.validateChangelogOutput(output)
}

func (s *cliffService) runCommand(ctx context.Context, args ...string) ([]byte, error) {
	args = append(config.FromContext(ctx).Release().CliffArgs(), args...)
	if s.executor != nil {
		return s.executor(ctx, cliffCommand, args...)
	}
	return s.executeCommand(ctx, cliffCommand, args...)
}

// sanitizeTag validates and sanitizes a git tag to prevent command injection.
func (s *cliffService) sanitizeTag(tag string) error {
	if tag == "" {
		return nil // Empty tag is valid
	}
	// Allow only valid git tag characters: alphanumeric, dots, hyphens, underscores, slashes
	// and the 'v' prefix for version tags
	validTag := regexp.MustCompile(`^[a-zA-Z0-9._/\-]+$`)
	if !validTag.MatchString(tag) {
		return fmt.Errorf("invalid tag format: %s", tag)
	}
	// Prevent directory traversal
	if strings.Contains(tag, "..") {
		return fmt.Errorf("invalid tag: contains directory traversal")
	}
	// Limit tag length to prevent buffer overflow attacks
	if len(tag) > 255 {
		return fmt.Errorf("tag too long: maximum 255 characters")
	}
	return nil
}

// sanitizeVersion validates and sanitizes a version string.
func (s *cliffService) sanitizeVersion(version string) error {
	if version == "" {
		return fmt.Errorf("version cannot be empty")
	}
	// Version should follow semantic versioning pattern
	validVersion := regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[a-zA-Z0-9.-]+)?(\+[a-zA-Z0-9.-]+)?$`)
	if !validVersion.MatchString(version) {
		return fmt.Errorf("invalid version format: %s", version)
	}
	if len(version) > 100 {
		return fmt.Errorf("version too long: maximum 100 characters")
	}
	return nil
}

// sanitizeMode validates the changelog generation mode.
func (s *cliffService) sanitizeMode(mode string) error {
	validModes := map[string]bool{
		"unreleased": true,
		"current":    true,
		"initial":    true,
		"release":    true,
		"update":     true,
		"":           true, // Empty mode defaults to current
	}
	if !validModes[mode] {
		return fmt.Errorf("invalid mode: %s", mode)
	}
	return nil
}

// executeCommand runs a command with timeout and proper resource cleanup.
func (s *cliffService) executeCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	// Create context with timeout
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)

	// Capture both stdout and stderr for better error handling
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("command timed out after %v", s.timeout)
		}
		// Include stderr in error message for debugging
		errMsg := stderr.String()
		if errMsg != "" {
			return nil, fmt.Errorf("command failed: %w (stderr: %s)", err, errMsg)
		}
		return nil, fmt.Errorf("command failed: %w", err)
	}

	return stdout.Bytes(), nil
}

// CalculateNextVersion calculates the next version based on the commit history.
func (s *cliffService) CalculateNextVersion(ctx context.Context, latestTag string) (*domain.Version, error) {
	// Sanitize input to prevent command injection
	if err := s.sanitizeTag(latestTag); err != nil {
		return nil, fmt.Errorf("invalid latest tag: %w", err)
	}

	// git-cliff determines the next version relative to the most recent tag
	// automatically.  Supplying --tag together with --bumped-version makes it
	// interpret the given tag as the *target* version, which results in the
	// same tag being echoed back.  Therefore we only need --bumped-version.
	args := []string{"--bumped-version"}
	if config.FromContext(ctx).Release().Name != "" && latestTag != "" {
		args = append(args, latestTag+"..HEAD")
	}

	output, err := s.runCommand(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to execute git-cliff: %w", err)
	}

	// Validate output before parsing
	versionStr := config.FromContext(ctx).Release().VersionNumber(strings.TrimSpace(string(output)))
	if versionStr == "" {
		return nil, fmt.Errorf("git-cliff returned empty version")
	}

	// Additional validation of the version string
	if err := s.sanitizeVersion(versionStr); err != nil {
		return nil, fmt.Errorf("git-cliff returned invalid version: %w", err)
	}

	return domain.NewVersion(versionStr)
}

func (s *cliffService) changelogArgs(ctx context.Context, version, mode string) ([]string, error) {
	if version != "" {
		if err := s.sanitizeVersion(config.FromContext(ctx).Release().VersionNumber(version)); err != nil {
			return nil, fmt.Errorf("invalid version: %w", err)
		}
	}
	if err := s.sanitizeMode(mode); err != nil {
		return nil, fmt.Errorf("invalid mode: %w", err)
	}
	switch mode {
	case "unreleased", "update":
		return []string{cliffArgUnreleased}, nil
	case "release":
		if version == "" {
			return nil, fmt.Errorf("version required for release mode")
		}
		return []string{cliffArgUnreleased, cliffArgTag, version, cliffArgStrip, cliffStripAll}, nil
	default:
		return []string{cliffArgUnreleased}, nil
	}
}

func (s *cliffService) fullChangelogArgs(ctx context.Context, version string) ([]string, error) {
	if version == "" {
		return []string{"-o", "-"}, nil
	}
	if err := s.sanitizeVersion(config.FromContext(ctx).Release().VersionNumber(version)); err != nil {
		return nil, fmt.Errorf("invalid version: %w", err)
	}
	return []string{cliffArgTag, version, "-o", "-"}, nil
}

func (s *cliffService) validateChangelogOutput(output []byte) (string, error) {
	changelog := strings.TrimSpace(string(output))
	if changelog == "" {
		return "", fmt.Errorf("git-cliff returned empty changelog")
	}
	return changelog, nil
}

// GenerateChangelog generates a changelog.
func (s *cliffService) GenerateChangelog(ctx context.Context, version, mode string) (string, error) {
	args, err := s.changelogArgs(ctx, version, mode)
	if err != nil {
		return "", err
	}
	output, err := s.runCommand(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("failed to execute git-cliff: %w", err)
	}
	return s.validateChangelogOutput(output)
}

// GenerateFullChangelog renders the complete changelog using git-cliff.
func (s *cliffService) GenerateFullChangelog(ctx context.Context, version string) (string, error) {
	args, err := s.fullChangelogArgs(ctx, version)
	if err != nil {
		return "", err
	}
	output, err := s.runCommand(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("failed to execute git-cliff: %w", err)
	}
	return s.validateChangelogOutput(output)
}
