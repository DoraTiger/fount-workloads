package analysis

import (
	"math"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/workload"
)

func TestFingerprintClocks(t *testing.T) {
	w := &workload.Workload{Agents: make([]workload.Agent, 2), Requests: []workload.Request{{Agent: 0, At: 1}, {Agent: 1, At: 2}}}
	d := workload.Document{Workload: w}
	before, err := Fingerprints(d)
	if err != nil {
		t.Fatal(err)
	}
	w.Requests[0].At = 3
	w.Requests[0], w.Requests[1] = w.Requests[1], w.Requests[0]
	after, err := Fingerprints(d)
	if err != nil || after["root_targets"] != before["root_targets"] || after["root_schedule"] == before["root_schedule"] || after["replay"] == before["replay"] {
		t.Fatal("clock and target projections mixed", err)
	}
}

func TestCIIsolation(t *testing.T) {
	c, err := config.Read([]byte("version: 1\nagents: 64\n"))
	if err != nil {
		t.Fatal(err)
	}
	market := func(c config.Config) *workload.Workload {
		t.Helper()
		d, err := workload.Generate(c)
		if err != nil {
			t.Fatal(err)
		}
		return d.Workload
	}
	c.CI.Publishers = 1
	c.CI.Rate = 1
	c.CI.Overlap = 0
	c.CI.Persistence = 0
	w := market(c)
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
	b := market(c)
	aParts, err := Fingerprints(workload.Document{Workload: w})
	if err != nil {
		t.Fatal(err)
	}
	bParts, err := Fingerprints(workload.Document{Workload: b})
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
	d := market(c)
	r := d.Stats.Report.CI
	if len(d.Requests) != 0 || r.Retired != 0 || r.Skipped == 0 || r.Published > 640 || r.Final != r.Initial+r.Published {
		t.Fatal(r)
	}
}
