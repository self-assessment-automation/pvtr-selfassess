// SPDX-License-Identifier: Apache-2.0

// Command pvtr-selfassess is a Privateer plugin that evaluates a project's
// OpenChain self-certification evidence against the Gemara checklist
// catalogs. Run it from pvtr, or directly:
//
//	pvtr-selfassess evaluate --root . --out output/pvtr-checklist-evaluation.json
//
// It never certifies anything or issues a declaration.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gemaraproj/go-gemara"
	"github.com/privateerproj/privateer-sdk/command"
	"github.com/privateerproj/privateer-sdk/pluginkit"
	"github.com/privateerproj/privateer-sdk/shared"
	"github.com/self-assessment-automation/pvtr-selfassess/data"
	"github.com/self-assessment-automation/pvtr-selfassess/internal/selfcert"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// Build information, set with -ldflags "-X main.version=...".
var (
	version   = "dev"
	commit    = ""
	buildTime = ""
)

var sources = selfcert.Sources{
	FS: data.Files, CatalogDir: data.CatalogDir,
	GuidancePath: data.GuidancePath, ControlsPath: data.ControlsPath,
}

func main() {
	var last *selfcert.Run
	orchestrator, err := selfcert.NewOrchestrator(version, sources, &last)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(shared.InternalError)
	}
	root := command.NewPluginCommands(selfcert.PluginName, version, commit, buildTime, orchestrator)
	root.AddCommand(evaluateCommand(func() error {
		return orchestrator.Mobilize()
	}, &last, orchestratorLog(orchestrator)))
	if err := root.Execute(); err != nil {
		os.Exit(shared.InternalError)
	}
}

func evaluateCommand(mobilize func() error, last **selfcert.Run, sdkLog logFunc) *cobra.Command {
	var opt selfcert.Options
	var out string
	cmd := &cobra.Command{
		Use:   "evaluate",
		Short: "Evaluate the project and write one Gemara v1.6.0 Evaluation Log",
		RunE: func(cmd *cobra.Command, args []string) error {
			viper.Set("service", selfcert.PluginName)
			viper.Set("write", false)
			viper.Set("output", "gemara")
			viper.Set("policy.catalogs", []string{selfcert.CatalogID})
			viper.Set("policy.applicability", []string{"project"})
			viper.Set("vars", map[string]any{"root": opt.Root, "config": opt.Config, "as-of": opt.AsOf, "policy": opt.Policy})
			if err := mobilize(); err != nil {
				return err
			}
			if *last == nil {
				return fmt.Errorf("the evaluation did not run")
			}
			sdk, err := sdkLog()
			if err != nil {
				return err
			}
			doc, err := selfcert.BuildLog(*last, sdk, version)
			if err != nil {
				return err
			}
			body, err := json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
			path := out
			if !filepath.IsAbs(path) {
				path = filepath.Join(opt.Root, path)
			}
			if err := os.WriteFile(path, append(body, '\n'), 0o644); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), selfcert.Summary((*last).Project, (*last).Evaluation))
			return nil
		},
	}
	cmd.Flags().StringVar(&opt.Root, "root", ".", "project directory")
	cmd.Flags().StringVar(&opt.Config, "config", "selfcert.json", "kit configuration, relative to --root")
	cmd.Flags().StringVar(&opt.AsOf, "as-of", "", "evaluation date YYYY-MM-DD (default: today in the configured timezone)")
	cmd.Flags().StringVar(&opt.Policy, "policy", "", "Gemara Policy, relative to --root (default: <output>/gemara-policy.json)")
	cmd.Flags().StringVar(&out, "out", "output/pvtr-checklist-evaluation.json", "log to write, relative to --root")
	return cmd
}

type logFunc func() (gemara.EvaluationLog, error)

func orchestratorLog(o *pluginkit.EvaluationOrchestrator) logFunc {
	return func() (gemara.EvaluationLog, error) {
		for _, suite := range o.Evaluation_Suites {
			if suite.CatalogId == selfcert.CatalogID {
				return suite.EvaluationLog, nil
			}
		}
		return gemara.EvaluationLog{}, fmt.Errorf("no evaluation suite for %s", selfcert.CatalogID)
	}
}
