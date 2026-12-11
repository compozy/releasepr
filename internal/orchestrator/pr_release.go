package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/releasepr/internal/config"

	"github.com/compozy/releasepr/internal/domain"
	"github.com/compozy/releasepr/internal/logger"
	"github.com/compozy/releasepr/internal/repository"
	"github.com/compozy/releasepr/internal/service"
	"github.com/compozy/releasepr/internal/usecase"
	"github.com/spf13/afero"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

// PRReleaseConfig contains configuration for PR release workflow.
type PRReleaseConfig struct {
	ForceRelease   bool
	DryRun         bool
	CIOutput       bool
	SkipPR         bool   // For testing without PR creation
	EnableRollback bool   // Enable saga-based rollback support
	Rollback       bool   // Perform rollback of failed session
	SessionID      string // Session ID for rollback operations
}

// PRReleaseOrchestrator orchestrates the entire PR release workflow.
type PRReleaseOrchestrator struct {
	gitRepo        repository.GitOrchestrationRepository
	githubRepo     repository.GithubExtendedRepository
	fsRepo         repository.FileSystemRepository
	cliffSvc       service.FullCliffService
	npmSvc         service.NpmService
	stateRepo      repository.StateRepository
	artifactRunner releaseArtifactCommandRunner
}

type releaseArtifacts struct {
	changelog    string
	releaseNotes string
}

// NewPRReleaseOrchestrator creates a new PR release orchestrator.
func NewPRReleaseOrchestrator(
	gitRepo repository.GitOrchestrationRepository,
	githubRepo repository.GithubExtendedRepository,
	fsRepo repository.FileSystemRepository,
	cliffSvc service.FullCliffService,
	npmSvc service.NpmService,
) *PRReleaseOrchestrator {
	// Initialize state repository for rollback support
	stateRepo := repository.NewJSONStateRepository(fsRepo, ".release-state")
	return &PRReleaseOrchestrator{
		gitRepo:        gitRepo,
		githubRepo:     githubRepo,
		fsRepo:         fsRepo,
		cliffSvc:       cliffSvc,
		npmSvc:         npmSvc,
		stateRepo:      stateRepo,
		artifactRunner: defaultReleaseArtifactCommandRunner,
	}
}

func (o *PRReleaseOrchestrator) logger(ctx context.Context) *zap.Logger {
	return logger.FromContext(ctx).Named("orchestrator.pr_release")
}

func (o *PRReleaseOrchestrator) logCI(ctx context.Context, ciOutput bool, fields ...zap.Field) {
	if !ciOutput {
		return
	}
	o.logger(ctx).Info("ci_output", fields...)
}

func (o *PRReleaseOrchestrator) logStatus(ctx context.Context, ciOutput bool, message string) {
	if ciOutput {
		o.logger(ctx).Info("ci_status", zap.String("message", message))
		return
	}
	o.logger(ctx).Info(message)
}

// Execute runs the complete PR release workflow.
func (o *PRReleaseOrchestrator) Execute(ctx context.Context, cfg PRReleaseConfig) error {
	if name := config.FromContext(ctx).Release().Name; name != "" {
		scoped := *o
		scoped.stateRepo = repository.NewJSONStateRepository(o.fsRepo, filepath.Join(".release-state", name))
		o = &scoped
	}
	// Handle rollback operation
	if cfg.Rollback {
		return o.performRollback(ctx, cfg.SessionID)
	}

	// Normal execution with optional rollback support
	if cfg.EnableRollback {
		return o.executeWithSaga(ctx, cfg)
	}

	// Legacy execution without rollback support
	return o.executeLegacy(ctx, cfg)
}

// executeLegacy runs the workflow without rollback support (original implementation)
func (o *PRReleaseOrchestrator) executeLegacy(ctx context.Context, cfg PRReleaseConfig) error {
	// Add timeout to match workflow (default 60 minutes for jobs)
	ctx, cancel := context.WithTimeout(ctx, DefaultWorkflowTimeout)
	defer cancel()
	// Validate required environment variables for GitHub operations
	if err := ValidateEnvironmentVariables(ctx, []string{"GITHUB_TOKEN"}); err != nil {
		return fmt.Errorf("environment validation failed: %w", err)
	}
	// Step 1: Check for changes
	hasChanges, latestTag, err := o.checkChanges(ctx)
	if err != nil {
		return fmt.Errorf("failed to check changes: %w", err)
	}
	o.logCI(ctx, cfg.CIOutput, zap.Bool("has_changes", hasChanges))
	o.logCI(ctx, cfg.CIOutput, zap.String("latest_tag", latestTag))
	if !hasChanges && !cfg.ForceRelease {
		o.logStatus(ctx, cfg.CIOutput, "No changes detected since last release")
		return nil
	}
	// Step 2: Calculate version and prepare branch
	version, branchName, err := o.prepareRelease(ctx, latestTag, cfg.CIOutput)
	if err != nil {
		return err
	}
	if version == "" {
		return nil
	}
	// Step 3: Update code and create PR
	return o.updateAndCreatePR(ctx, version, branchName, latestTag, cfg)
}

