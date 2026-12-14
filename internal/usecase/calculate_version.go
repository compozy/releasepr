package usecase

import (
	"context"
	"fmt"
	"os"

	"github.com/compozy/releasepr/internal/config"

	"github.com/compozy/releasepr/internal/domain"
	"github.com/compozy/releasepr/internal/repository"
	"github.com/compozy/releasepr/internal/service"
)

// CalculateVersionUseCase contains the logic for the calculate-version command.

type CalculateVersionUseCase struct {
	GitRepo  repository.GitRepository
	CliffSvc service.CliffService
}

// Execute runs the use case.
func (uc *CalculateVersionUseCase) Execute(ctx context.Context) (*domain.Version, error) {
	version, _, err := uc.WithPredecessor(ctx)
	return version, err
}

// WithPredecessor returns both release identities from the same tag lookup.
func (uc *CalculateVersionUseCase) WithPredecessor(ctx context.Context) (*domain.Version, string, error) {
	latestTag, err := uc.GitRepo.LatestTag(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("failed to get latest tag: %w", err)
	}
	version, err := uc.fromTag(ctx, latestTag)
	return version, latestTag, err
}

func (uc *CalculateVersionUseCase) fromTag(ctx context.Context, latestTag string) (*domain.Version, error) {
	var err error
	release := config.FromContext(ctx).Release()
	if latestTag == "" && release.Name == "" && !release.HasPathScope() {
		if initialVersion := os.Getenv("INITIAL_VERSION"); initialVersion != "" {
			latestTag = initialVersion
		} else {
			latestTag = "v0.0.0" // Default fallback
		}
	}
	var computed *domain.Version
	if latestTag == "" && release.InitialVersion != "" {
		computed, err = domain.NewVersion(release.InitialVersion)
	} else {
		computed, err = uc.CliffSvc.CalculateNextVersion(ctx, latestTag)
	}
	if err != nil {
		return nil, err
	}
	return declaredReleaseVersion(ctx, uc.GitRepo, computed)
}

func declaredReleaseVersion(
	ctx context.Context,
	gitRepo repository.GitRepository,
	computed *domain.Version,
) (*domain.Version, error) {
	messages, err := gitRepo.CommitMessagesSinceStableRelease(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read release-as declarations: %w", err)
	}
	declared, err := config.FromContext(ctx).Release().TagPrefix.ReleaseAsVersion(messages)
	if err != nil {
		return nil, err
	}
	return domain.ResolveReleaseAs(computed, declared)
}
