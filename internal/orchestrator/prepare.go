package orchestrator

import (
	"context"
	"fmt"

	"github.com/compozy/releasepr/internal/config"
	"github.com/compozy/releasepr/internal/repository"
)

type PreparedRelease struct {
	HasChanges  bool   `json:"has_changes"`
	Version     string `json:"release_version,omitempty"`
	Tag         string `json:"release_tag,omitempty"`
	Commit      string `json:"release_commit,omitempty"`
	PreviousTag string `json:"release_previous_tag"`
	Body        string `json:"release_body,omitempty"`
}

// Use the checked-out history instead of LatestTag's remote tag refresh.
type checkoutHistory struct {
	repository.GitOrchestrationRepository
	tag string
}

func (h checkoutHistory) LatestTag(context.Context) (string, error) {
	return h.tag, nil
}

// Prepare operates on a copy so the local tag policy applies only to this run.
func (o *PRReleaseOrchestrator) Prepare(ctx context.Context) (*PreparedRelease, error) {
	head, err := o.gitRepo.GetHeadCommit(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve HEAD: %w", err)
	}
	previous, err := o.gitRepo.PreviousReleaseTag(ctx, head, "")
	if err != nil {
		return nil, fmt.Errorf("resolve previous release: %w", err)
	}
	local := *o
	local.gitRepo = checkoutHistory{o.gitRepo, previous}
	changed, _, err := local.checkChanges(ctx)
	if err != nil {
		return nil, err
	}
	if !changed {
		return &PreparedRelease{}, nil
	}
	tag, err := local.calculateVersion(ctx, previous)
	if err != nil {
		return nil, err
	}
	branch, err := o.gitRepo.GetCurrentBranch(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve current branch: %w", err)
	}
	if err := o.updatePackageVersions(ctx, tag); err != nil {
		return nil, err
	}
	if _, err := o.generateChangelog(ctx, tag); err != nil {
		return nil, err
	}
	if _, err := o.runReleaseArtifactCommands(ctx, tag, branch, previous); err != nil {
		return nil, err
	}
	release := config.FromContext(ctx).Release()
	return &PreparedRelease{
		HasChanges:  true,
		Version:     release.VersionNumber(tag),
		Tag:         tag,
		Commit:      head,
		PreviousTag: previous,
		Body:        release.ReleaseBody,
	}, nil
}