// prepareRelease calculates version and creates the release branch
func (o *PRReleaseOrchestrator) prepareRelease(
	ctx context.Context,
	latestTag string,
	ciOutput bool,
) (string, string, error) {
	version, err := o.calculateVersion(ctx, latestTag)
	if err != nil {
		return "", "", fmt.Errorf("failed to calculate version: %w", err)
	}
	// Validate version format
	if err := ValidateVersion(config.FromContext(ctx).Release().VersionNumber(version)); err != nil {
		return "", "", fmt.Errorf("invalid version: %w", err)
	}
	skip, err := o.releaseAlreadyMerged(ctx, version)
	if err != nil {
		return "", "", err
	}
	if skip {
		return "", "", nil
	}
	o.logCI(ctx, ciOutput, zap.String("version", version))
	branchName := fmt.Sprintf("release/%s", version)
	// Validate branch name
	if err := ValidateBranchName(branchName); err != nil {
		return "", "", fmt.Errorf("invalid branch name: %w", err)
	}
	if err := o.createReleaseBranch(ctx, branchName); err != nil {
		return "", "", fmt.Errorf("failed to create release branch: %w", err)
	}
	if err := o.gitRepo.CheckoutBranch(ctx, branchName); err != nil {
		return "", "", fmt.Errorf("failed to checkout release branch: %w", err)
	}
	return version, branchName, nil
}

// updateAndCreatePR updates versions, changelog and creates the PR
func (o *PRReleaseOrchestrator) updateAndCreatePR(
	ctx context.Context,
	version, branchName, latestTag string,
	cfg PRReleaseConfig,
) error {
	if err := o.updatePackageVersions(ctx, version); err != nil {
		return fmt.Errorf("failed to update package versions: %w", err)
	}

	artifacts, err := o.generateChangelog(ctx, version)
	if err != nil {
		return fmt.Errorf("failed to generate changelog: %w", err)
	}
	artifactResult, err := o.runReleaseArtifactCommands(ctx, version, branchName, latestTag)
	if err != nil {
		return err
	}

	// Dry-run: stop here so no commit, push or PR is made.
	if cfg.DryRun {
		if !cfg.SkipPR {
			if err := o.supersedeReleasePRs(ctx, branchName, true); err != nil {
				return err
			}
		}
		o.logStatus(ctx, cfg.CIOutput,
			fmt.Sprintf("🛈 Dry-run complete – release %s prepared locally (no commit/push/PR).", version))
		return nil
	}
	if _, err := o.archiveReleaseNotes(ctx, version); err != nil {
		return fmt.Errorf("failed to archive release notes: %w", err)
	}

	if err := o.commitChanges(ctx, version, artifactResult.addPatterns); err != nil {
		return fmt.Errorf("failed to commit changes: %w", err)
	}
	if err := o.gitRepo.PushBranch(ctx, branchName); err != nil {
		return fmt.Errorf("failed to push branch: %w", err)
	}
	if !cfg.SkipPR {
		if err := o.createPullRequest(
			ctx,
			version,
			artifacts.changelog,
			artifacts.releaseNotes,
			branchName,
		); err != nil {
			return fmt.Errorf("failed to create pull request: %w", err)
		}
	}
	if !cfg.SkipPR {
		if err := o.supersedeReleasePRs(ctx, branchName, false); err != nil {
			return err
		}
	}
	o.logStatus(ctx, cfg.CIOutput, fmt.Sprintf("✅ Release PR workflow completed for version %s", version))
	return nil
}

// PreviewContext prepares context outputs in the current checkout without making a release branch.
func (o *PRReleaseOrchestrator) PreviewContext(ctx context.Context, ciOutput bool) error {
	changed, previous, err := o.checkChanges(ctx)
	if err != nil {
		return err
	}
	if !changed {
		o.logStatus(ctx, ciOutput, "No changes detected since last release")
		return nil
	}
	version, err := o.calculateVersion(ctx, previous)
	if err != nil {
		return err
	}
	if _, err := o.generateChangelog(ctx, version); err != nil {
		return err
	}
	if _, err := o.runReleaseArtifactCommands(ctx, version, "release/"+version, previous); err != nil {
		return err
	}
	o.logStatus(ctx, ciOutput, "Prepared release preview for "+version)
	return nil
}

func (o *PRReleaseOrchestrator) checkChanges(ctx context.Context) (bool, string, error) {
	uc := &usecase.CheckChangesUseCase{
		GitRepo:  o.gitRepo,
		CliffSvc: o.cliffSvc,
	}
	return uc.Execute(ctx)
}

func (o *PRReleaseOrchestrator) calculateVersion(ctx context.Context, _ string) (string, error) {
	uc := &usecase.CalculateVersionUseCase{
		GitRepo:  o.gitRepo,
		CliffSvc: o.cliffSvc,
	}
	version, err := uc.Execute(ctx)
	if err != nil {
		return "", err
	}
	return version.Tag(config.FromContext(ctx).Release().TagPrefix), nil
}

