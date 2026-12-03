// SPDX-License-Identifier: Apache-2.0

// Package selfcert evaluates a project's OpenChain self-certification
// evidence from Gemara documents: the checklist catalogs (L1, L2), the
// project's Policy (L3) and the Evaluation Logs (L5) of its maintainer
// reviews. What these documents cannot state is read from local
// supplements: the evidence mapping, the kit configuration, the technical
// results and the outcomes of project-specific checks.
package selfcert

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Gemara identifiers shared with the selfcert kit.
const (
	CatalogID         = "OPENCHAIN-SELFCERT"
	TechnicalID       = "SELFCERT-TECHNICAL-CHECKS"
	GuidanceID        = "OPENCHAIN-SELFCERT-GUIDANCE"
	ReviewMethod      = "EV-REVIEW"
	CheckMethodPrefix = "EV-CHECK-"
	MaxAgeParameter   = "max-review-age-days"
)

// Completeness names the affirmation item of each standard.
var Completeness = map[string]string{"5230": "OC-5230-33", "18974": "OC-18974-34"}

// Config is the kit configuration (selfcert.json), a local supplement.
type Config struct {
	Target struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"target"`
	Timezone string `json:"timezone"`
	Mapping  string `json:"mapping"`
	Reviews  string `json:"reviews"`
	Records  struct {
		Participants string   `json:"participants"`
		Conformance  string   `json:"conformance"`
		Operational  []string `json:"operational"`
	} `json:"records"`
	Output string `json:"output"`
}

// MappingEntry is one item of the evidence mapping, a local supplement.
type MappingEntry struct {
	ID                  string              `json:"id"`
	CandidateEvidence   []string            `json:"candidateEvidence"`
	ConditionalEvidence map[string][]string `json:"conditionalEvidence"`
	RecordRequirements  map[string][]string `json:"recordRequirements"`
}

// Item is one checklist question with what the project requires for it.
type Item struct {
	ID          string
	Standard    string
	Summary     string
	Instruction string
	Requirement string
	Plan        string
	Checks      []string
	Mapping     MappingEntry
}

// Evidence is a file a maintainer reviewed, with its SHA-256 as recorded.
type Evidence struct {
	Path   string
	SHA256 string
}

// Review is a maintainer answer read from a review Evaluation Log.
type Review struct {
	Answer     string // yes or no; items without a review are pending
	Reviewer   string
	ReviewedAt string // YYYY-MM-DD in the timezone of the recorded start
	Rationale  string
	Evidence   []Evidence
	Log        string // identifier of the review Evaluation Log the answer was read from
}

// ProjectChecks are the outcomes of project-specific checks, read from the
// kit's gemara-project-checks.json Evaluation Log. They apply to yes answers.
type ProjectChecks struct {
	Conditions map[string]bool
	Items      map[string]Outcome
}

// Project is everything the evaluation reads.
type Project struct {
	Root       string
	ConfigPath string
	PolicyID   string
	Config     Config
	Items      []Item
	Reviewers  map[string]bool
	MaxAgeDays int
	Reviews    map[string]Review
	Technical  map[string]int
	Checks     ProjectChecks
	Today      time.Time
	read       func(string) (any, error)
}

// Read decodes a JSON file relative to the project root.
func (p *Project) Read(rel string) (any, error) { return p.read(rel) }

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

type guidance struct {
	Guidelines []struct {
		ID    string `json:"id"`
		Group string `json:"group"`
	} `json:"guidelines"`
}

type controls struct {
	Controls []struct {
		ID                     string `json:"id"`
		Title                  string `json:"title"`
		AssessmentRequirements []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"assessment-requirements"`
		Guidelines []struct {
			ReferenceID string `json:"reference-id"`
			Entries     []struct {
				ReferenceID string `json:"reference-id"`
			} `json:"entries"`
		} `json:"guidelines"`
	} `json:"controls"`
}

