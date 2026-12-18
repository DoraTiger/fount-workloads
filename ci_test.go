package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestCILifecycle(t *testing.T) {
	c := scenario(t, "examples/ci-lifecycle.yaml")
	c.CI.Persistence = 1
	d, err := generateDocument(c)
	if err != nil {
		t.Fatal(err)
	}
	w := d.Workload
	r := w.Stats.Report.CI
	if r.Initial != 64 || r.Published != 2 || r.Successors != 1 || r.Withdrawn != 1 || r.Resumed != 1 || r.Retired != 1 || r.Final != 65 || r.Successor != nil || *r.Gap != 0 {
		t.Fatal(r)
	}
	var initial float64
	for _, s := range w.Agents[2].Services {
		if s.Capability == 1 {
			initial = s.CIs[0].Logit
		}
	}
	if *w.Lifecycle[0].Logit != initial || *w.Lifecycle[4].Logit == initial || w.Changes[1].Delta != math.Sqrt(.3) {
		t.Fatal("publication copied a shock, missed inheritance, or lost the CI-specific change")
	}
	// Tie a request to a publication and a CI quality change. Check the exported order.
	w.Requests = []request{{At: 3 * second}}
	var stream, roots bytes.Buffer
	if err := d.export(&stream, false); err != nil {
		t.Fatal(err)
	}
	if err := d.export(&roots, true); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for line := range bytes.Lines(stream.Bytes()) {
		var rec struct {
			Kind string
			At   int64 `json:"at_ns"`
		}
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatal(err)
		}
		if rec.At == 3*second {
			kinds = append(kinds, rec.Kind)
		}
		if rec.Kind == "request" && !bytes.Equal(line, roots.Bytes()) {
			t.Fatal("root stream differs")
		}
	}
	if !slices.Equal(kinds, []string{"ci_publish", "quality_change", "request"}) || bytes.Contains(stream.Bytes(), []byte("source_ci")) || bytes.Contains(roots.Bytes(), []byte("ci_id")) || !strings.Contains(stream.String(), "ci_retire") {
		t.Fatal(kinds)
	}
	dir := filepath.Join(t.TempDir(), "deploy")
	if err := d.deploy(dir); err != nil {
		t.Fatal(err)
	}
	raw := fileData(t, filepath.Join(dir, "nodes", "000002", "config.json"))
	var node nodeConfig
	if err := json.Unmarshal(raw, &node); err != nil || len(node.CIs) != 4 || bytes.Contains(raw, []byte("logit")) || bytes.Contains(raw, []byte("schedule")) {
		t.Fatal(string(raw), err)
	}
	for _, v := range node.CIs {
		if v.ID != 1 {
			t.Fatal("future CI leaked")
		}
	}
}