func (o *PRReleaseOrchestrator) createReleaseBranch(ctx context.Context, branchName string) error {
	uc := &usecase.CreateReleaseBranchUseCase{
		GitRepo: o.gitRepo,
	}
	return uc.Execute(ctx, branchName)
}

func (o *PRReleaseOrchestrator) updatePackageVersions(ctx context.Context, version string) error {
	if config.FromContext(ctx).Release().Name != "" {
		return nil
	}
	// Update root package.json version (tools/ update removed)
	versionWithoutV := config.FromContext(ctx).Release().VersionNumber(version)
	// Try to update package.json via fsRepo when present; skip silently if absent
	exists, err := afero.Exists(o.fsRepo, packageManifestPath)
	if err != nil {
		return fmt.Errorf("failed to check root package.json: %w", err)
	}
	if exists {
		data, err := afero.ReadFile(o.fsRepo, packageManifestPath)
		if err != nil {
			return fmt.Errorf("failed to read root package.json: %w", err)
		}
		// Use map to preserve all existing fields
		var pkg map[string]any
		if err := json.Unmarshal(data, &pkg); err != nil {
			return fmt.Errorf("failed to parse root package.json: %w", err)
		}
		// Update only the version field
		pkg["version"] = versionWithoutV
		newData, err := json.MarshalIndent(pkg, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to serialize root package.json: %w", err)
		}
		// Add trailing newline to match standard JSON formatting
		newData = append(newData, '\n')
		if err := afero.WriteFile(o.fsRepo, packageManifestPath, newData, FilePermissionsReadWrite); err != nil {
			return fmt.Errorf("failed to write root package.json: %w", err)
		}
	}
	return nil
}

func (o *PRReleaseOrchestrator) generateChangelog(
	ctx context.Context,
	version string,
) (*releaseArtifacts, error) {
	changelog, releaseNotes, err := o.renderReleaseNotes(ctx, version)
	if err != nil {
		return nil, err
	}
	release := config.FromContext(ctx).Release()
	fullChangelog, err := o.cliffSvc.GenerateFullChangelog(ctx, version)
	if err != nil {
		return nil, fmt.Errorf("failed to build complete changelog: %w", err)
	}
	if release.PreserveChangelogHistory {
		previous, err := o.gitRepo.ReadHeadFile(ctx, release.Changelog)
		if err != nil {
			return nil, fmt.Errorf("failed to read committed changelog %s: %w", release.Changelog, err)
		}
		fullChangelog = mergeChangelogHistory(fullChangelog, previous)
	}
	if err := afero.WriteFile(
		o.fsRepo,
		release.Changelog,
		[]byte(fullChangelog),
		FilePermissionsReadWrite,
	); err != nil {
		return nil, fmt.Errorf("failed to write changelog: %w", err)
	}
	previousReleaseNotes, err := readOptionalFile(o.fsRepo, release.ReleaseNotes)
	if err != nil {
		return nil, fmt.Errorf("failed to read existing release notes: %w", err)
	}
	releaseBodyDocument := domain.BuildReleaseBody(changelog, releaseNotes)
	releaseNotesDocument := buildHistoricalReleaseNotesDocument(
		release.TagPrefix,
		version,
		releaseBodyDocument,
		previousReleaseNotes,
	)
	if err := afero.WriteFile(
		o.fsRepo,
		release.ReleaseBody,
		[]byte(releaseBodyDocument),
		FilePermissionsReadWrite,
	); err != nil {
		return nil, fmt.Errorf("failed to write release body: %w", err)
	}
	if err := afero.WriteFile(
		o.fsRepo,
		release.ReleaseNotes,
		[]byte(releaseNotesDocument),
		FilePermissionsReadWrite,
	); err != nil {
		return nil, fmt.Errorf("failed to write release notes: %w", err)
	}
	return &releaseArtifacts{
		changelog:    changelog,
		releaseNotes: releaseNotes,
	}, nil
}

func generatedReleaseFiles(release *config.ReleaseContext) []string {
	files := []string{release.Changelog, release.ReleaseBody, release.ReleaseNotes}
	if release.Name == "" {
		files = append(files, packageManifestPath, packageLockFilePath)
	}
	return files
}

func (o *PRReleaseOrchestrator) commitChanges(ctx context.Context, version string, extraAddPatterns []string) error {
	// Configure git
	user := "github-actions[bot]"
	email := "github-actions[bot]@users.noreply.github.com"
	if err := o.gitRepo.ConfigureUser(ctx, user, email); err != nil {
		return fmt.Errorf("failed to configure git user: %w", err)
	}
	// Add files
	filesToAdd := generatedReleaseFiles(config.FromContext(ctx).Release())
	gitKeepExists, err := afero.Exists(o.fsRepo, config.FromContext(ctx).Release().GitKeepPath())
	if err != nil {
		return fmt.Errorf("failed to inspect release notes gitkeep: %w", err)
	}
	if gitKeepExists {
		filesToAdd = append(filesToAdd, config.FromContext(ctx).Release().GitKeepPath())
	}
	filesToAdd = appendUniqueReleaseFiles(filesToAdd, extraAddPatterns)
	for _, pattern := range filesToAdd {
		// Use git add with pattern, ignore errors for missing files
		if err := o.gitRepo.AddFiles(ctx, pattern); err != nil {
			return fmt.Errorf("failed to add files: %w", err)
		}
	}
	// Commit if there are changes
	message := fmt.Sprintf("build: prepare release %s", version)
	return o.gitRepo.Commit(ctx, message)
}