// Policy holds the parts of a Gemara Policy (L3) the evaluation uses.
type Policy struct {
	Metadata struct {
		ID string `json:"id"`
	} `json:"metadata"`
	Contacts struct {
		Responsible []struct {
			Name string `json:"name"`
		} `json:"responsible"`
	} `json:"contacts"`
	Adherence struct {
		AssessmentPlans []struct {
			ID                string `json:"id"`
			RequirementID     string `json:"requirement-id"`
			EvaluationMethods []struct {
				ID string `json:"id"`
			} `json:"evaluation-methods"`
			Parameters []struct {
				ID             string   `json:"id"`
				AcceptedValues []string `json:"accepted-values"`
			} `json:"parameters"`
		} `json:"assessment-plans"`
	} `json:"adherence"`
}

type reviewLog struct {
	Metadata struct {
		ID     string `json:"id"`
		Type   string `json:"type"`
		Author struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"author"`
	} `json:"metadata"`
	Evaluations []struct {
		Control struct {
			ReferenceID string `json:"reference-id"`
			EntryID     string `json:"entry-id"`
		} `json:"control"`
		AssessmentLogs []struct {
			Result   string `json:"result"`
			Message  string `json:"message"`
			Start    string `json:"start"`
			Evidence []struct {
				Source struct {
					Coordinate string `json:"coordinate"`
					Digest     string `json:"digest"`
				} `json:"source"`
			} `json:"evidence"`
		} `json:"assessment-logs"`
	} `json:"evaluations"`
}

// Options select the project and the evaluation date.
type Options struct {
	Root   string // project directory
	Config string // kit configuration, relative to Root
	AsOf   string // YYYY-MM-DD; empty for today in the configured timezone
	Policy string // Gemara Policy, relative to Root; empty for <output>/gemara-policy.json
}

// Load reads the catalogs from catalogFS and the project's documents from disk.
func Load(catalogFS fs.FS, guidancePath, controlsPath string, opt Options) (*Project, error) {
	root, err := filepath.Abs(opt.Root)
	if err != nil {
		return nil, err
	}
	if opt.Config == "" {
		opt.Config = "selfcert.json"
	}
	p := &Project{Root: root, ConfigPath: opt.Config, Reviews: map[string]Review{}, Technical: map[string]int{}}
	p.read = func(rel string) (any, error) {
		var v any
		return v, readJSON(filepath.Join(root, filepath.FromSlash(rel)), &v)
	}
	if err := readJSON(filepath.Join(root, opt.Config), &p.Config); err != nil {
		return nil, fmt.Errorf("kit configuration: %w", err)
	}
	if p.Config.Output == "" {
		p.Config.Output = "output"
	}
	if p.Today, err = evaluationDate(opt.AsOf, p.Config.Timezone); err != nil {
		return nil, err
	}

	standards, err := readStandards(catalogFS, guidancePath)
	if err != nil {
		return nil, err
	}
	var catalog controls
	data, err := fs.ReadFile(catalogFS, controlsPath)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("control catalog: %w", err)
	}

	policyPath := opt.Policy
	if policyPath == "" {
		policyPath = filepath.ToSlash(filepath.Join(p.Config.Output, "gemara-policy.json"))
	}
	var policy Policy
	if err := readJSON(filepath.Join(root, filepath.FromSlash(policyPath)), &policy); err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	p.PolicyID = policy.Metadata.ID
	p.Reviewers = map[string]bool{}
	for _, c := range policy.Contacts.Responsible {
		p.Reviewers[c.Name] = true
	}
	plans := map[string]int{}
	for i, plan := range policy.Adherence.AssessmentPlans {
		plans[plan.RequirementID] = i
	}

	var mapping []MappingEntry
	if err := readJSON(filepath.Join(root, filepath.FromSlash(p.Config.Mapping)), &mapping); err != nil {
		return nil, fmt.Errorf("evidence mapping: %w", err)
	}
	entries := map[string]MappingEntry{}
	for _, m := range mapping {
		entries[m.ID] = m
	}

	ages := map[string]bool{}
	for _, c := range catalog.Controls {
		if len(c.AssessmentRequirements) != 1 || len(c.Guidelines) != 1 || len(c.Guidelines[0].Entries) != 1 {
			return nil, fmt.Errorf("control %s: expected one requirement and one guideline", c.ID)
		}
		standard := standards[c.Guidelines[0].Entries[0].ReferenceID]
		if c.Guidelines[0].ReferenceID != GuidanceID || standard == "" {
			return nil, fmt.Errorf("control %s: no guideline in %s", c.ID, GuidanceID)
		}
		req := c.AssessmentRequirements[0]
		i, ok := plans[req.ID]
		if !ok {
			return nil, fmt.Errorf("policy has no assessment plan for %s", req.ID)
		}
		plan := policy.Adherence.AssessmentPlans[i]
		item := Item{ID: c.ID, Standard: standard, Summary: c.Title, Instruction: req.Text,
			Requirement: req.ID, Plan: plan.ID, Mapping: entries[c.ID]}
		if item.Mapping.ID == "" {
			return nil, fmt.Errorf("evidence mapping has no entry for %s", c.ID)
		}
		review := false
		for _, m := range plan.EvaluationMethods {
			switch {
			case m.ID == ReviewMethod:
				review = true
			case strings.HasPrefix(m.ID, CheckMethodPrefix):
				item.Checks = append(item.Checks, strings.ToLower(strings.TrimPrefix(m.ID, CheckMethodPrefix)))
			}
		}
		if !review {
			return nil, fmt.Errorf("plan %s has no %s method", plan.ID, ReviewMethod)
		}
		for _, param := range plan.Parameters {
			if param.ID == MaxAgeParameter && len(param.AcceptedValues) == 1 {
				ages[param.AcceptedValues[0]] = true
			}
		}
		p.Items = append(p.Items, item)
	}
	if len(p.Items) != 69 || len(entries) != 69 {
		return nil, fmt.Errorf("expected 69 items and mapping entries, got %d and %d", len(p.Items), len(entries))
	}
	if len(ages) != 1 {
		return nil, fmt.Errorf("policy plans must state one %s value, got %d", MaxAgeParameter, len(ages))
	}
	for age := range ages {
		if _, err := fmt.Sscanf(age, "%d", &p.MaxAgeDays); err != nil || p.MaxAgeDays < 0 {
			return nil, fmt.Errorf("invalid %s %q", MaxAgeParameter, age)
		}
	}

	if err := p.loadReviews(); err != nil {
		return nil, err
	}
	out := filepath.Join(root, filepath.FromSlash(p.Config.Output))
	if err := p.loadTechnical(filepath.Join(out, "gemara-technical-evaluation.json")); err != nil {
		return nil, err
	}
	if err := p.loadProjectChecks(filepath.Join(out, "gemara-project-checks.json")); err != nil {
		return nil, err
	}
	return p, nil
}

func evaluationDate(asOf, timezone string) (time.Time, error) {
	if asOf != "" {
		t, err := time.Parse(time.DateOnly, asOf)
		if err != nil {
			return t, fmt.Errorf("as-of: %w", err)
		}
		return t, nil
	}
	loc := time.UTC
	if timezone != "" {
		l, err := time.LoadLocation(timezone)
		if err != nil {
			return time.Time{}, fmt.Errorf("timezone: %w", err)
		}
		loc = l
	}
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), nil
}

func readStandards(catalogFS fs.FS, path string) (map[string]string, error) {
	data, err := fs.ReadFile(catalogFS, path)
	if err != nil {
		return nil, err
	}
	var g guidance
	if err := json.Unmarshal(data, &g); err != nil {
		return nil, fmt.Errorf("guidance catalog: %w", err)
	}
	out := map[string]string{}
	for _, gl := range g.Guidelines {
		out[gl.ID] = strings.TrimPrefix(gl.Group, "iso-")
	}
	return out, nil
}

// loadReviews reads every <output>/gemara-reviews-*.json Evaluation Log.
// The log author is the reviewer; an item without an entry is pending.
func (p *Project) loadReviews() error {
	files, err := filepath.Glob(filepath.Join(p.Root, filepath.FromSlash(p.Config.Output), "gemara-reviews-*.json"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, file := range files {
		var log reviewLog
		if err := readJSON(file, &log); err != nil {
			return fmt.Errorf("review log %s: %w", filepath.Base(file), err)
		}
		if log.Metadata.Type != "EvaluationLog" || log.Metadata.Author.Type != "Human" || log.Metadata.Author.ID == "" {
			return fmt.Errorf("review log %s: not an Evaluation Log by a person", filepath.Base(file))
		}
		for _, e := range log.Evaluations {
			id := e.Control.EntryID
			if e.Control.ReferenceID != CatalogID || len(e.AssessmentLogs) != 1 {
				return fmt.Errorf("review log %s: unexpected entry %s", filepath.Base(file), id)
			}
			if _, dup := p.Reviews[id]; dup {
				return fmt.Errorf("more than one review of %s", id)
			}
			a := e.AssessmentLogs[0]
			r := Review{Reviewer: log.Metadata.Author.ID, Rationale: a.Message, Log: log.Metadata.ID}
			if r.Log == "" {
				r.Log = reviewLogID(p.Config.Target.ID, r.Reviewer)
			}
			switch a.Result {
			case "Passed":
				r.Answer = "yes"
			case "Failed":
				r.Answer = "no"
			default:
				return fmt.Errorf("review of %s: result %q is not a recorded answer", id, a.Result)
			}
			if at, err := time.Parse(time.RFC3339, a.Start); err == nil {
				r.ReviewedAt = at.Format(time.DateOnly)
			}
			for _, ev := range a.Evidence {
				r.Evidence = append(r.Evidence, Evidence{
					Path: ev.Source.Coordinate, SHA256: strings.TrimPrefix(ev.Source.Digest, "sha256:")})
			}
			p.Reviews[id] = r
		}
	}
	return nil
}

// checkLog holds the parts of a kit Evaluation Log of checks the plugin uses.
type checkLog struct {
	Metadata struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"metadata"`
	Evaluations []struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Control struct {
			ReferenceID string `json:"reference-id"`
			EntryID     string `json:"entry-id"`
		} `json:"control"`
		AssessmentLogs []struct {
			Evidence []struct {
				ID      string `json:"id"`
				Type    string `json:"type"`
				Payload any    `json:"payload"`
			} `json:"evidence"`
		} `json:"assessment-logs"`
	} `json:"evaluations"`
}

