package usecase

import (
	"errors"
	"testing"

	"github.com/compozy/releasepr/internal/config"
	"github.com/compozy/releasepr/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalculateVersionUseCase_Execute(t *testing.T) {
	t.Run("Should use the named initial version and apply a scoped footer", func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.Contexts = map[string]config.ReleaseContext{"ui": {TagPrefix: "ui-v", InitialVersion: "0.1.13"}}
		require.NoError(t, cfg.SelectReleaseContext("ui"))
		ctx := config.IntoContext(t.Context(), cfg)
		gitRepo := new(mockGitRepository)
		gitRepo.On("LatestTag", ctx).Return("", nil)
		gitRepo.On("CommitMessagesSinceStableRelease", ctx).Return([]string{"fix: ui\n\nRelease-As: ui-v0.2.0"}, nil)
		uc := CalculateVersionUseCase{GitRepo: gitRepo, CliffSvc: new(mockCliffService)}
		v, err := uc.Execute(ctx)
		require.NoError(t, err)
		assert.Equal(t, "0.2.0", v.Version.String())
	})
	t.Run("Should calculate next version from latest tag", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{
			GitRepo:  gitRepo,
			CliffSvc: cliffSvc,
		}
		ctx := testUseCaseContext(t)
		expectedVer, _ := domain.NewVersion("v1.1.0")
		gitRepo.On("LatestTag", ctx).Return("v1.0.0", nil)
		cliffSvc.On("CalculateNextVersion", ctx, "v1.0.0").Return(expectedVer, nil)
		gitRepo.On("CommitMessagesSinceStableRelease", ctx).Return([]string{"feat: add thing"}, nil)
		version, err := uc.Execute(ctx)
		require.NoError(t, err)
		assert.Equal(t, expectedVer, version)
		gitRepo.AssertExpectations(t)
		cliffSvc.AssertExpectations(t)
	})
	t.Run("Should calculate initial version when no tag exists", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{
			GitRepo:  gitRepo,
			CliffSvc: cliffSvc,
		}
		ctx := testUseCaseContext(t)
		expectedVer, _ := domain.NewVersion("v0.1.0")
		gitRepo.On("LatestTag", ctx).Return("", nil)
		// When no tag exists, the use case now defaults to "v0.0.0"
		cliffSvc.On("CalculateNextVersion", ctx, "v0.0.0").Return(expectedVer, nil)
		gitRepo.On("CommitMessagesSinceStableRelease", ctx).Return([]string(nil), nil)
		version, err := uc.Execute(ctx)
		require.NoError(t, err)
		assert.Equal(t, expectedVer, version)
		gitRepo.AssertExpectations(t)
		cliffSvc.AssertExpectations(t)
	})
	t.Run("Should use INITIAL_VERSION when no tag exists and env var is set", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{
			GitRepo:  gitRepo,
			CliffSvc: cliffSvc,
		}
		ctx := testUseCaseContext(t)
		expectedVer, _ := domain.NewVersion("v1.0.0")

		// Set INITIAL_VERSION environment variable
		t.Setenv("INITIAL_VERSION", "v0.5.0")

		gitRepo.On("LatestTag", ctx).Return("", nil)
		// Should use INITIAL_VERSION value
		cliffSvc.On("CalculateNextVersion", ctx, "v0.5.0").Return(expectedVer, nil)
		gitRepo.On("CommitMessagesSinceStableRelease", ctx).Return([]string(nil), nil)
		version, err := uc.Execute(ctx)
		require.NoError(t, err)
		assert.Equal(t, expectedVer, version)
		gitRepo.AssertExpectations(t)
		cliffSvc.AssertExpectations(t)
	})
	t.Run("Should handle error when getting latest tag", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{
			GitRepo:  gitRepo,
			CliffSvc: cliffSvc,
		}
		ctx := testUseCaseContext(t)
		expectedErr := errors.New("git error")
		gitRepo.On("LatestTag", ctx).Return("", expectedErr)
		version, err := uc.Execute(ctx)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get latest tag")
		assert.Nil(t, version)
		gitRepo.AssertExpectations(t)
	})
	t.Run("Should handle error when calculating next version", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{
			GitRepo:  gitRepo,
			CliffSvc: cliffSvc,
		}
		ctx := testUseCaseContext(t)
		expectedErr := errors.New("cliff error")
		gitRepo.On("LatestTag", ctx).Return("v1.0.0", nil)
		cliffSvc.On("CalculateNextVersion", ctx, "v1.0.0").Return((*domain.Version)(nil), expectedErr)
		version, err := uc.Execute(ctx)
		assert.Error(t, err)
		assert.Equal(t, expectedErr, err)
		assert.Nil(t, version)
		gitRepo.AssertExpectations(t)
		cliffSvc.AssertExpectations(t)
	})
	t.Run("Should release as the version declared by a Release-As footer", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{GitRepo: gitRepo, CliffSvc: cliffSvc}
		ctx := testUseCaseContext(t)
		computed, _ := domain.NewVersion("v0.3.0")
		gitRepo.On("LatestTag", ctx).Return("v0.3.0-beta.38", nil)
		cliffSvc.On("CalculateNextVersion", ctx, "v0.3.0-beta.38").Return(computed, nil)
		gitRepo.On("CommitMessagesSinceStableRelease", ctx).Return(
			[]string{"fix: polish", "build: leave beta\n\nRelease-As: 0.4.0"},
			nil,
		)
		version, err := uc.Execute(ctx)
		require.NoError(t, err)
		assert.Equal(t, "v0.4.0", version.String())
	})
	t.Run("Should fail when a Release-As footer moves the version backwards", func(t *testing.T) {
		gitRepo := new(mockGitRepository)
		cliffSvc := new(mockCliffService)
		uc := &CalculateVersionUseCase{GitRepo: gitRepo, CliffSvc: cliffSvc}
		ctx := testUseCaseContext(t)
		computed, _ := domain.NewVersion("v1.1.0")
		gitRepo.On("LatestTag", ctx).Return("v1.0.0", nil)
		cliffSvc.On("CalculateNextVersion", ctx, "v1.0.0").Return(computed, nil)
		gitRepo.On("CommitMessagesSinceStableRelease", ctx).Return([]string{"fix: a\n\nRelease-As: 1.0.1"}, nil)
		version, err := uc.Execute(ctx)
		assert.ErrorContains(t, err, "lower than the computed version")
		assert.Nil(t, version)
	})
}