func (o *PRReleaseOrchestrator) archiveReleaseNotes(
	ctx context.Context,
	version string,
) (*usecase.ArchiveReleaseNotesResult, error) {
	uc := &usecase.ArchiveReleaseNotesUseCase{
		FSRepo:  o.fsRepo,
		GitRepo: o.gitRepo,
	}
	release := config.FromContext(ctx).Release()
	if release.Name == "" {
		return uc.Execute(ctx, version)
	}
	core, err := release.TagPrefix.CoreReleaseTag(version)
	if err != nil {
		return nil, err
	}
	return uc.Execute(ctx, core)
}

func readOptionalFile(fsRepo repository.FileSystemRepository, path string) (string, error) {
	exists, err := afero.Exists(fsRepo, path)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", nil
	}
	data, err := afero.ReadFile(fsRepo, path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func buildHistoricalReleaseNotesDocument(
	prefix domain.TagPrefix,
	version, currentBody, previousDocument string,
) string {
	current := strings.TrimSpace(currentBody)
	previous := removeReleaseNotesVersionSection(prefix, previousDocument, version)
	if current == "" {
		return previous
	}
	if previous == "" {
		return current
	}
	return current + "\n\n" + previous
}

func removeReleaseNotesVersionSection(prefix domain.TagPrefix, document, version string) string {
	targetVersion := strings.TrimPrefix(strings.TrimSpace(version), string(prefix))
	if targetVersion == "" {
		return strings.TrimSpace(document)
	}
	lines := strings.Split(strings.ReplaceAll(document, "\r\n", "\n"), "\n")
	result := make([]string, 0, len(lines))
	skipping := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			skipping = strings.TrimPrefix(headingVersion(trimmed), string(prefix)) == targetVersion
			if skipping {
				continue
			}
		}
		if !skipping {
			result = append(result, line)
		}
	}
	return strings.TrimSpace(strings.Join(result, "\n"))
}

func headingVersion(heading string) string {
	heading = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(heading), "## "))
	fields := strings.Fields(heading)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (o *PRReleaseOrchestrator) createPullRequest(
	ctx context.Context,
	version, changelog, releaseNotes, branchName string,
) error {
	// Create domain version object
	ver, err := domain.NewVersion(config.FromContext(ctx).Release().VersionNumber(version))
	if err != nil {
		return fmt.Errorf("failed to parse version: %w", err)
	}
	// Create domain release object for PR body preparation
	release := &domain.Release{
		Version:      ver,
		Changelog:    changelog,
		ReleaseNotes: releaseNotes,
	}
	uc := &usecase.PreparePRBodyUseCase{}
	body, err := uc.Execute(ctx, release)
	if err != nil {
		return fmt.Errorf("failed to prepare PR body: %w", err)
	}
	title := releasePullRequestTitle(version)
	labels := []string{
		config.FromContext(ctx).Release().Label(releasePRLabelPending),
		config.FromContext(ctx).Release().Label(releasePRLabelAutomated),
	}
	return retryOperation(ctx, func(retryCtx context.Context) error {
		return o.githubRepo.CreateOrUpdatePR(retryCtx, branchName, "main", title, body, labels)
	})
}

func releaseLabels(ctx context.Context) []string {
	release := config.FromContext(ctx).Release()
	return []string{release.Label(releasePRLabelPending), release.Label(releasePRLabelAutomated)}
}

func releasePullRequestTitle(version string) string {
	return fmt.Sprintf("build: release %s", version)
}

// executeWithSaga runs the workflow with saga-based rollback support
func (o *PRReleaseOrchestrator) executeWithSaga(ctx context.Context, cfg PRReleaseConfig) error {
	// Add timeout to match workflow (default 60 minutes for jobs)
	ctx, cancel := context.WithTimeout(ctx, DefaultWorkflowTimeout)
	defer cancel()

	// Validate required environment variables
	if err := ValidateEnvironmentVariables(ctx, []string{"GITHUB_TOKEN"}); err != nil {
		return fmt.Errorf("environment validation failed: %w", err)
	}

	// Initialize saga with current branch info
	saga, err := o.initializeSaga(ctx)
	if err != nil {
		return err
	}

	// Build and execute workflow steps
	if err := o.buildAndExecuteWorkflow(ctx, saga, cfg); err != nil {
		return err
	}

	return nil
}

