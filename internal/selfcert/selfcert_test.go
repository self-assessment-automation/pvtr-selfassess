// SPDX-License-Identifier: Apache-2.0

package selfcert

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/self-assessment-automation/pvtr-selfassess/data"
	"github.com/spf13/viper"
)

var src = Sources{FS: data.Files, CatalogDir: data.CatalogDir,
	GuidancePath: data.GuidancePath, ControlsPath: data.ControlsPath}

// fixture is a project with all 69 items mapped and every answer pending.
type fixture struct {
	t       *testing.T
	root    string
	reviews []map[string]any
	checks  map[string][]string // item -> technical checks in the policy
	results []map[string]any
	maxAge  string
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, root: t.TempDir(), checks: map[string][]string{}, maxAge: "365"}
	f.write("selfcert.json", map[string]any{
		"target": map[string]any{"id": "fixture", "name": "fixture"}, "timezone": "Asia/Tokyo",
		"mapping": "compliance/checklist.json", "reviews": "compliance/records/assessments.json",
		"records": map[string]any{"participants": "compliance/records/participants.json",
			"conformance": "compliance/records/conformance.json"},
		"output": "output",
	})
	var mapping []map[string]any
	for _, id := range ids() {
		mapping = append(mapping, map[string]any{"id": id, "candidateEvidence": []string{"POLICY.md"}})
	}
	f.write("compliance/checklist.json", mapping)
	f.write("compliance/records/conformance.json", map[string]any{"reviews": []any{}, "affirmations": []any{}})
	f.text("POLICY.md", "policy v1\n")
	return f
}

func ids() []string {
	var out []string
	for _, s := range []struct {
		std string
		n   int
	}{{"5230", 34}, {"18974", 35}} {
		for i := 1; i <= s.n; i++ {
			out = append(out, "OC-"+s.std+"-"+two(i))
		}
	}
	return out
}

func two(i int) string { return string(rune('0'+i/10)) + string(rune('0'+i%10)) }

func (f *fixture) write(rel string, v any) {
	body, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		f.t.Fatal(err)
	}
	f.text(rel, string(body))
}

