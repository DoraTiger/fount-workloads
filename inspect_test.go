package main

import (
	"encoding/json"
	"math"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFrozenComparison(t *testing.T) {
	dir := t.TempDir()
	makeFile := func(name string, c config, early bool) string {
		t.Helper()
		d, err := generateDocument(c)
		if err != nil {
			t.Fatal(err)
		}
		if early {
			w := d.Workload
			w.Format = formatV3
			w.Config.CI = ciConfig{}
			w.Lifecycle = nil
			w.Stats.Report.CI = nil
			for _, a := range w.Agents {
				for j, s := range a.Services {
					a.Services[j].LegacyLogit = &s.CIs[0].Logit
					a.Services[j].CIs = nil
				}
			}
			for i := range w.Requests {
				w.Requests[i].Origin = ""
			}
			w.Stats.Report.Business = nil
			w.Stats.Report.Origins = nil
			w.Stats.Report.Continuity = nil
			d.Hash, err = digest(d.Workload)
			if err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(dir, name+".json")
		if err := writeJSON(path, false, d); err != nil {
			t.Fatal(err)
		}
		return path
	}
	c := coverageScenario(t, "combined", 100)
	c.CI = ciConfig{Counts: []float64{1, 0, 0}}
	c.Quality.Baseline = 0 // Unit dispersion makes v3 logits identical to latent scores.
	a := makeFile("a", c, false)
	b := makeFile("v3", c, true)
	validate := []string{"validate", "-workload", a, "-against", b}
	cliOutput(t, append(validate, "-same", "workflow,topology,supply,root_schedule")...)
	rejectCommand(t, validate...)
	rejectCommand(t, append(validate, "-same", "workload")...)
	dst := filepath.Join(dir, "report.json")
	cliOutput(t, "analyze", "-workload", b, "-out", dst)
	rejectCommand(t, "analyze", "-workload", b, "-out", b)
	var r report
	if err := json.Unmarshal(fileData(t, dst), &r); err != nil || r.Stats.Report.Business == nil {
		t.Fatal("missing recomputed business report", err)
	}
	c.Quality.Dynamic = 0
	stable := makeFile("stable", c, false)
	validate = []string{"validate", "-workload", a, "-against", stable}
	cliOutput(t, append(validate, "-same", "workflow,topology,supply,root_targets,root_schedule,quality_initial,quality_factors")...)
	rejectCommand(t, validate...)
	rejectCommand(t, append(validate, "-same", "wrong")...)
	rejectCommand(t, "validate", "-workload", a, "-same", "workflow")
	c.Demand.Rate = 0
	zero, err := loadReport(makeFile("zero", c, false))
	if err != nil || zero.Stats.Roots != 0 || zero.Stats.Report.Business.LinkedRate != nil || zero.row(batchItem{})[20] != "" {
		t.Fatal("bad zero denominator", err)
	}
}

func TestVerifyRehashedInputs(t *testing.T) {
	c := scenario(t, "examples/market.yaml")
	path := filepath.Join(t.TempDir(), "w.json")
	for label, edit := range map[string]func(*workload){
		"topology": func(w *workload) { (*w.Config.Topology.Edges)[0] = []int{0, 6} },
		"workflow": func(w *workload) { w.Capabilities[0].Output = "wrong" },
		"quality":  func(w *workload) { w.Agents[1].Services[0].CIs[0].Logit++ },
		"changes": func(w *workload) {
			w.Changes = append(w.Changes, w.Changes[0])
			w.Stats.Changes++
			w.Stats.Report.Proposals++
		},
		"missing business": func(w *workload) { w.Stats.Report.Business = nil },
		"missing origin":   func(w *workload) { w.Requests[0].Origin = "" },
		"business":         func(w *workload) { w.Stats.Report.Business.Linked++ },
		"profile":          func(w *workload) { w.Analysis.Agents[0].Stages[0].Version = 100 },
		"coverage":         func(w *workload) { w.Analysis.Agents[0].Stages[0].Candidates++ },
		"counts":           func(w *workload) { w.Stats.Report.Skipped++ },
		"request":          func(w *workload) { w.Requests[0].Sequence = -1 },
	} {
		t.Run(label, func(t *testing.T) {
			w := market(t, c)
			// Reload independent config slices for each edit.
			w.Config = scenario(t, "examples/market.yaml")
			edit(w)
			sum, err := digest(w)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeJSON(path, true, document{version, sum, w}); err != nil {
				t.Fatal(err)
			}
			rejectCommand(t, "validate", "-workload", path)
			rejectCommand(t, "analyze", "-workload", path)
		})
	}
}

func TestFingerprintClocks(t *testing.T) {
	w := &workload{Agents: make([]agent, 2), Requests: []request{{Agent: 0, At: 1}, {Agent: 1, At: 2}}}
	d := document{Workload: w}
	before, err := d.fingerprints()
	if err != nil {
		t.Fatal(err)
	}
	w.Requests[0].At = 3
	w.Requests[0], w.Requests[1] = w.Requests[1], w.Requests[0]
	after, err := d.fingerprints()
	if err != nil || after["root_targets"] != before["root_targets"] || after["root_schedule"] == before["root_schedule"] || after["replay"] == before["replay"] {
		t.Fatal("clock and target projections mixed", err)
	}
}

func TestExpandedConfig(t *testing.T) {
	c := scenario(t, "examples/market.yaml")
	c.Seed = math.MaxUint64
	c.Topology.Edges = &[][]int{}
	c.Workflow.Templates[0].Output = "42"
	data, err := effectiveYAML(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readConfig(data)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatal("config did not round-trip", err, string(data))
	}
}