// initializeSaga creates and configures the saga executor
func (o *PRReleaseOrchestrator) initializeSaga(ctx context.Context) (*SagaExecutor, error) {
	saga := NewSagaExecutor(o.stateRepo, true)

	// Get current branch for rollback
	originalBranch, err := o.gitRepo.GetCurrentBranch(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get current branch: %w", err)
	}
	saga.SetOriginalBranch(originalBranch)
	return saga, nil
}

// buildAndExecuteWorkflow builds all workflow steps and executes the saga
func (o *PRReleaseOrchestrator) buildAndExecuteWorkflow(
	ctx context.Context,
	saga *SagaExecutor,
	cfg PRReleaseConfig,
) error {
	compensator := NewCompensatingActions(o.gitRepo, o.githubRepo, o.fsRepo)
	originalBranch := saga.GetState().OriginalBranch

	// Shared workflow context
	wctx := &workflowContext{
		originalBranch: originalBranch,
	}

	// Add all workflow steps
	o.addCheckChangesStep(saga, cfg, compensator, wctx)
	o.addCalculateVersionStep(saga, cfg, compensator, wctx)
	o.addCreateBranchStep(saga, cfg, compensator, wctx, originalBranch)
	o.addPrepareReleaseArtifactsStep(saga, compensator, wctx)
	o.addArchiveReleaseNotesStep(saga, cfg, compensator, wctx)
	o.addCommitChangesStep(saga, cfg, compensator, wctx)
	o.addPushBranchStep(saga, cfg, compensator, wctx)
	o.addCreatePRStep(saga, cfg, compensator, wctx)

	// Execute the saga
	if err := saga.Execute(ctx); err != nil {
		return fmt.Errorf("workflow failed: %w", err)
	}

	if wctx.version == "" {
		return nil
	}
	// Supersession is post-commit cleanup: failures must preserve the published replacement PR.
	if !cfg.SkipPR {
		if err := o.supersedeReleasePRs(ctx, wctx.branchName, cfg.DryRun); err != nil {
			return err
		}
	}
	o.logStatus(ctx, cfg.CIOutput, fmt.Sprintf("✅ Release PR workflow completed for version %s", wctx.version))
	return nil
}

// workflowContext holds shared state for workflow execution
type workflowContext struct {
	version                    string
	branchName                 string
	hasChanges                 bool
	latestTag                  string
	prNumber                   int
	createdInSession           bool
	localCreatedInSession      bool
	remoteCreatedInSession     bool
	remoteExisted              bool
	changelog                  string
	releaseNotes               string
	originalBranch             string
	releaseArtifactAddPatterns []string
}

// Workflow step methods
func (o *PRReleaseOrchestrator) addCheckChangesStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: "Check Changes",
		Type: domain.OperationTypeCheckChanges,
		Execute: func(ctx context.Context) (map[string]any, error) {
			var err error
			wctx.hasChanges, wctx.latestTag, err = o.checkChanges(ctx)
			if err != nil {
				return nil, fmt.Errorf("failed to check changes: %w", err)
			}
			o.logCI(ctx, cfg.CIOutput, zap.Bool("has_changes", wctx.hasChanges))
			o.logCI(ctx, cfg.CIOutput, zap.String("latest_tag", wctx.latestTag))
			return map[string]any{
				"has_changes": wctx.hasChanges,
				"latest_tag":  wctx.latestTag,
			}, nil
		},
		Compensate: compensator.NoOp,
	})
}

func (o *PRReleaseOrchestrator) addCalculateVersionStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: "Calculate Version",
		Type: domain.OperationTypeCalculateVersion,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if !wctx.hasChanges && !cfg.ForceRelease {
				o.logStatus(ctx, cfg.CIOutput, "No changes detected since last release")
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			o.logger(ctx).Info("Calculating version", zap.String("latest_tag", wctx.latestTag))
			var err error
			wctx.version, err = o.calculateVersion(ctx, wctx.latestTag)
			if err != nil {
				o.logger(ctx).Error("Failed to calculate version", zap.Error(err))
				return nil, fmt.Errorf("failed to calculate version: %w", err)
			}
			if err := ValidateVersion(config.FromContext(ctx).Release().VersionNumber(wctx.version)); err != nil {
				o.logger(ctx).Error("Invalid version", zap.String("version", wctx.version), zap.Error(err))
				return nil, fmt.Errorf("invalid version: %w", err)
			}
			skip, err := o.releaseAlreadyMerged(ctx, wctx.version)
			if err != nil {
				return nil, err
			}
			if skip {
				wctx.version = ""
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			o.logger(ctx).Info("Calculated version", zap.String("version", wctx.version))
			o.logCI(ctx, cfg.CIOutput, zap.String("version", wctx.version))
			saga.SetVersion(wctx.version)
			return map[string]any{"version": wctx.version}, nil
		},
		Compensate: compensator.NoOp,
	})
}

