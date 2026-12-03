// SPDX-License-Identifier: Apache-2.0

package selfcert

import (
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/gemaraproj/go-gemara"
	"github.com/privateerproj/privateer-sdk/config"
	"github.com/privateerproj/privateer-sdk/pluginkit"
)

// Plugin identity.
const (
	PluginName = "selfcert"
	PluginURI  = "https://github.com/self-assessment-automation/pvtr-selfassess"
)

// Run is the payload the steps inspect: the project and its rule outcomes.
type Run struct {
	Project    *Project
	Evaluation Evaluation
}

// Sources locate the embedded catalogs.
type Sources struct {
	FS           fs.FS
	CatalogDir   string
	GuidancePath string
	ControlsPath string
}

// OptionsFrom reads the plugin variables root, config, as-of and policy.
func OptionsFrom(c *config.Config) Options {
	opt := Options{Root: c.GetString("root"), Config: c.GetString("config"),
		AsOf: c.GetString("as-of"), Policy: c.GetString("policy")}
	if opt.Root == "" {
		opt.Root = "."
	}
	return opt
}

// Loader returns the SDK loader that reads and evaluates the project. When
// sink is not nil it also receives the payload.
func Loader(src Sources, sink **Run) pluginkit.DataLoader {
	return func(c *config.Config) (any, error) {
		p, err := Load(src.FS, src.GuidancePath, src.ControlsPath, OptionsFrom(c))
		if err != nil {
			return nil, err
		}
		run := &Run{Project: p, Evaluation: p.Evaluate()}
		if sink != nil {
			*sink = run
		}
		return run, nil
	}
}

func step(item, rule string) gemara.AssessmentStep {
	return func(payload interface{}) (gemara.Result, string, gemara.ConfidenceLevel) {
		run, ok := payload.(*Run)
		if !ok || run == nil {
			return gemara.Unknown, "No project data", gemara.Undetermined
		}
		o, ok := run.Evaluation[item][rule]
		if !ok {
			return gemara.NotRun, rule + " does not apply", gemara.High
		}
		return toResult(o.Result), rule + ": " + o.Message, gemara.High
	}
}

func toResult(r string) gemara.Result {
	switch r {
	case Passed:
		return gemara.Passed
	case Failed:
		return gemara.Failed
	case NeedsReview:
		return gemara.NeedsReview
	case Unknown:
		return gemara.Unknown
	}
	return gemara.NotRun
}

// Steps returns the requirement-to-steps table: every rule for every
// requirement of the catalog. Rules that do not apply to an item return Not Run.
func Steps(src Sources) (map[string][]gemara.AssessmentStep, error) {
	data, err := fs.ReadFile(src.FS, src.ControlsPath)
	if err != nil {
		return nil, err
	}
	var catalog controls
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	steps := map[string][]gemara.AssessmentStep{}
	for _, c := range catalog.Controls {
		for _, r := range c.AssessmentRequirements {
			for _, rule := range Rules {
				steps[r.ID] = append(steps[r.ID], step(c.ID, rule))
			}
		}
	}
	if len(steps) != 69 {
		return nil, fmt.Errorf("expected 69 requirements, got %d", len(steps))
	}
	return steps, nil
}

// NewOrchestrator builds the Privateer evaluation orchestrator. sink, if not
// nil, receives the payload of the last run.
func NewOrchestrator(version string, src Sources, sink **Run) (*pluginkit.EvaluationOrchestrator, error) {
	o := &pluginkit.EvaluationOrchestrator{
		PluginName: PluginName, PluginVersion: version, PluginUri: PluginURI,
		Publisher: "self-assessment-automation", License: "Apache-2.0",
	}
	if err := o.AddReferenceCatalogs(src.CatalogDir, src.FS); err != nil {
		return nil, fmt.Errorf("catalogs: %w", err)
	}
	o.AddLoader(Loader(src, sink))
	o.AddTargetBuilder(func(c *config.Config) gemara.Resource {
		return gemara.Resource{Id: "project", Name: "project", Type: gemara.Software}
	})
	steps, err := Steps(src)
	if err != nil {
		return nil, err
	}
	if err := o.AddEvaluationSuite(CatalogID, nil, steps); err != nil {
		return nil, fmt.Errorf("evaluation suite: %w", err)
	}
	return o, nil
}
