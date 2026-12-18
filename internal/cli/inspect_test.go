package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/analysis"
	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/export"
	"github.com/DoraTiger/fount-workloads/internal/workload"
)

func scenario(t *testing.T, path string) config.Config {
	t.Helper()
	c, err := config.Read(fileData(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFrozenComparison(t *testing.T) {
	dir := t.TempDir()
	makeFile := func(name string, c config.Config, early bool) string {
		t.Helper()
		d, err := workload.Generate(c)
		if err != nil {
			t.Fatal(err)
		}
		if early {
			w := d.Workload
			w.Format = workload.FormatV3
			w.Config.CI = config.CI{}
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
			d.Hash, err = workload.Digest(d.Workload)
			if err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(dir, name+".json")
		if err := export.WriteJSON(path, false, d); err != nil {
			t.Fatal(err)
		}
		return path
	}
	c, err := config.Read([]byte("version: 1\nagents: 100\nscale: {mode: combined}\n"))
	if err != nil {
		t.Fatal(err)
	}
	c.Demand.Professional = 0
	c.CI = config.CI{Counts: []float64{1, 0, 0}}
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
	var r analysis.Report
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
	zero, err := analysis.Load(makeFile("zero", c, false))
	if err != nil || zero.Stats.Roots != 0 || zero.Stats.Report.Business.LinkedRate != nil || zero.Row("", 0, "")[20] != "" {
		t.Fatal("bad zero denominator", err)
	}
}

func TestVerifyRehashedInputs(t *testing.T) {
	c := scenario(t, "../../examples/market.yaml")
	path := filepath.Join(t.TempDir(), "w.json")
	for label, edit := range map[string]func(*workload.Workload){
		"topology": func(w *workload.Workload) { (*w.Config.Topology.Edges)[0] = []int{0, 6} },
		"workflow": func(w *workload.Workload) { w.Capabilities[0].Output = "wrong" },
		"quality":  func(w *workload.Workload) { w.Agents[1].Services[0].CIs[0].Logit++ },
		"changes": func(w *workload.Workload) {
			w.Changes = append(w.Changes, w.Changes[0])
			w.Stats.Changes++
			w.Stats.Report.Proposals++
		},
		"missing business": func(w *workload.Workload) { w.Stats.Report.Business = nil },
		"missing origin":   func(w *workload.Workload) { w.Requests[0].Origin = "" },
		"business":         func(w *workload.Workload) { w.Stats.Report.Business.Linked++ },
		"profile":          func(w *workload.Workload) { w.Analysis.Agents[0].Stages[0].Version = 100 },
		"coverage":         func(w *workload.Workload) { w.Analysis.Agents[0].Stages[0].Candidates++ },
		"counts":           func(w *workload.Workload) { w.Stats.Report.Skipped++ },
		"request":          func(w *workload.Workload) { w.Requests[0].Sequence = -1 },
	} {
		t.Run(label, func(t *testing.T) {
			d, err := workload.Generate(c)
			if err != nil {
				t.Fatal(err)
			}
			w := d.Workload
			// Reload independent config slices for each edit.
			w.Config = scenario(t, "../../examples/market.yaml")
			edit(w)
			sum, err := workload.Digest(w)
			if err != nil {
				t.Fatal(err)
			}
			if err := export.WriteJSON(path, true, workload.Document{Generator: workload.Version, Hash: sum, Workload: w}); err != nil {
				t.Fatal(err)
			}
			rejectCommand(t, "validate", "-workload", path)
			rejectCommand(t, "analyze", "-workload", path)
		})
	}
}

func TestOriginCapacityAndExport(t *testing.T) {
	c := scenario(t, "../../examples/market.yaml")
	c.Demand.Professional = 1
	d, err := workload.Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	w := d.Workload
	rep, err := analysis.Analyze(d)
	if err != nil || len(rep.Warnings) != 1 {
		t.Fatal(err, rep.Warnings)
	}
	o := rep.Stats.Report.Origins
	if o.Professional != o.Eligible || o.Any == 0 || o.Professional == 0 {
		t.Fatal(o)
	}
	dir := filepath.Join(t.TempDir(), "deploy")
	if err := export.Deploy(d, dir); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := export.Events(d, &b, true); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b.Bytes()))
	var pro, any int
	for j, r := range w.Requests {
		var row struct {
			Kind string
			workload.Request
		}
		if err := dec.Decode(&row); err != nil || row.Kind != "request" || row.Request != r {
			t.Fatal(err, row)
		}
		if r.Agent == 0 {
			if r.Origin != "any" {
				t.Fatal("pure requester started service")
			}
			any++
		}
		if r.Origin == "professional" {
			pro = j
		}
		path := filepath.Join(dir, "nodes", fmt.Sprintf("%06d", r.Agent), "requests.jsonl")
		if !bytes.Equal(bytes.Split(fileData(t, path), []byte("\n"))[r.Sequence], bytes.Split(b.Bytes(), []byte("\n"))[j]) {
			t.Fatal("node and global events differ")
		}
	}
	if any == 0 || dec.More() {
		t.Fatal("unexpected root population")
	}
	before, _ := analysis.Fingerprints(d)
	w.Requests[pro].Origin = "any"
	after, _ := analysis.Fingerprints(d)
	if before["root_schedule"] != after["root_schedule"] || before["root_targets"] == after["root_targets"] || before["replay"] == after["replay"] {
		t.Fatal("origin fingerprint")
	}
	if err := w.Validate(); err == nil {
		t.Fatal("tampered origin accepted")
	}
	w.Requests[pro].Origin = "professional"
	w.Requests[pro].Capability = 5
	if err := w.Validate(); err == nil {
		t.Fatal("leaf started as composite")
	}
}