func (f *fixture) text(rel, s string) {
	path := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) digest(rel string) string {
	data, err := os.ReadFile(filepath.Join(f.root, rel))
	if err != nil {
		f.t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// review records a yes from an authorized reviewer citing POLICY.md as it is now.
func (f *fixture) review(id, result, day string) {
	f.reviews = append(f.reviews, map[string]any{
		"control": map[string]any{"reference-id": CatalogID, "entry-id": id},
		"assessment-logs": []any{map[string]any{
			"result": result, "message": "Reviewed", "start": day + "T00:00:00+09:00",
			"evidence": []any{map[string]any{"source": map[string]any{
				"coordinate": "POLICY.md", "digest": "sha256:" + f.digest("POLICY.md")}}},
		}},
	})
}

func (f *fixture) load(asOf string) *Project {
	var plans []any
	for _, id := range ids() {
		methods := []any{map[string]any{"id": ReviewMethod}}
		for _, c := range f.checks[id] {
			methods = append(methods, map[string]any{"id": CheckMethodPrefix + c})
		}
		plans = append(plans, map[string]any{"id": "AP-" + id, "requirement-id": id + "-01",
			"evaluation-methods": methods,
			"parameters":         []any{map[string]any{"id": MaxAgeParameter, "accepted-values": []string{f.maxAge}}}})
	}
	f.write("output/gemara-policy.json", map[string]any{
		"metadata":  map[string]any{"id": "FIXTURE-POLICY"},
		"contacts":  map[string]any{"responsible": []any{map[string]any{"name": "maintainer"}}},
		"adherence": map[string]any{"assessment-plans": plans},
	})
	if len(f.reviews) > 0 {
		f.write("output/gemara-reviews-maintainer.json", map[string]any{
			"metadata":    map[string]any{"type": "EvaluationLog", "author": map[string]any{"id": "maintainer", "type": "Human"}},
			"evaluations": f.reviews,
		})
	}
	_ = os.Remove(filepath.Join(f.root, "output/gemara-technical-evaluation.json"))
	if len(f.results) > 0 {
		var evals []any
		for _, r := range f.results {
			result := map[int]string{0: Passed, 127: Unknown}[r["exit"].(int)]
			if result == "" {
				result = Failed
			}
			evals = append(evals, map[string]any{"result": result, "message": "exit",
				"control": map[string]any{"reference-id": TechnicalID, "entry-id": "CHECK-" + strings.ToUpper(r["id"].(string))}})
		}
		f.write("output/gemara-technical-evaluation.json", map[string]any{
			"metadata": map[string]any{"id": TechnicalID + "-EVAL", "type": "EvaluationLog"}, "evaluations": evals})
	}
	p, err := Load(data.Files, data.GuidancePath, data.ControlsPath, Options{Root: f.root, AsOf: asOf})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func result(ev Evaluation, id string) string {
	r, _, _ := Aggregate(ev[id])
	return r
}

func TestPendingProjectNeedsReview(t *testing.T) {
	p := newFixture(t).load("2026-12-03")
	ev := p.Evaluate()
	for _, item := range p.Items {
		if r := result(ev, item.ID); r != NeedsReview {
			t.Fatalf("%s = %s, want Needs Review", item.ID, r)
		}
	}
	if s := Summary(p, ev); s != `{"18974":{"Failed":0,"Needs Review":35,"Passed":0,"Unknown":0},"5230":{"Failed":0,"Needs Review":34,"Passed":0,"Unknown":0}}` {
		t.Errorf("summary %s", s)
	}
}

func TestReviewPassesUntilEvidenceChanges(t *testing.T) {
	f := newFixture(t)
	f.review("OC-5230-01", "Passed", "2026-12-01")
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != Passed {
		t.Fatalf("result %s, want Passed", r)
	}
	f.text("POLICY.md", "policy v2\n")
	ev := f.load("2026-12-03").Evaluate()
	if r := result(ev, "OC-5230-01"); r != NeedsReview {
		t.Fatalf("after edit %s, want Needs Review", r)
	}
	if _, _, o := Aggregate(ev["OC-5230-01"]); o.Message == "" {
		t.Error("deciding message is empty")
	}
}

func TestPolicyParameterDecidesFreshness(t *testing.T) {
	f := newFixture(t)
	f.review("OC-5230-01", "Passed", "2026-11-01")
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != Passed {
		t.Fatalf("365 days: %s", r)
	}
	f.maxAge = "30"
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != NeedsReview {
		t.Fatalf("30 days: %s, want Needs Review", r)
	}
}

func TestPolicyMethodsSelectTechnicalChecks(t *testing.T) {
	f := newFixture(t)
	f.review("OC-5230-01", "Passed", "2026-12-01")
	f.checks["OC-5230-01"] = []string{"REUSE"}
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != Unknown {
		t.Fatalf("no result: %s, want Unknown", r)
	}
	f.results = []map[string]any{{"id": "reuse", "exit": 1}}
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != Failed {
		t.Fatalf("failed check: %s, want Failed", r)
	}
	f.results = []map[string]any{{"id": "reuse", "exit": 0}}
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != Passed {
		t.Fatalf("passed check: %s, want Passed", r)
	}
}

func TestNoAnswerFailsAndUnauthorizedNeedsReview(t *testing.T) {
	f := newFixture(t)
	f.review("OC-5230-02", "Failed", "2026-12-01")
	ev := f.load("2026-12-03").Evaluate()
	if r := result(ev, "OC-5230-02"); r != Failed {
		t.Fatalf("no answer: %s", r)
	}
	p := f.load("2026-12-03")
	p.Reviewers = map[string]bool{}
	p.Reviews["OC-5230-02"] = Review{Answer: "yes", Reviewer: "maintainer", ReviewedAt: "2026-12-01",
		Rationale: "x", Evidence: []Evidence{{"POLICY.md", f.digest("POLICY.md")}}}
	if r := result(p.Evaluate(), "OC-5230-02"); r != NeedsReview {
		t.Fatalf("unauthorized: %s", r)
	}
}

func TestProjectCheckIssuesAreUnknown(t *testing.T) {
	f := newFixture(t)
	f.review("OC-18974-17", "Passed", "2026-12-01")
	f.write("output/gemara-project-checks.json", map[string]any{
		"metadata": map[string]any{"id": CatalogID + "-PROJECT-CHECKS", "type": "EvaluationLog"},
		"evaluations": []any{map[string]any{"result": Unknown, "message": "no scan",
			"control": map[string]any{"reference-id": CatalogID, "entry-id": "OC-18974-17"}}}})
	if r := result(f.load("2026-12-03").Evaluate(), "OC-18974-17"); r != Unknown {
		t.Fatalf("result %s, want Unknown", r)
	}
}

func TestConditionsComeFromProjectChecks(t *testing.T) {
	f := newFixture(t)
	f.write("compliance/checklist.json", func() []map[string]any {
		var m []map[string]any
		for _, id := range ids() {
			e := map[string]any{"id": id, "candidateEvidence": []string{"POLICY.md"}}
			if id == "OC-5230-01" {
				e["conditionalEvidence"] = map[string]any{"binaryDistributed": []string{"BINARY.md"}}
			}
			m = append(m, e)
		}
		return m
	}())
	f.review("OC-5230-01", "Passed", "2026-12-01")
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != Passed {
		t.Fatalf("without the condition: %s", r)
	}
	f.write("output/gemara-project-checks.json", map[string]any{
		"metadata": map[string]any{"id": CatalogID + "-PROJECT-CHECKS", "type": "EvaluationLog"},
		"evaluations": []any{map[string]any{"result": NotRun, "message": "conditions",
			"control":         map[string]any{"reference-id": CatalogID, "entry-id": "OC-5230-02"},
			"assessment-logs": []any{map[string]any{"evidence": []any{map[string]any{"id": "condition-binaryDistributed", "type": "Condition", "payload": true}}}}}}})
	if r := result(f.load("2026-12-03").Evaluate(), "OC-5230-01"); r != NeedsReview {
		t.Fatalf("with the condition the binary review is required: %s", r)
	}
}

func TestCompletenessNeedsTheOtherItems(t *testing.T) {
	f := newFixture(t)
	f.review("OC-5230-33", "Passed", "2026-12-01")
	ev := f.load("2026-12-03").Evaluate()
	if r := result(ev, "OC-5230-33"); r != NeedsReview {
		t.Fatalf("result %s, want Needs Review", r)
	}
	if ev["OC-5230-33"]["standard-complete"].Result != NeedsReview {
		t.Error("standard-complete did not decide")
	}
}

func TestCheckDates(t *testing.T) {
	asOf := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	rec := func(std, day string) []any {
		return []any{map[string]any{"standard": std, "status": "completed", "reviewedAt": day}}
	}
	for _, c := range []struct {
		records any
		asOf    time.Time
		want    string
	}{
		{rec("5230", "2026-12-02"), asOf, "PASS"},
		{rec("5230", "2025-06-02"), asOf, "PASS"},
		{rec("5230", "2025-06-01"), asOf, "FAIL"},
		{rec("5230", "2025-08-31"), time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC), "PASS"},
		{rec("5230", "2025-08-31"), time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), "FAIL"},
		{rec("5230", "2026-12-03"), asOf, "UNKNOWN"},
		{rec("5230", "20261201"), asOf, "UNKNOWN"},
		{rec("18974", "2026-12-01"), asOf, "UNKNOWN"},
		{[]any{map[string]any{"standard": 5230.0, "status": "completed", "reviewedAt": "2026-12-01"}}, asOf, "PASS"},
		{nil, asOf, "UNKNOWN"},
		{[]any{nil}, asOf, "UNKNOWN"},
	} {
		if got, msg := CheckDates("5230", c.records, c.asOf); got != c.want {
			t.Errorf("%v at %s: %s (%s), want %s", c.records, c.asOf.Format(time.DateOnly), got, msg, c.want)
		}
	}
}

func TestOrchestratorMatchesTheRules(t *testing.T) {
	f := newFixture(t)
	f.review("OC-5230-01", "Passed", "2026-12-01")
	f.review("OC-5230-02", "Failed", "2026-12-01")
	f.checks["OC-5230-03"] = []string{"build"}
	f.results = []map[string]any{{"id": "build", "exit": 0}}
	f.load("2026-12-03")

	var last *Run
	o, err := NewOrchestrator("test", src, &last)
	if err != nil {
		t.Fatal(err)
	}
	viper.Reset()
	viper.Set("service", PluginName)
	viper.Set("write", false)
	viper.Set("output", "gemara")
	viper.Set("loglevel", "error")
	viper.Set("policy.catalogs", []string{CatalogID})
	viper.Set("policy.applicability", []string{"project"})
	viper.Set("vars", map[string]any{"root": f.root, "as-of": "2026-12-03"})
	if err := o.Mobilize(); err != nil {
		t.Fatalf("Mobilize: %v", err)
	}
	if last == nil || len(o.Evaluation_Suites) != 1 {
		t.Fatalf("suites %d, payload %v", len(o.Evaluation_Suites), last)
	}
	doc, err := BuildLog(last, o.Evaluation_Suites[0].EvaluationLog, "test")
	if err != nil {
		t.Fatal(err)
	}
	if doc["metadata"].(map[string]any)["gemara-version"] != GemaraVersion || doc["result"] != Failed {
		t.Errorf("metadata %v result %v", doc["metadata"], doc["result"])
	}
	got := map[string]string{}
	for _, e := range doc["evaluations"].([]any) {
		entry := e.(map[string]any)
		got[entry["control"].(map[string]any)["entry-id"].(string)] = entry["result"].(string)
		a := entry["assessment-logs"].([]any)[0].(map[string]any)
		if steps := a["steps"].([]string); len(steps) == 0 || a["message"] == "" {
			t.Errorf("%v: steps %v message %q", entry["control"], steps, a["message"])
		}
	}
	evidence := map[string][]string{}
	for _, e := range doc["evaluations"].([]any) {
		entry := e.(map[string]any)
		a := entry["assessment-logs"].([]any)[0].(map[string]any)
		evs, _ := a["evidence"].([]map[string]any)
		for _, ev := range evs {
			src := ev["source"].(map[string]any)
			id := entry["control"].(map[string]any)["entry-id"].(string)
			evidence[id] = append(evidence[id], src["reference-id"].(string)+"/"+src["entry-id"].(string))
		}
	}
	wantEvidence := map[string][]string{
		"OC-5230-01": {"FIXTURE-REVIEWS-MAINTAINER/OC-5230-01"},
		"OC-5230-02": {"FIXTURE-REVIEWS-MAINTAINER/OC-5230-02"},
		"OC-5230-03": {TechnicalID + "-EVAL/CHECK-BUILD"},
	}
	for id, w := range wantEvidence {
		if strings.Join(evidence[id], ",") != strings.Join(w, ",") {
			t.Errorf("%s evidence %v, want %v", id, evidence[id], w)
		}
	}
	if len(evidence) != len(wantEvidence) {
		t.Errorf("evidence for %d items, want %d: %v", len(evidence), len(wantEvidence), evidence)
	}
	refs := map[string]bool{}
	for _, r := range doc["metadata"].(map[string]any)["mapping-references"].([]any) {
		refs[r.(map[string]any)["id"].(string)] = true
	}
	if !refs["FIXTURE-REVIEWS-MAINTAINER"] || !refs[TechnicalID+"-EVAL"] {
		t.Errorf("mapping references %v", refs)
	}
	want := map[string]string{"OC-5230-01": Passed, "OC-5230-02": Failed, "OC-5230-03": NeedsReview}
	for id, r := range want {
		if got[id] != r {
			t.Errorf("%s = %s, want %s", id, got[id], r)
		}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("SELFCERT_OUT"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "fixture-evaluation.json"), body, 0o644)
	}
}

func TestEmbeddedCatalogsArePinned(t *testing.T) {
	for path, want := range map[string]string{
		data.ControlsPath: "361c2573e0448ad7974740dc273fa8cef623517f97c30dadfe817eb45af83e59",
		data.GuidancePath: "3e29c67a6604126edfd55752938d94cba3f099d1a41279172cf085cbe1c045f3",
	} {
		body, err := data.Files.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s: sha256 %s, want %s", path, got, want)
		}
	}
}
