package workload

import (
	"math"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

func TestCIInvalid(t *testing.T) {
	for name, edit := range map[string]func(*config.Config){
		"weights":            func(c *config.Config) { c.CI.Counts = []float64{.1, .2, .3} },
		"share":              func(c *config.Config) { c.CI.Share = 1.1 },
		"ratio":              func(c *config.Config) { c.CI.Publishers = -1 },
		"rate":               func(c *config.Config) { c.CI.Rate = math.NaN() },
		"overlap":            func(c *config.Config) { c.CI.Overlap = -1 },
		"persistence":        func(c *config.Config) { c.CI.Persistence = 2 },
		"unknown capability": func(c *config.Config) { c.CI.Schedule[0].Capability = 5 },
		"duplicate":          func(c *config.Config) { c.CI.Schedule[0].ID = 1 },
		"bad parent":         func(c *config.Config) { c.CI.Schedule[0].Source = 2 },
		"last":               func(c *config.Config) { c.CI.Schedule = c.CI.Schedule[1:] },
		"terminal": func(c *config.Config) {
			c.CI.Schedule[3].Action = "retire"
			c.CI.Schedule[4].Action = "resume"
			c.CI.Schedule[4].ID = 2
		},
		"too late":    func(c *config.Config) { c.CI.Schedule[4].At = c.Duration },
		"absent CI":   func(c *config.Config) { c.Quality.Schedule[1].At = 2 },
		"inactive CI": func(c *config.Config) { c.Quality.Schedule[1].At = 10 },
		"conflict":    func(c *config.Config) { c.Quality.Schedule[1].CI = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			c := scenario(t, "../../examples/ci-lifecycle.yaml")
			edit(&c)
			if _, err := generate(c); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	c := scenario(t, "../../examples/ci-lifecycle.yaml")
	for _, edit := range []func(*Workload){
		func(w *Workload) { w.Agents[0].Services[0].CIs = nil },
		func(w *Workload) { w.Lifecycle[0].ID++ },
		func(w *Workload) { *w.Lifecycle[0].Logit++ },
		func(w *Workload) { w.Lifecycle = w.Lifecycle[:4] },
		func(w *Workload) { w.Stats.Report.CI.Final++ },
	} {
		w := market(t, c)
		edit(w)
		if _, err := w.CheckedStats(); err == nil {
			t.Fatal("accepted modified CI records")
		}
	}
}

// Replay the emitted transitions without the generator's source IDs. Match
// completed replacements by their retirement times. Censored updates stay live.
func checkRollouts(t *testing.T, w *Workload, parallel, successors *moments) {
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
	end := w.Config.Duration * Second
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
			if !waiting || !ok || x.ID == e.ID || e.At-x.At != w.Config.CI.Overlap*Second || len(ids) < 2 {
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
		if x.At+w.Config.CI.Overlap*Second < end {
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