func (o *PRReleaseOrchestrator) addCreateBranchStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
	originalBranch string,
) {
	saga.AddStep(SagaStep{
		Name: "Create Release Branch",
		Type: domain.OperationTypeCreateBranch,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if wctx.version == "" {
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			branchName, err := o.prepareBranchName(ctx, saga, wctx)
			if err != nil {
				return nil, err
			}
			branchExists, remoteExists, err := o.checkBranchExistence(ctx, branchName)
			if err != nil {
				return nil, err
			}
			if cfg.ForceRelease {
				branchExists, err = o.refreshLocalBranch(
					ctx,
					branchName,
					branchExists,
					originalBranch,
				)
				if err != nil {
					return nil, err
				}
			}
			o.logBranchStatus(ctx, branchName, branchExists, remoteExists)
			wctx.localCreatedInSession = !branchExists
			wctx.remoteCreatedInSession = !remoteExists
			wctx.remoteExisted = remoteExists
			wctx.createdInSession = wctx.localCreatedInSession && wctx.remoteCreatedInSession
			if wctx.localCreatedInSession {
				if err := o.createReleaseBranch(ctx, branchName); err != nil {
					return nil, fmt.Errorf("failed to create release branch %s: %w", branchName, err)
				}
			}
			if err := o.gitRepo.CheckoutBranch(ctx, branchName); err != nil {
				return nil, fmt.Errorf("failed to checkout release branch %s: %w", branchName, err)
			}
			o.logger(ctx).Info("Checked out release branch", zap.String("branch", branchName))
			return map[string]any{
				"branch_name":               branchName,
				"original_branch":           originalBranch,
				"created_in_session":        wctx.createdInSession,
				"local_created_in_session":  wctx.localCreatedInSession,
				"remote_created_in_session": wctx.remoteCreatedInSession,
				"remote_exists":             remoteExists,
			}, nil
		},
		Compensate: compensator.DeleteBranch,
	})
}

func (o *PRReleaseOrchestrator) prepareBranchName(
	ctx context.Context,
	saga *SagaExecutor,
	wctx *workflowContext,
) (string, error) {
	wctx.branchName = fmt.Sprintf("release/%s", wctx.version)
	o.logger(ctx).Info("Determined release branch", zap.String("branch", wctx.branchName))
	if err := ValidateBranchName(wctx.branchName); err != nil {
		return "", fmt.Errorf("invalid branch name: %w", err)
	}
	saga.SetBranchName(wctx.branchName)
	return wctx.branchName, nil
}

func (o *PRReleaseOrchestrator) checkBranchExistence(ctx context.Context, branchName string) (bool, bool, error) {
	branches, err := o.gitRepo.ListLocalBranches(ctx)
	if err != nil {
		return false, false, fmt.Errorf("failed to list local branches: %w", err)
	}
	branchExists := slices.Contains(branches, branchName)
	checkCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	remoteExists, err := o.gitRepo.RemoteBranchExists(checkCtx, branchName)
	if err != nil {
		o.logger(ctx).Warn("Failed to check remote branch, assuming it doesn't exist",
			zap.String("branch", branchName),
			zap.Error(err))
		remoteExists = false
	}
	return branchExists, remoteExists, nil
}

func (o *PRReleaseOrchestrator) refreshLocalBranch(
	ctx context.Context,
	branchName string,
	branchExists bool,
	originalBranch string,
) (bool, error) {
	if !branchExists {
		return false, nil
	}
	o.logger(ctx).Info("Force flag set, refreshing local branch", zap.String("branch", branchName))
	if err := o.gitRepo.CheckoutBranch(ctx, originalBranch); err != nil {
		return branchExists, fmt.Errorf("failed to checkout original branch %s: %w", originalBranch, err)
	}
	if err := o.gitRepo.DeleteBranch(ctx, branchName); err != nil {
		return branchExists, fmt.Errorf("failed to delete local branch %s: %w", branchName, err)
	}
	o.logger(ctx).Info("Deleted local branch", zap.String("branch", branchName))
	return false, nil
}

func (o *PRReleaseOrchestrator) logBranchStatus(
	ctx context.Context,
	branchName string,
	branchExists, remoteExists bool,
) {
	switch {
	case branchExists && remoteExists:
		o.logger(ctx).Info(
			"Reusing existing branch",
			zap.String("branch", branchName),
			zap.Bool("local", true),
			zap.Bool("remote", true),
		)
	case branchExists:
		o.logger(ctx).Info("Checking out existing local branch", zap.String("branch", branchName))
	case remoteExists:
		o.logger(ctx).Info("Checking out remote branch", zap.String("branch", branchName))
	default:
		o.logger(ctx).Info("Creating new branch", zap.String("branch", branchName))
	}
}

