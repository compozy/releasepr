package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/compozy/releasepr/internal/config"
	"github.com/compozy/releasepr/internal/domain"
)

// goReleaserService implements the GoReleaserService interface
type goReleaserService struct {
	snapshotVersion func(context.Context) (*domain.Version, string, error)
}

// NewGoReleaserService creates a new GoReleaserService
func NewGoReleaserService(snapshotVersion func(context.Context) (*domain.Version, string, error)) GoReleaserService {
	return &goReleaserService{snapshotVersion: snapshotVersion}
}

// Run executes goreleaser with the provided arguments
func (s *goReleaserService) Run(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "goreleaser", args...)
	cfg := config.FromContext(ctx)
	if len(cfg.Contexts) != 0 {
		version, previous, err := s.snapshotVersion(ctx)
		if err != nil {
			return fmt.Errorf("resolve snapshot version: %w", err)
		}
		cmd.Env = append(os.Environ(), "GORELEASER_CURRENT_TAG="+version.Tag(cfg.Release().TagPrefix),
			"GORELEASER_PREVIOUS_TAG="+previous)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("goreleaser failed: %w", err)
	}
	return nil
}
