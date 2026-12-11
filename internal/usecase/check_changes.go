package usecase

import (
	"context"
	"fmt"

	"github.com/compozy/releasepr/internal/config"

	"github.com/compozy/releasepr/internal/repository"
	"github.com/compozy/releasepr/internal/service"
)

// CheckChangesUseCase contains the logic for the check-changes command.

type CheckChangesUseCase struct {
	GitRepo  repository.GitRepository
	CliffSvc service.CliffService
}

// Execute runs the use case.
func (uc *CheckChangesUseCase) Execute(ctx context.Context) (bool, string, error) {
	latestTag, err := uc.GitRepo.LatestTag(ctx)
	if err != nil {
		return false, "", fmt.Errorf("failed to get latest tag: %w", err)
	}
	release := config.FromContext(ctx).Release()
	if latestTag == "" && !release.HasPathScope() {
		return true, "", nil // Initial release
	}
	commitsSince, err := uc.GitRepo.CommitsSinceTag(ctx, latestTag)
	if err != nil {
		return false, latestTag, fmt.Errorf("failed to get commits since tag: %w", err)
	}
	if commitsSince == 0 {
		return false, latestTag, nil
	}
	if latestTag == "" {
		return true, "", nil
	}
	nextVer, err := uc.CliffSvc.CalculateNextVersion(ctx, latestTag)
	if err != nil {
		return false, latestTag, fmt.Errorf("failed to calculate next version: %w", err)
	}
	if nextVer.Tag(release.TagPrefix) != latestTag {
		return true, latestTag, nil
	}
	if !release.HasPathScope() && release.Name == "" {
		return false, latestTag, nil
	}
	version, err := declaredReleaseVersion(ctx, uc.GitRepo, nextVer)
	if err != nil {
		return false, latestTag, err
	}
	return version.Tag(release.TagPrefix) != latestTag, latestTag, nil
}
