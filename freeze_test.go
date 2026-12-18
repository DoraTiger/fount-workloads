package main

import (
	"bytes"
	"math"
	"path/filepath"
	"testing"
)

func TestDriftDelivery(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "drift.yaml")
	putData(t, cfg, []byte("version: 1\nagents: 32\ndemand: {concentration: 0.01, within_concentration: 0.01, drift_strength: 0.4, drift_per_second: 0.1}\n"))
	path := filepath.Join(root, "workload.json")
	cliOutput(t, "all", "-config", cfg, "-dir", root)
	cliOutput(t, "validate", "-workload", path)
	cliOutput(t, "analyze", "-workload", path)
	cliOutput(t, "deploy", "-dir", root)
	plan := filepath.Join(root, "study.yaml")
	putData(t, plan, []byte("version: 1\nbase: drift.yaml\nseeds: {start: 42, count: 1}\n"))
	dir := filepath.Join(root, "batch")
	cliOutput(t, "batch", "-config", plan, "-dir", dir)
	m := checkBatch(t, dir, 1)
	if !bytes.Equal(fileData(t, path), fileData(t, filepath.Join(dir, m.Items[0].Path, "workload.json"))) {
		t.Fatal("batch differs from all")
	}
	var d document
	if err := d.load(path); err != nil {
		t.Fatal(err)
	}
	d.Workload.Analysis.Agents[0].Profiles[0].Regular[0].Probability = 0
	var err error
	d.Hash, err = digest(d.Workload)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(path, true, d); err != nil {
		t.Fatal(err)
	}
	rejectCommand(t, "events", "-dir", root, "-events", filepath.Join(root, "bad.jsonl"))
	rejectCommand(t, "deploy", "-dir", root, "-deploy-dir", filepath.Join(root, "bad"))
}

func TestArchivedConfigZero(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "study.yaml")
	putData(t, cfg, []byte("version: 1\nseeds: {start: 42, count: 1}\nmatrix: {agents: [16], demand.professional_ratio: [0]}\n"))
	dir := filepath.Join(root, "batch")
	args := []string{"batch", "-config", cfg, "-dir", dir}
	cliOutput(t, args...)
	m := checkBatch(t, dir, 1)
	path := filepath.Join(dir, m.Items[0].Path, "config.yaml")
	raw := fileData(t, path)
	stripped := bytes.Replace(raw, []byte("professional_ratio: 0"), nil, 1)
	if bytes.Equal(raw, stripped) {
		t.Fatal("zero was not archived")
	}
	putData(t, path, stripped)
	rejectCommand(t, "validate", "-dir", dir)
	rejectCommand(t, "analyze", "-dir", dir)
	rejectCommand(t, append(args, "-resume")...)
}

func TestLatentCorrelation(t *testing.T) {
	c := rootScenario(t, 16)
	c.Quality.Dynamic = 0
	c.Quality.Weights = []float64{1, 0, 0}
	c.Quality.Difficulty = []float64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for _, dispersion := range []float64{1, 0} {
		c.Quality.Dispersion = dispersion
		m := market(t, c).Stats.Report
		for _, r := range []*float64{m.Within, m.Across} {
			if r == nil || math.Abs(*r-1) > 1e-12 {
				t.Fatalf("difficulty changed shared latent correlation for dispersion %g", dispersion)
			}
		}
	}
}

// Independently group each request by agent and (for Any) profile version.
// Each group's first observation contributes no pair.
func checkContinuity(t *testing.T, w *workload) {
	t.Helper()
	type series struct{ agent, version int }
	anyGroups := map[series][]int{}
	proGroups := map[series][]int{}
	actual := map[series][]int{}
	for _, r := range w.Requests {
		group := w.Capabilities[r.Capability].Group
		key := series{r.Agent, 0}
		actual[key] = append(actual[key], group)
		st := w.Analysis.Agents[r.Agent].Stages[r.Sequence]
		if r.Origin == "professional" {
			proGroups[key] = append(proGroups[key], group)
		} else if st.Group >= 0 {
			key.version = st.Version
			anyGroups[key] = append(anyGroups[key], st.Group)
		}
	}
	compare := func(groups map[series][]int, pairs, same int, rate *float64) {
		t.Helper()
		var n, k int
		for _, g := range groups {
			n += len(g) - 1
			for j := 1; j < len(g); j++ {
				if g[j] == g[j-1] {
					k++
				}
			}
		}
		if n != pairs || k != same || n == 0 && rate != nil || n > 0 && (rate == nil || *rate != float64(k)/float64(n)) {
			t.Fatalf("got %d/%d, expected %d/%d", same, pairs, k, n)
		}
	}
	m := w.Stats.Report
	c := m.Continuity
	compare(anyGroups, m.StagePairs, m.StageRepeats, c.AnyRate)
	compare(proGroups, c.ProfessionalPairs, c.ProfessionalRepeats, c.ProfessionalRate)
	compare(actual, m.TargetPairs, m.TargetRepeats, c.TargetRate)
}

func TestStageContinuity(t *testing.T) {
	c := rootScenario(t, 32)
	for _, p := range []float64{0, .7, 1} {
		c.Demand.Professional = p
		checkContinuity(t, market(t, c))
	}
	c.Demand.Rate = 0
	checkContinuity(t, market(t, c))
}
