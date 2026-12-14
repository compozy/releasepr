package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/releasepr/internal/orchestrator"
	"github.com/spf13/cobra"
)

func NewPrepareCmd(releases *orchestrator.PRReleaseOrchestrator) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "prepare",
		Short: "Prepare release files for the checked-out HEAD without publishing",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if format != planFormatGitHub && format != planFormatJSON {
				return fmt.Errorf("unsupported prepare format %q: expected json or github", format)
			}
			result, err := releases.Prepare(cmd.Context())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if format == planFormatJSON {
				if !result.HasChanges {
					return json.NewEncoder(out).Encode(map[string]bool{"has_changes": false})
				}
				return json.NewEncoder(out).Encode(result)
			}
			lines := []string{fmt.Sprintf("has_changes=%t", result.HasChanges)}
			if result.HasChanges {
				lines = append(
					lines,
					"release_version="+result.Version,
					"release_tag="+result.Tag,
					"release_commit="+result.Commit,
					"release_previous_tag="+result.PreviousTag,
					"release_body="+result.Body,
				)
			}
			for _, line := range lines {
				if strings.ContainsAny(line, "\r\n") {
					return fmt.Errorf("GitHub output values must be single-line")
				}
			}
			_, err = fmt.Fprintln(out, strings.Join(lines, "\n"))
			return err
		},
	}
	cmd.Flags().StringVar(&format, "format", planFormatJSON, "Output format: json or github")
	return cmd
}
