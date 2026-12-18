package main

import (
	"encoding/csv"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func scopePair(t *testing.T, c config) (*workload, *workload) {
	t.Helper()
	b := market(t, c)
	c.Demand.Scope = nil
	a := market(t, c)
	if !reflect.DeepEqual(a.Capabilities, b.Capabilities) || !reflect.DeepEqual(a.Communities, b.Communities) || !reflect.DeepEqual(a.Agents, b.Agents) || !slices.Equal(a.Changes, b.Changes) || !reflect.DeepEqual(a.Stats.Report.Professional, b.Stats.Report.Professional) || len(a.Requests) != len(b.Requests) {
		t.Fatal("personal scope changed market or arrival count")
	}
	for j, x := range b.Requests {
		y := a.Requests[j]
		if x.Agent != y.Agent || x.Sequence != y.Sequence || x.At != y.At {
			t.Fatalf("changed clock %d", j)
		}
		who := b.Analysis.Agents[x.Agent]
		k := who.Scope.kind(x.Capability)
		if k == "" || k == "explicit" || (k == "exploration") != who.Stages[x.Sequence].Occasional {
			t.Fatalf("out-of-scope target %+v", x)
		}
	}
	return a, b
}

func TestPersonalScope(t *testing.T) {
	c := coverageScenario(t, "combined", 1000)
	if !slices.Equal(c.Demand.Scope, []int{8, 4, 2}) {
		t.Fatal(c.Demand.Scope)
	}
	c.Supply.Ratio = .6
	c.Demand.Ratio = .8
	c.Demand.Public = 1
	c.Demand.Drift = .15
	c.Demand.Strength = .4
	c.Demand.Scope = []int{4, 2, 1}
	_, w := scopePair(t, c)
	pure, active := 0, 0
	for i, a := range w.Analysis.Agents {
		if a.Rate == 0 {
			if a.Scope != nil {
				t.Fatal("inactive requester has scope")
			}
			continue
		}
		active++
		if len(w.Agents[i].Services) == 0 {
			pure++
		}
		if len(a.Scope.Core) != 4 || len(a.Scope.Related) != 2 || len(a.Scope.Exploration) != 1 {
			t.Fatal(a.Scope)
		}
		for _, p := range a.Profiles {
			for _, v := range p.Regular {
				k := a.Scope.kind(v.ID)
				if k != "core" && k != "related" {
					t.Fatalf("public prior or drift escaped scope: %d %d", i, v.ID)
				}
			}
		}
	}
	if active != 800 || pure == 0 || w.Stats.Report.Personal.Total.Mean != 7 {
		t.Fatal(active, pure)
	}
	if _, err := w.checkedStats(); err != nil {
		t.Fatal(err)
	}
	c.Topology.Mixing = .4
	c.Quality.Baseline = 2
	c.Demand.Persistence = 0
	v := market(t, c)
	for i, a := range w.Analysis.Agents {
		if !reflect.DeepEqual(a.Scope, v.Analysis.Agents[i].Scope) {
			t.Fatal("changed scope", i)
		}
	}
}

func TestScopeEligibilityAndFallback(t *testing.T) {
	c := coverageScenario(t, "diversified", 100)
	a := market(t, c)
	for _, info := range a.Analysis.Agents {
		if len(info.Scope.Core) != 8 || len(info.Scope.Related) != 2 || len(info.Scope.Exploration) != 0 || info.Occasional != 0 {
			t.Fatal("small market fallback", info.Scope)
		}
	}
	if a.Stats.Report.Personal.ByKind["exploration"] != (coverage{}) {
		t.Fatal("unplanned exploration")
	}
	c = coverageScenario(t, "combined", 100)
	c.Supply.Minimum = 1
	c.Supply.Count = 1
	c.Supply.Local = 1
	c.Supply.Related = 0
	c.Demand.Scope = []int{32, 32, 32}
	b := market(t, c)
	onlySelf := 0
	for i, x := range b.Agents {
		id := x.Services[0].Capability
		if b.Stats.Providers[id] == 1 {
			onlySelf++
			if b.Analysis.Agents[i].Scope.kind(id) != "" {
				t.Fatal("sole provider can target itself")
			}
		}
	}
	if onlySelf == 0 {
		t.Fatal("missing sole-provider cases")
	}
	if _, err := b.checkedStats(); err != nil {
		t.Fatal(err)
	}
}

func TestScopeOverridesAndValidation(t *testing.T) {
	c := scenario(t, "examples/market.yaml")
	w := market(t, c)
	s := w.Analysis.Agents[0].Scope
	if !slices.Equal(s.Explicit, []int{0, 2}) || len(s.Core)+len(s.Related) != 0 {
		t.Fatal(s)
	}
	if _, err := w.checkedStats(); err != nil {
		t.Fatal(err)
	}
	s.Explicit = append(s.Explicit, 3)
	if _, err := w.checkedStats(); err == nil {
		t.Fatal("undeclared target accepted")
	}
	c = coverageScenario(t, "combined", 100)
	w = market(t, c)
	s = w.Analysis.Agents[0].Scope
	s.Exploration[0] = s.Core[0]
	if _, err := w.checkedStats(); err == nil {
		t.Fatal("overlapping ranges accepted")
	}
	for _, v := range []string{"[4,2]", "[-1,1,1]", "[1,2,0]", "[1,0,1]", "[0,2,1]"} {
		cfg, err := readConfig([]byte("version: 1\ndemand: {personal_scope: " + v + "}"))
		if err == nil {
			_, err = cfg.resolve()
		}
		if err == nil {
			t.Fatalf("invalid limits accepted %s", v)
		}
	}
}

func TestScopedCalibration(t *testing.T) {
	c := coverageScenario(t, "combined", 100)
	c.Demand.Local = 0
	c.Demand.Related = 0
	c.Demand.Scope = []int{0, 0, 1}
	c.Coverage.Target = []float64{.1, .2, .4, .3}
	if _, err := generate(c); err == nil {
		t.Fatal("calibration widened scope")
	}
	c.Demand.Scope = []int{0, 0, 32}
	w := market(t, c)
	if gap(w.Stats.Report.Fit.Expected, c.Coverage.Target) > 1e-6 {
		t.Fatal(w.Stats.Report.Fit)
	}
	if _, err := w.checkedStats(); err != nil {
		t.Fatal(err)
	}
}

func TestScopeBatch(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(t.TempDir(), "scope.yaml")
	putData(t, spec, []byte("version: 1\nseeds: {count: 1}\nmatrix: {agents: [100], demand.personal_scope: [[], [8,4,2]]}\noutputs: [analysis]\n"))
	cliOutput(t, "batch", "-config", spec, "-dir", dir)
	m := checkBatch(t, dir, 2)
	rows, err := csv.NewReader(strings.NewReader(cliOutput(t, "analyze", "-dir", dir))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := slices.Index(rows[0], "core_limit")
	if col < 0 || rows[1][col] != "" || rows[2][col] != "8" {
		t.Fatal(rows)
	}
	for i, x := range m.Items {
		input := filepath.Join(dir, x.Path)
		c := scenario(t, filepath.Join(input, "config.yaml"))
		if len(c.Demand.Scope) != i*3 {
			t.Fatal("lost effective scope")
		}
		d, err := generateDocument(c)
		if err != nil || d.Hash != x.Hash {
			t.Fatal("failed to reproduce", err)
		}
	}
}

func TestScopesPreservedByCalibration(t *testing.T) {
	c := coverageScenario(t, "combined", 1000)
	c.Affinity.Related = 2
	c.Demand.Scope = []int{8, 4, 4}
	a := market(t, c)
	c.Coverage.Target = []float64{.1, .2, .4, .3}
	b := market(t, c)
	for i, x := range a.Analysis.Agents {
		y := b.Analysis.Agents[i]
		if !reflect.DeepEqual(x.Scope, y.Scope) {
			t.Fatal("calibration changed personal set")
		}
		var mass float64
		for _, p := range x.Profiles[0].Regular {
			if x.Scope.kind(p.ID) == "related" {
				mass += p.Probability
			}
		}
		for _, p := range y.Profiles[0].Regular {
			if x.Scope.kind(p.ID) == "related" {
				mass -= p.Probability
			}
		}
		if mass > 1e-9 || mass < -1e-9 {
			t.Fatalf("personal related mass changed by %g", mass)
		}
	}
}