func TestCIInvalid(t *testing.T) {
	for name, edit := range map[string]func(*config){
		"weights":            func(c *config) { c.CI.Counts = []float64{.1, .2, .3} },
		"share":              func(c *config) { c.CI.Share = 1.1 },
		"ratio":              func(c *config) { c.CI.Publishers = -1 },
		"rate":               func(c *config) { c.CI.Rate = math.NaN() },
		"overlap":            func(c *config) { c.CI.Overlap = -1 },
		"persistence":        func(c *config) { c.CI.Persistence = 2 },
		"unknown capability": func(c *config) { c.CI.Schedule[0].Capability = 5 },
		"duplicate":          func(c *config) { c.CI.Schedule[0].ID = 1 },
		"bad parent":         func(c *config) { c.CI.Schedule[0].Source = 2 },
		"last":               func(c *config) { c.CI.Schedule = c.CI.Schedule[1:] },
		"terminal": func(c *config) {
			c.CI.Schedule[3].Action = "retire"
			c.CI.Schedule[4].Action = "resume"
			c.CI.Schedule[4].ID = 2
		},
		"too late":    func(c *config) { c.CI.Schedule[4].At = c.Duration },
		"absent CI":   func(c *config) { c.Quality.Schedule[1].At = 2 },
		"inactive CI": func(c *config) { c.Quality.Schedule[1].At = 10 },
		"conflict":    func(c *config) { c.Quality.Schedule[1].CI = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			c := scenario(t, "examples/ci-lifecycle.yaml")
			edit(&c)
			if _, err := generate(c); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	c := scenario(t, "examples/ci-lifecycle.yaml")
	for _, edit := range []func(*workload){
		func(w *workload) { w.Agents[0].Services[0].CIs = nil },
		func(w *workload) { w.Lifecycle[0].ID++ },
		func(w *workload) { *w.Lifecycle[0].Logit++ },
		func(w *workload) { w.Lifecycle = w.Lifecycle[:4] },
		func(w *workload) { w.Stats.Report.CI.Final++ },
	} {
		w := market(t, c)
		edit(w)
		if _, err := w.checkedStats(); err == nil {
			t.Fatal("accepted modified CI records")
		}
	}
}

func TestCIIsolation(t *testing.T) {
	c := rootScenario(t, 64)
	c.CI.Publishers = 1
	c.CI.Rate = 1
	c.CI.Overlap = 0
	c.CI.Persistence = 0
	w := market(t, c)
	if len(w.Lifecycle) == 0 || len(w.Lifecycle)%2 != 0 {
		t.Fatal("missing rollout")
	}
	for j := 0; j < len(w.Lifecycle); j += 2 {
		x, y := w.Lifecycle[j], w.Lifecycle[j+1]
		if x.At != y.At || x.Kind != "ci_publish" || y.Kind != "ci_retire" || x.Agent != y.Agent || x.Capability != y.Capability {
			t.Fatal(x, y)
		}
	}
	c.CI.Persistence = 1
	b := market(t, c)
	aParts, err := (document{Workload: w}).fingerprints()
	if err != nil {
		t.Fatal(err)
	}
	bParts, err := (document{Workload: b}).fingerprints()
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(*w.Stats.Report.CI.Successor-.7) > .08 || math.Abs(*b.Stats.Report.CI.Successor-1) > 1e-8 {
		t.Fatal("wrong persistence endpoints")
	}
	for k, u := range aParts {
		wantChange := k == "config" || k == "replay" || k == "quality_published"
		if (u != bParts[k]) != wantChange {
			t.Fatal("unexpected projection", k)
		}
	}
	c.CI.Overlap = 60
	c.Demand.Rate = 0
	d := market(t, c)
	r := d.Stats.Report.CI
	if len(d.Requests) != 0 || r.Retired != 0 || r.Skipped == 0 || r.Published > 640 || r.Final != r.Initial+r.Published {
		t.Fatal(r)
	}
}

// Replay the emitted transitions without the generator's source IDs. Match
// completed replacements by their retirement times. Censored updates stay live.
func checkRollouts(t *testing.T, w *workload, parallel, successors *moments) {
	t.Helper()
	type key struct{ agent, cap int }
	active := map[key]map[int]float64{}
	var initial, pubs, retired int
	for _, a := range w.Agents {
		for _, s := range a.Services {
			ids := map[int]float64{}
			active[key{a.ID, s.Capability}] = ids
			for j, x := range s.CIs {
				if x.ID != j+1 {
					t.Fatal("bad initial identity")
				}
				for _, y := range s.CIs[:j] {
					parallel.add(x.Logit, y.Logit)
				}
				ids[x.ID] = x.Logit
				initial++
			}
		}
	}
	pending := map[key]ciEvent{}
	var last int64
	end := w.Config.Duration * second
	for _, e := range w.Lifecycle {
		k := key{e.Agent, e.Capability}
		ids := active[k]
		if e.At < last || e.At >= end || len(ids) == 0 {
			t.Fatal("unordered or uncovered transition", e)
		}
		last = e.At
		old, ok := ids[e.ID]
		switch e.Kind {
		case "ci_publish":
			if _, busy := pending[k]; busy || ok || e.Logit == nil {
				t.Fatal("invalid publication", e)
			}
			pending[k] = e
			ids[e.ID] = *e.Logit
			pubs++
		case "ci_retire":
			x, waiting := pending[k]
			if !waiting || !ok || x.ID == e.ID || e.At-x.At != w.Config.CI.Overlap*second || len(ids) < 2 {
				t.Fatal("invalid withdrawal", e)
			}
			successors.add(old, *x.Logit)
			delete(pending, k)
			delete(ids, e.ID)
			retired++
		default:
			t.Fatal(e.Kind)
		}
	}
	for _, x := range pending {
		if x.At+w.Config.CI.Overlap*second < end {
			t.Fatal("missing retirement")
		}
	}
	r := w.Stats.Report.CI
	if initial != r.Initial || pubs != r.Published || retired != r.Retired || initial+len(pending) != r.Final {
		t.Fatal(r)
	}
}

func TestInstanceUpdatesPreserveWorkload(t *testing.T) {
	full := os.Getenv("FOUNT_EXTENDED_TESTS") == "full"
	sizes, seeds := []int{16, 1000}, 1
	if full {
		sizes, seeds = []int{16, 32, 64, 100, 1000, 10000}, 10
	}
	for _, n := range sizes {
		var parallel, completed moments
		for seed := range seeds {
			c := rootScenario(t, n)
			c.Seed = uint64(seed)
			w := market(t, c)
			checkRollouts(t, w, &parallel, &completed)
			// Match to the single-implementation market with unchanged shared quality shifts.
			c.CI.Counts = []float64{1, 0, 0}
			c.CI.Publishers = 0
			base := market(t, c)
			if !slices.Equal(w.Requests, base.Requests) || !slices.Equal(w.Changes, base.Changes) || !slices.Equal(w.Stats.Providers, base.Stats.Providers) || !reflect.DeepEqual(w.Stats.Report.Origins, base.Stats.Report.Origins) || !reflect.DeepEqual(w.Stats.Report.Professional, base.Stats.Report.Professional) {
				t.Fatal("CI settings changed the business workload")
			}
			for i, a := range w.Agents {
				b := base.Agents[i]
				if !slices.Equal(a.Contacts, b.Contacts) || len(a.Services) != len(b.Services) {
					t.Fatal("network or portfolio changed")
				}
				for j, s := range a.Services {
					if s.Capability != b.Services[j].Capability || s.CIs[0] != b.Services[j].CIs[0] {
						t.Fatal("supply or first CI changed")
					}
				}
			}

		}

		if n >= 1000 && (parallel.corr() == nil || completed.corr() == nil || math.Abs(*parallel.corr()-.7) > .04 || math.Abs(*completed.corr()-.85) > .06) {
			t.Fatal("quality correlation outside expected range")
		}
	}
}
