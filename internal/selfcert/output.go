// SPDX-License-Identifier: Apache-2.0

package selfcert

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/gemaraproj/go-gemara"
)

// GemaraVersion is the schema version of the catalogs and of the written log.
const GemaraVersion = "1.6.0"

// BuildLog turns the Evaluation Log the Privateer SDK produced into a single
// Gemara v1.6.0 document. It keeps the SDK's results, which must equal the
// rule outcomes, and corrects what the SDK writes differently: the schema
// version, the message (that of the rule that decided the result rather than
// of the last step) and the step names. It adds what the SDK does not
// write: the assessment plan and the evidence each result rests on.
func BuildLog(run *Run, sdk gemara.EvaluationLog, version string) (map[string]any, error) {
	raw, err := json.Marshal(sdk)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	evaluations, _ := doc["evaluations"].([]any)
	if len(evaluations) != len(run.Project.Items) {
		return nil, fmt.Errorf("SDK log has %d evaluations, want %d", len(evaluations), len(run.Project.Items))
	}
	results := []string{}
	references := map[string]bool{}
	for _, e := range evaluations {
		entry := e.(map[string]any)
		id, _ := entry["control"].(map[string]any)["entry-id"].(string)
		outcomes, ok := run.Evaluation[id]
		if !ok {
			return nil, fmt.Errorf("SDK log names an unknown control %q", id)
		}
		result, ran, decided := Aggregate(outcomes)
		if got, _ := entry["result"].(string); got != result {
			return nil, fmt.Errorf("%s: SDK result %q differs from the rules' %q", id, got, result)
		}
		results = append(results, result)
		message := decided.Message
		entry["message"] = message
		logs, _ := entry["assessment-logs"].([]any)
		if len(logs) != 1 {
			return nil, fmt.Errorf("%s: expected one assessment log", id)
		}
		a := logs[0].(map[string]any)
		a["message"] = message
		a["steps"] = ran
		a["steps-executed"] = len(ran)
		if plan := planOf(run.Project, id); plan != "" {
			a["plan"] = map[string]any{"reference-id": run.policyID(), "entry-id": plan}
		}
		stamp, _ := a["end"].(string)
		if evidence := evidenceOf(run.Project, id, ran, stamp); len(evidence) > 0 {
			a["evidence"] = evidence
			for _, e := range evidence {
				references[e["source"].(map[string]any)["reference-id"].(string)] = true
			}
		}
	}
	meta, _ := doc["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		doc["metadata"] = meta
	}
	meta["id"] = CatalogID + "-PVTR-EVAL"
	meta["type"] = "EvaluationLog"
	meta["gemara-version"] = GemaraVersion
	meta["description"] = "All 69 checklist assessments evaluated by the selfcert Privateer plugin " + version +
		" from the Policy and the review logs"
	mapping := []any{
		map[string]any{"id": CatalogID, "title": "OpenChain self-certification checklist controls", "version": GemaraVersion},
		map[string]any{"id": run.policyID(), "title": "Self-certification policy", "version": GemaraVersion,
			"description": "Gemara Policy in gemara-policy.json"},
	}
	ids := make([]string, 0, len(references))
	for ref := range references {
		ids = append(ids, ref)
	}
	sort.Strings(ids)
	for _, ref := range ids {
		mapping = append(mapping, map[string]any{"id": ref, "title": "Evaluation Log " + ref, "version": GemaraVersion})
	}
	meta["mapping-references"] = mapping
	cfg := run.Project.Config
	if cfg.Target.ID != "" {
		doc["target"] = map[string]any{"id": cfg.Target.ID, "name": cfg.Target.Name, "type": "Software"}
	}
	doc["result"] = worst(results)
	return doc, nil
}

func worst(results []string) string {
	out := Passed
	for _, r := range results {
		if severity(r) > severity(out) {
			out = r
		}
	}
	return out
}

// evidenceOf returns the Gemara evidence entries that point to the records
// an item's result rests on, as the kit's evaluator writes them: the entry
// of the review log the answer was read from, the result of each technical
// check in the item's plan, and the project-check entry when that rule ran.
func evidenceOf(p *Project, id string, ran []string, stamp string) []map[string]any {
	var item *Item
	for i := range p.Items {
		if p.Items[i].ID == id {
			item = &p.Items[i]
		}
	}
	if item == nil {
		return nil
	}
	entry := func(suffix, description, ref, entryID string) map[string]any {
		return map[string]any{"id": id + suffix, "type": "EvaluationLog", "collected-at": stamp,
			"description": description, "source": map[string]any{"reference-id": ref, "entry-id": entryID}}
	}
	var out []map[string]any
	if r, ok := p.Reviews[id]; ok && r.Reviewer != "" {
		out = append(out, entry("-review", "Maintainer review", r.Log, id))
	}
	for _, c := range item.Checks {
		out = append(out, entry("-check-"+c, "Technical check "+c, TechnicalID+"-EVAL", "CHECK-"+strings.ToUpper(c)))
	}
	for _, step := range ran {
		if step == "project-checks" {
			out = append(out, entry("-project-checks", "Project-specific checks", CatalogID+"-PROJECT-CHECKS", id))
		}
	}
	return out
}

func planOf(p *Project, id string) string {
	for _, item := range p.Items {
		if item.ID == id {
			return item.Plan
		}
	}
	return ""
}

func (r *Run) policyID() string {
	if r.Project.PolicyID != "" {
		return r.Project.PolicyID
	}
	return "POLICY"
}

// Summary returns the result counts per standard as one JSON line, in the
// form the kit's Python evaluator prints.
func Summary(p *Project, ev Evaluation) string {
	counts := map[string]map[string]int{}
	for _, s := range []string{"5230", "18974"} {
		counts[s] = map[string]int{Failed: 0, Unknown: 0, NeedsReview: 0, Passed: 0}
	}
	for _, item := range p.Items {
		r, _, _ := Aggregate(ev[item.ID])
		counts[item.Standard][r]++
	}
	body, _ := json.Marshal(counts)
	return string(body)
}
