package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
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

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	invoke := func(cmd string, flags ...string) error {
		return Run(append([]string{cmd, "-dir", dir}, flags...), io.Discard, io.Discard)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if err := invoke("all"); err != nil {
		t.Fatal(err)
	}
	original := read("workload.json")
	replay := read("input-events.jsonl")
	if err := invoke("init"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrite: %v", err)
	}
	if err := invoke("all", "-config", filepath.Join(dir, "absent.yaml"), "-force"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit missing config: %v", err)
	}
	for _, cmd := range []string{"init", "generate", "events"} {
		if err := invoke(cmd, "-force"); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(original, read("workload.json")) || !bytes.Equal(replay, read("input-events.jsonl")) {
		t.Fatal("one-shot and staged outputs differ")
	}
	if err := invoke("events", "-roots-only", "-events", filepath.Join(dir, "roots")); err != nil {
		t.Fatal(err)
	}
	var roots bytes.Buffer
	counts := map[string]int{}
	var at int64
	for line := range bytes.Lines(replay) {
		var v struct {
			Kind string `json:"kind"`
			At   int64  `json:"at_ns"`
		}
		if err := json.Unmarshal(line, &v); err != nil {
			t.Fatal(err)
		}
		counts[v.Kind]++
		if v.At < at {
			t.Fatal("unordered events")
		}
		at = v.At
		if v.Kind == "request" {
			roots.Write(line)
		}
	}
	if !bytes.Equal(roots.Bytes(), read("roots")) || counts["init"] != 1 || counts["capability"] != 100 || counts["agent"] != 1000 || counts["request"] != 12000 || counts["quality_change"] == 0 {
		t.Fatal(counts)
	}
	tampered := bytes.Replace(original, []byte(`"seed":42`), []byte(`"seed":43`), 1)
	if err := os.WriteFile(filepath.Join(dir, "workload.json"), tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if err := invoke("events", "-force"); err == nil || !bytes.Equal(replay, read("input-events.jsonl")) {
		t.Fatal("accepted tampered data or damaged previous output")
	}
}

func TestScenario(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	data := []byte("version: 1\nagents: 100\nduration_seconds: 20\ndemand: {rate_mode: global, requests_per_second: 5}\nquality: {dynamic_ratio: 0}\n")
	if err := os.WriteFile(cfg, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"all", "-dir", dir, "-force"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var d workload.Document
	if err := d.Load(filepath.Join(dir, "workload.json")); err != nil {
		t.Fatal(err)
	}
	if len(d.Workload.Requests) != 100 || len(d.Workload.Changes) != 0 {
		t.Fatal("global rate or explicit zero ignored")
	}
	if err := Run([]string{"all", "-dir", dir, "-force", "-events", cfg}, io.Discard, io.Discard); err == nil {
		t.Fatal("conflicting file paths accepted")
	}
	after, err := os.ReadFile(cfg)
	if err != nil || !bytes.Equal(data, after) {
		t.Fatal("all replaced config", err)
	}
}

func TestDeployment(t *testing.T) {
	dir := t.TempDir()
	runCLI := func(args ...string) error { return Run(args, io.Discard, io.Discard) }
	if err := runCLI("all", "-config", "../../examples/market.yaml", "-dir", dir, "-deploy-dir", filepath.Join(dir, "first")); err != nil {
		t.Fatal(err)
	}
	if err := runCLI("deploy", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(runCLI("deploy", "-dir", dir, "-force"), os.ErrExist) {
		t.Fatal("existing deployment replaced")
	}
	read := func(path string) []byte {
		var result []byte
		for _, base := range []string{"first", "deployment"} {
			data, err := os.ReadFile(filepath.Join(dir, base, path))
			if err != nil {
				t.Fatal(err)
			}
			if result != nil && !bytes.Equal(result, data) {
				t.Fatal("deployment differs", path)
			}
			result = data
		}
		return result
	}
	var d workload.Document
	if err := d.Load(filepath.Join(dir, "workload.json")); err != nil {
		t.Fatal(err)
	}
	var topo export.Topology
	if err := json.Unmarshal(read("topology.json"), &topo); err != nil {
		t.Fatal(err)
	}
	if topo.Agents != 8 || len(topo.Edges) != 12 || topo.Hash != d.Hash {
		t.Fatal(topo)
	}
	wc := d.Workload
	for _, e := range topo.Edges {
		if !slices.Contains(wc.Agents[e[0]].Contacts, e[1]) {
			t.Fatal("bad edge")
		}
	}
	total := 0
	for i, a := range wc.Agents {
		path := fmt.Sprintf("nodes/%06d/", i)
		data := read(path + "config.json")
		var cfg export.NodeConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.ID != i || cfg.Hash != d.Hash || !slices.Equal(cfg.Contacts, a.Contacts) || len(cfg.Services) != len(a.Services) {
			t.Fatal(cfg)
		}
		if i == 0 && !slices.Equal(cfg.Contacts, []int{1, 2, 3}) {
			t.Fatal("wrong neighbors")
		}
		for _, field := range []string{"initial_logit", "analysis", "changes", "seed", "profiles", "statistics", "community"} {
			if strings.Contains(string(data), fmt.Sprintf("%q:", field)) {
				t.Fatal("private field leaked", field)
			}
		}
		var expected bytes.Buffer
		for _, r := range wc.Requests {
			if r.Agent == i {
				if err := export.EncodeRoot(json.NewEncoder(&expected), r); err != nil {
					t.Fatal(err)
				}
			}
		}
		requests := read(path + "requests.jsonl")
		if !bytes.Equal(requests, expected.Bytes()) {
			t.Fatal("different node schedule")
		}
		scan := bufio.NewScanner(bytes.NewReader(requests))
		for scan.Scan() {
			total++
		}
		if scan.Err() != nil {
			t.Fatal(scan.Err())
		}
	}
	if total != len(wc.Requests) {
		t.Fatal("lost roots")
	}
}
