package cli

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/export"
	"github.com/DoraTiger/fount-workloads/internal/workload"
)

func cliOutput(t *testing.T, args ...string) string {
	t.Helper()
	var out, diag bytes.Buffer
	if err := Run(args, &out, &diag); err != nil {
		t.Fatalf("%v: %v %s", args, err, diag.String())
	}
	return out.String()
}
func rejectCommand(t *testing.T, args ...string) {
	t.Helper()
	if Run(args, io.Discard, io.Discard) == nil {
		t.Fatalf("accepted %v", args)
	}
}
func fileData(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func putData(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func checkBatch(t *testing.T, dir string, count int) manifest {
	t.Helper()
	at := func(name string) string { return filepath.Join(dir, name) }
	m, err := readManifest(dir)
	if err != nil || len(m.Items) != count {
		t.Fatalf("%d cases: %v", len(m.Items), err)
	}
	original := fileData(t, at("manifest.json"))
	summary := fileData(t, at("summary.csv"))
	cliOutput(t, "validate", "-dir", dir)
	if got := cliOutput(t, "analyze", "-dir", dir); got != string(summary) {
		t.Fatal("analysis differs from summary")
	}
	rows, err := csv.NewReader(bytes.NewReader(summary)).ReadAll()
	if err != nil || len(rows) != count+1 {
		t.Fatalf("bad CSV %d %v", len(rows), err)
	}
	got := cliOutput(t, "batch", "-dir", dir, "-config", at("batch.yaml"), "-jobs", "2", "-resume")
	if !strings.Contains(got, fmt.Sprintf("0 generated, %d reused", count)) || !bytes.Equal(original, fileData(t, at("manifest.json"))) || !bytes.Equal(summary, fileData(t, at("summary.csv"))) {
		t.Fatalf("resume changed results: %s", got)
	}
	return m
}

func TestBatchAndResume(t *testing.T) {
	root := t.TempDir()
	planPath := filepath.Join(root, "study.yaml")
	base := filepath.Join(root, "source.yaml")
	putData(t, base, fileData(t, "../../examples/market.yaml"))
	spec := []byte("version: 1\nbase: source.yaml\nseeds: {start: 7, count: 2}\nmatrix: {demand.persistence: [0, 1], quality.baseline: [1, 2]}\noutputs: [deploy, events, analysis]\n")
	putData(t, planPath, spec)
	dir := filepath.Join(root, "parallel")
	args := []string{"batch", "-dir", dir, "-config", planPath}
	dry := cliOutput(t, append(args, "-dry-run")...)
	if _, err := os.Stat(dir); !os.IsNotExist(err) || !strings.Contains(dry, "8 cases") {
		t.Fatal(dry, err)
	}
	cliOutput(t, append(args, "-jobs", "3")...)
	rejectCommand(t, args...)
	m := checkBatch(t, dir, 8)
	other := filepath.Join(root, "serial")
	cliOutput(t, "batch", "-config", planPath, "-dir", other)
	for _, name := range []string{"summary.csv", "manifest.json"} {
		if !bytes.Equal(fileData(t, filepath.Join(dir, name)), fileData(t, filepath.Join(other, name))) {
			t.Fatalf("serial and concurrent %s differ", name)
		}
	}
	first := filepath.Join(dir, m.Items[0].Path)
	c := scenario(t, filepath.Join(first, "config.yaml"))
	if c.Seed != 7 || c.Quality.Baseline != 1 || c.Demand.Persistence != 0 || c.Topology.Edges == nil || len(c.Workflow.Templates) != 6 {
		t.Fatal("bad effective config")
	}
	// Interrupted before publishing one directory and after publishing another.
	saved := fileData(t, filepath.Join(dir, "manifest.json"))
	if err := os.Rename(first, filepath.Join(root, "saved")); err != nil {
		t.Fatal(err)
	}
	x := &m.Items[1]
	x.State, x.Hash, x.Replay, x.Files = "pending", "", "", ""
	if err := export.WriteJSON(filepath.Join(dir, "manifest.json"), true, m); err != nil {
		t.Fatal(err)
	}
	rejectCommand(t, "validate", "-dir", dir)
	resume := append(args, "-resume")
	if got := cliOutput(t, resume...); !strings.Contains(got, "1 generated, 7 reused") || !bytes.Equal(saved, fileData(t, filepath.Join(dir, "manifest.json"))) {
		t.Fatal(got)
	}
	putData(t, planPath, bytes.Replace(spec, []byte("[1, 2]"), []byte("[2, 3]"), 1))
	rejectCommand(t, resume...)
	putData(t, planPath, spec)
	for _, rel := range []string{"batch.yaml", "base.yaml", m.Items[0].Path + "/config.yaml", m.Items[0].Path + "/workload.json", m.Items[0].Path + "/deployment/topology.json", m.Items[0].Path + "/input-events.jsonl", m.Items[0].Path + "/analysis.json"} {
		path := filepath.Join(dir, rel)
		good := fileData(t, path)
		putData(t, path, []byte("bad"))
		rejectCommand(t, "validate", "-dir", dir)
		rejectCommand(t, resume...)
		if string(fileData(t, path)) != "bad" {
			t.Fatalf("replaced %s", rel)
		}
		putData(t, path, good)
		cliOutput(t, resume...)
	}
	putData(t, filepath.Join(dir, "summary.csv"), []byte("wrong"))
	rejectCommand(t, "validate", "-dir", dir)
	if got := cliOutput(t, "analyze", "-dir", dir); got != string(fileData(t, filepath.Join(other, "summary.csv"))) {
		t.Fatal("read stale summary")
	}
	cliOutput(t, resume...)
	m.Items = m.Items[1:]
	if err := export.WriteJSON(filepath.Join(dir, "manifest.json"), true, m); err != nil {
		t.Fatal(err)
	}
	rejectCommand(t, "validate", "-dir", dir)
}

func TestInvalidBatch(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.yaml")
	for _, s := range []string{"seeds: {count: 0}", "seeds: {start: 18446744073709551615, count: 2}", "matrix: {agents: []}", "matrix: {abc: [0]}", "matrix: {demand.rate_mode: [bad]}", "matrix: {seed: [1]}", "scenarios: [{name: a}, {name: a}]", "scenarios: [{name: ../x}]", "outputs: [unknown]", "extra: 1"} {
		prefix := "version: 1\n"
		if !strings.HasPrefix(s, "seeds:") {
			prefix += "seeds: {count: 1}\n"
		}
		putData(t, p, []byte(prefix+s))
		rejectCommand(t, "batch", "-dry-run", "-config", p)
	}
	rejectCommand(t, "batch", "-config", "../../examples/batch.yaml", "-jobs", "0")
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
		d, err := workload.Generate(c)
		if err != nil || d.Hash != x.Hash {
			t.Fatal("failed to reproduce", err)
		}
	}
}
