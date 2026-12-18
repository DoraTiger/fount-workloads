package cli

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/DoraTiger/fount-workloads/internal/export"
	"github.com/DoraTiger/fount-workloads/internal/workload"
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
	var d workload.Document
	if err := d.Load(path); err != nil {
		t.Fatal(err)
	}
	d.Workload.Analysis.Agents[0].Profiles[0].Regular[0].Probability = 0
	var err error
	d.Hash, err = workload.Digest(d.Workload)
	if err != nil {
		t.Fatal(err)
	}
	if err := export.WriteJSON(path, true, d); err != nil {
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
