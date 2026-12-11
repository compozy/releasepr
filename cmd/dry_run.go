// cmd/dry_run.go
package cmd

import (
	"github.com/compozy/releasepr/internal/config"
	"github.com/compozy/releasepr/internal/orchestrator"
	"github.com/spf13/cobra"
)

func NewDryRunCmd(o *orchestrator.DryRunOrchestrator, releases *orchestrator.PRReleaseOrchestrator) *cobra.Command {
	var ciOutput bool
	cmd := &cobra.Command{
		Use:   "dry-run",
		Short: "Perform dry-run validations for release PR",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if config.FromContext(cmd.Context()).Release().Name != "" {
				return releases.PreviewContext(cmd.Context(), ciOutput)
			}
			cfg := orchestrator.DryRunConfig{
				CIOutput: ciOutput,
			}
			return o.Execute(cmd.Context(), cfg)
		},
	}
	cmd.Flags().BoolVar(&ciOutput, "ci-output", false, "Output in CI-friendly format")
	return cmd
}