func (o *PRReleaseOrchestrator) addPrepareReleaseArtifactsStep(
	saga *SagaExecutor,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: "Prepare Release Artifacts",
		Type: domain.OperationTypeUpdatePackages,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if wctx.version == "" {
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			o.logger(ctx).Info("Preparing release artifacts", zap.String("version", wctx.version))
			g, gctx := errgroup.WithContext(ctx)
			var artifacts *releaseArtifacts
			g.Go(func() error {
				o.logger(gctx).Info("Updating package versions", zap.String("version", wctx.version))
				if err := o.updatePackageVersions(gctx, wctx.version); err != nil {
					o.logger(gctx).Error("Failed to update package versions", zap.Error(err))
					return fmt.Errorf("failed to update package versions: %w", err)
				}
				o.logger(gctx).Info("Updated package versions", zap.String("version", wctx.version))
				return nil
			})
			g.Go(func() error {
				o.logger(gctx).Info("Generating changelog", zap.String("version", wctx.version))
				var err error
				artifacts, err = o.generateChangelog(gctx, wctx.version)
				if err != nil {
					o.logger(gctx).Error("Failed to generate changelog", zap.Error(err))
					return fmt.Errorf("failed to generate changelog: %w", err)
				}
				o.logger(gctx).Info("Generated changelog", zap.String("version", wctx.version))
				return nil
			})
			if err := g.Wait(); err != nil {
				return nil, err
			}
			artifactResult, err := o.runReleaseArtifactCommands(ctx, wctx.version, wctx.branchName, wctx.latestTag)
			if err != nil {
				return nil, err
			}
			wctx.changelog = artifacts.changelog
			wctx.releaseNotes = artifacts.releaseNotes
			wctx.releaseArtifactAddPatterns = artifactResult.addPatterns
			o.logger(ctx).Info("Release artifacts prepared successfully", zap.String("version", wctx.version))
			modifiedFiles := generatedReleaseFiles(config.FromContext(ctx).Release())
			modifiedFiles = append(modifiedFiles, artifactResult.modifiedFiles...)
			return map[string]any{
				"modified_files": modifiedFiles,
				"created_files":  artifactResult.createdFiles,
				"changelog":      artifacts.changelog,
				"release_notes":  artifacts.releaseNotes,
			}, nil
		},
		Compensate: compensator.RestoreFiles,
	})
}

func (o *PRReleaseOrchestrator) addArchiveReleaseNotesStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: "Archive Release Notes",
		Type: domain.OperationTypeArchiveNotes,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if wctx.version == "" || cfg.DryRun {
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			o.logger(ctx).Info("Archiving release notes", zap.String("version", wctx.version))
			result, err := o.archiveReleaseNotes(ctx, wctx.version)
			if err != nil {
				o.logger(ctx).Error("Failed to archive release notes", zap.Error(err))
				return nil, fmt.Errorf("failed to archive release notes: %w", err)
			}
			return result.ToRollbackData(), nil
		},
		Compensate: compensator.RestoreArchivedReleaseNotes,
	})
}

func (o *PRReleaseOrchestrator) addCommitChangesStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: "Commit Changes",
		Type: domain.OperationTypeCommitChanges,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if wctx.version == "" || cfg.DryRun {
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			o.logger(ctx).Info("Committing changes", zap.String("version", wctx.version))
			if err := o.commitChanges(ctx, wctx.version, wctx.releaseArtifactAddPatterns); err != nil {
				o.logger(ctx).Error("Failed to commit changes", zap.Error(err))
				return nil, fmt.Errorf("failed to commit changes: %w", err)
			}
			o.logger(ctx).Info("Committed changes", zap.String("version", wctx.version))
			return map[string]any{
				"commit_sha": "HEAD",
			}, nil
		},
		Compensate: compensator.ResetCommit,
	})
}

func appendUniqueReleaseFiles(files []string, extra []string) []string {
	seen := make(map[string]struct{}, len(files)+len(extra))
	result := make([]string, 0, len(files)+len(extra))
	for _, file := range files {
		if _, ok := seen[file]; ok {
			continue
		}
		seen[file] = struct{}{}
		result = append(result, file)
	}
	for _, file := range extra {
		if _, ok := seen[file]; ok {
			continue
		}
		seen[file] = struct{}{}
		result = append(result, file)
	}
	return result
}

func (o *PRReleaseOrchestrator) addPushBranchStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: "Push Branch",
		Type: domain.OperationTypePushBranch,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if wctx.version == "" || cfg.DryRun {
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			// Use force push when the remote branch already existed to update the automated release PR branch.
			var err error
			if wctx.remoteExisted {
				o.logger(ctx).Info("Force pushing branch", zap.String("branch", wctx.branchName))
				err = o.gitRepo.PushBranchForce(ctx, wctx.branchName)
			} else {
				o.logger(ctx).Info("Pushing new branch", zap.String("branch", wctx.branchName))
				err = o.gitRepo.PushBranch(ctx, wctx.branchName)
			}
			if err != nil {
				o.logger(ctx).Error("Failed to push branch", zap.String("branch", wctx.branchName), zap.Error(err))
				return nil, fmt.Errorf("failed to push branch %s: %w", wctx.branchName, err)
			}
			o.logger(ctx).Info("Pushed branch", zap.String("branch", wctx.branchName))
			return map[string]any{
				"pushed":                    true,
				"branch_name":               wctx.branchName,
				"created_in_session":        wctx.createdInSession,
				"local_created_in_session":  wctx.localCreatedInSession,
				"remote_created_in_session": wctx.remoteCreatedInSession,
				"original_branch":           wctx.originalBranch,
			}, nil
		},
		Compensate: compensator.DeleteBranch,
	})
}

