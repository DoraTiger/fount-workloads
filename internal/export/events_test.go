package export

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/workload"
)

func TestEventTies(t *testing.T) {
	doc := workload.Document{Workload: &workload.Workload{Requests: []workload.Request{{At: 1}}, Changes: []workload.Change{{At: 1}, {At: 2}}}}
	var b strings.Builder
	if err := Events(doc, &b, false); err != nil {
		t.Fatal(err)
	}
	if strings.Index(b.String(), "quality_change") > strings.Index(b.String(), "request") || strings.Count(b.String(), "quality_change") != 2 {
		t.Fatal(b.String())
	}
}

func TestCILifecycle(t *testing.T) {
	raw, err := os.ReadFile("../../examples/ci-lifecycle.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(raw)
	if err != nil {
		t.Fatal(err)
	}
	c.CI.Persistence = 1
	d, err := workload.Generate(c)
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
	w.Requests = []workload.Request{{At: 3 * workload.Second}}
	var stream, roots bytes.Buffer
	if err := Events(d, &stream, false); err != nil {
		t.Fatal(err)
	}
	if err := Events(d, &roots, true); err != nil {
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
		if rec.At == 3*workload.Second {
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
	if err := Deploy(d, dir); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "nodes", "000002", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var node NodeConfig
	if err := json.Unmarshal(raw, &node); err != nil || len(node.CIs) != 4 || bytes.Contains(raw, []byte("logit")) || bytes.Contains(raw, []byte("schedule")) {
		t.Fatal(string(raw), err)
	}
	for _, v := range node.CIs {
		if v.ID != 1 {
			t.Fatal("future CI leaked")
		}
	}
}