func readCheckLog(path, id string) (*checkLog, error) {
	var log checkLog
	if err := readJSON(path, &log); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if log.Metadata.Type != "EvaluationLog" || log.Metadata.ID != id {
		return nil, fmt.Errorf("%s: not the Evaluation Log %s", filepath.Base(path), id)
	}
	return &log, nil
}

// loadTechnical reads the Evaluation Log of the technical checks. Passed is
// exit 0, Failed a non-zero exit and Unknown a missing result (127).
func (p *Project) loadTechnical(path string) error {
	log, err := readCheckLog(path, TechnicalID+"-EVAL")
	if err != nil || log == nil {
		return err
	}
	for _, e := range log.Evaluations {
		check := strings.ToLower(strings.TrimPrefix(e.Control.EntryID, "CHECK-"))
		if e.Control.ReferenceID != TechnicalID || check == "" {
			return fmt.Errorf("technical log names %s/%s", e.Control.ReferenceID, e.Control.EntryID)
		}
		switch e.Result {
		case Passed:
			p.Technical[check] = 0
		case Failed:
			p.Technical[check] = 1
		default:
			p.Technical[check] = 127
		}
	}
	return nil
}

// loadProjectChecks reads the outcomes of project-specific checks and the
// project conditions recorded as their evidence.
func (p *Project) loadProjectChecks(path string) error {
	p.Checks = ProjectChecks{Conditions: map[string]bool{}, Items: map[string]Outcome{}}
	log, err := readCheckLog(path, CatalogID+"-PROJECT-CHECKS")
	if err != nil || log == nil {
		return err
	}
	for _, e := range log.Evaluations {
		if e.Control.ReferenceID != CatalogID {
			return fmt.Errorf("project checks name %s/%s", e.Control.ReferenceID, e.Control.EntryID)
		}
		for _, a := range e.AssessmentLogs {
			for _, ev := range a.Evidence {
				if ev.Type == "Condition" {
					v, _ := ev.Payload.(bool)
					p.Checks.Conditions[strings.TrimPrefix(ev.ID, "condition-")] = v
				}
			}
		}
		if e.Result != NotRun {
			p.Checks.Items[e.Control.EntryID] = Outcome{e.Result, e.Message}
		}
	}
	return nil
}

// reviewLogID is the identifier the kit gives a reviewer's Evaluation Log.
func reviewLogID(target, login string) string {
	if target == "" {
		target = "project"
	}
	return strings.ToUpper(target) + "-REVIEWS-" + strings.ToUpper(login)
}