func (o *PRReleaseOrchestrator) addCreatePRStep(
	saga *SagaExecutor,
	cfg PRReleaseConfig,
	compensator *CompensatingActions,
	wctx *workflowContext,
) {
	saga.AddStep(SagaStep{
		Name: createPullRequestStepName,
		Type: domain.OperationTypeCreatePR,
		Execute: func(ctx context.Context) (map[string]any, error) {
			if wctx.version == "" || cfg.SkipPR || cfg.DryRun {
				return map[string]any{sagaStepSkipKey: true}, nil
			}
			o.logger(ctx).Info("Preparing pull request", zap.String("version", wctx.version))
			changelog := wctx.changelog
			ver, err := domain.NewVersion(config.FromContext(ctx).Release().VersionNumber(wctx.version))
			if err != nil {
				o.logger(ctx).Error("Failed to parse version", zap.String("version", wctx.version), zap.Error(err))
				return nil, fmt.Errorf("failed to parse version: %w", err)
			}
			release := &domain.Release{
				Version:      ver,
				Changelog:    changelog,
				ReleaseNotes: wctx.releaseNotes,
			}
			uc := &usecase.PreparePRBodyUseCase{}
			body, err := uc.Execute(ctx, release)
			if err != nil {
				o.logger(ctx).Error("Failed to prepare PR body", zap.Error(err))
				return nil, fmt.Errorf("failed to prepare PR body: %w", err)
			}
			title := releasePullRequestTitle(wctx.version)
			labels := []string{
				config.FromContext(ctx).Release().Label(releasePRLabelPending),
				config.FromContext(ctx).Release().Label(releasePRLabelAutomated),
			}
			o.logger(ctx).Info("Creating or updating pull request",
				zap.String("branch", wctx.branchName),
				zap.String("base", "main"),
				zap.String("title", title),
				zap.Strings("labels", labels),
			)
			err = o.githubRepo.CreateOrUpdatePR(ctx, wctx.branchName, "main", title, body, labels)
			if err != nil {
				o.logger(ctx).Error("Failed to create or update PR", zap.Error(err))
				return nil, fmt.Errorf("failed to create or update PR from %s to main: %w", wctx.branchName, err)
			}
			o.logger(ctx).Info("Created or updated pull request", zap.String("branch", wctx.branchName))
			wctx.prNumber = 0 // Placeholder since CreateOrUpdatePR doesn't return PR number
			return map[string]any{
				"pr_number": wctx.prNumber,
			}, nil
		},
		Compensate: compensator.ClosePullRequest,
	})
}

// performRollback rolls back a failed release session
func (o *PRReleaseOrchestrator) performRollback(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		// Load the latest session if no ID provided
		state, err := o.stateRepo.LoadLatest(ctx)
		if err != nil {
			return fmt.Errorf("failed to load latest session: %w", err)
		}
		sessionID = state.SessionID
	}

	// Load the saga from state
	saga, err := LoadExistingSaga(ctx, o.stateRepo, sessionID)
	if err != nil {
		return fmt.Errorf("failed to load saga: %w", err)
	}

	// Create compensating actions handler
	compensator := NewCompensatingActions(o.gitRepo, o.githubRepo, o.fsRepo)

	// Rebuild saga steps with compensating actions
	// This is needed because the loaded saga doesn't have the function pointers
	o.rebuildSagaSteps(saga, compensator)

	// Perform rollback
	if err := saga.Rollback(ctx); err != nil {
		return fmt.Errorf("rollback failed: %w", err)
	}

	o.logger(ctx).Info("Rollback completed successfully")
	return nil
}

// rebuildSagaSteps rebuilds the saga steps with compensating actions
func (o *PRReleaseOrchestrator) rebuildSagaSteps(saga *SagaExecutor, compensator *CompensatingActions) {
	// Map operation types to compensating actions
	compensateMap := map[domain.OperationType]func(context.Context, map[string]any) error{
		domain.OperationTypeCheckChanges:      compensator.NoOp,
		domain.OperationTypeCalculateVersion:  compensator.NoOp,
		domain.OperationTypeCreateBranch:      compensator.DeleteBranch,
		domain.OperationTypeUpdatePackages:    compensator.RestoreFiles,
		domain.OperationTypeGenerateChangelog: compensator.RestoreFiles,
		domain.OperationTypeArchiveNotes:      compensator.RestoreArchivedReleaseNotes,
		domain.OperationTypeCommitChanges:     compensator.ResetCommit,
		domain.OperationTypePushBranch:        compensator.DeleteBranch,
		domain.OperationTypeCreatePR:          compensator.ClosePullRequest,
	}

	// Rebuild steps with compensating actions
	for _, op := range saga.GetState().Operations {
		if compensate, ok := compensateMap[op.Type]; ok {
			saga.AddStep(SagaStep{
				Name:       string(op.Type),
				Type:       op.Type,
				Execute:    nil, // Not needed for rollback
				Compensate: compensate,
			})
		}
	}
}
