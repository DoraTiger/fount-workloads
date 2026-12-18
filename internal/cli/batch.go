package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/DoraTiger/fount-workloads/internal/analysis"
	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/export"
	"github.com/DoraTiger/fount-workloads/internal/workload"

	"go.yaml.in/yaml/v3"
)

type manifest struct {
	Plan      string      `json:"plan_sha256"`
	Version   int         `json:"version"`
	Name      string      `json:"name"`
	Generator string      `json:"generator"`
	Binary    string      `json:"binary_sha256"`
	Format    string      `json:"format"`
	Outputs   []string    `json:"outputs"`
	Items     []batchItem `json:"cases"`
}
type batchItem struct {
	Scenario   string `json:"scenario"`
	Case       int    `json:"case"`
	Seed       uint64 `json:"seed"`
	Agents     int    `json:"agents"`
	Path       string `json:"path"`
	Config     string `json:"config_sha256"`
	ConfigFile string `json:"config_file_sha256,omitempty"`
	Hash       string `json:"workload_sha256,omitempty"`
	Replay     string `json:"replay_sha256,omitempty"`
	Files      string `json:"exports_sha256,omitempty"`
	State      string `json:"status"`
	Error      string `json:"error,omitempty"`
}

func casePath(name string, index int, seed uint64) string {
	return fmt.Sprintf("cases/%s/case-%04d/seed-%06d", name, index, seed)
}

// Bind the archived recipe and ordered cases, independently of progress.
// Validation must not re-expand an old plan using new built-in defaults.
func (m manifest) planHash(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "batch.yaml"))
	if err != nil {
		return "", err
	}
	var recipe batchSpec
	if err := yaml.Unmarshal(data, &recipe); err != nil {
		return "", err
	}
	var base []byte
	if recipe.Base != "" {
		base, err = os.ReadFile(filepath.Join(dir, "base.yaml"))
		if err != nil {
			return "", err
		}
	}
	m.Plan = ""
	m.Items = slices.Clone(m.Items)
	for i := range m.Items {
		x := &m.Items[i]
		x.Hash, x.Replay, x.Files, x.State, x.Error = "", "", "", "", ""
	}
	return workload.Digest([]any{m, data, base})
}

func readManifest(dir string) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.Version != 1 || !workload.CheckedFormat(m.Format) || len(m.Items) == 0 || m.Binary == "" {
		return m, errors.New("invalid batch manifest")
	}
	sum, err := m.planHash(dir)
	if err != nil {
		return m, err
	}
	if sum != m.Plan {
		return m, errors.New("batch plan checksum mismatch")
	}
	seen := map[string]bool{}
	for _, x := range m.Items {
		if m.Format != workload.FormatV3 && len(x.ConfigFile) != sha256.Size*2 {
			return m, fmt.Errorf("missing config file digest for %s", x.Path)
		}
		if !scenarioName.MatchString(x.Scenario) || x.Case < 1 || x.Path != casePath(x.Scenario, x.Case, x.Seed) || seen[x.Path] {
			return m, fmt.Errorf("invalid case path %q", x.Path)
		}
		seen[x.Path] = true
	}
	return m, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// Hash only selected exports. Files produced later by other tools
// in the case directory are not part of the batch.
func exportsHash(dir string, outputs []string) (string, error) {
	h := sha256.New()
	for _, key := range outputs {
		name := map[string]string{"events": "input-events.jsonl", "analysis": "analysis.json", "deploy": "deployment"}[key]
		if name == "" {
			return "", fmt.Errorf("invalid export %q", key)
		}
		err := filepath.WalkDir(filepath.Join(dir, name), func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("invalid export %s", path)
			}
			sum, err := hashFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%s %q\n", sum, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func configFileHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func verifyCase(dir string, x batchItem, outputs []string, generator, format string) (analysis.Report, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return analysis.Report{}, err
	}
	if format != workload.FormatV3 && configFileHash(raw) != x.ConfigFile {
		return analysis.Report{}, errors.New("case config file checksum mismatch")
	}
	// Archived configs are complete snapshots, independent of today's defaults.
	var c config.Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return analysis.Report{}, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return analysis.Report{}, errors.New("expected one archived config")
	}
	sum, err := workload.Digest(c)
	if err != nil {
		return analysis.Report{}, err
	}
	if sum != x.Config {
		return analysis.Report{}, errors.New("case config checksum mismatch")
	}
	r, err := analysis.Load(filepath.Join(dir, "workload.json"))
	if err != nil {
		return analysis.Report{}, err
	}
	if r.Format != format || r.Generator != generator || r.Config.Seed != x.Seed || r.Config.Agents != x.Agents || r.Parts["config"] != x.Config || r.Hash != x.Hash || r.Parts["replay"] != x.Replay {
		return analysis.Report{}, errors.New("workload does not match manifest")
	}
	files, err := exportsHash(dir, outputs)
	if err != nil {
		return analysis.Report{}, err
	}
	if files != x.Files {
		return analysis.Report{}, errors.New("batch export checksum mismatch")
	}
	return r, nil
}

func inspectBatch(dir string, diag io.Writer) ([][]string, error) {
	m, err := readManifest(dir)
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for _, x := range m.Items {
		if x.State != "complete" {
			return nil, fmt.Errorf("%s: %s %s", x.Path, x.State, x.Error)
		}
		r, err := verifyCase(filepath.Join(dir, x.Path), x, m.Outputs, m.Generator, m.Format)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", x.Path, err)
		}
		for _, msg := range r.Warnings {
			fmt.Fprintln(diag, x.Path, msg)
		}
		rows = append(rows, r.Row(x.Scenario, x.Case, x.Path))
	}
	return rows, nil
}

func (p *plan) prepare(dir string, resume bool) error {
	path := filepath.Join(dir, "manifest.json")
	m := &p.manifest
	if resume {
		old, err := readManifest(dir)
		if err != nil {
			return err
		}
		if old.Format != m.Format || old.Name != m.Name || old.Generator != workload.Version || old.Binary != m.Binary || !slices.Equal(old.Outputs, m.Outputs) || len(old.Items) != len(m.Items) {
			return errors.New("resume requires the same plan, exports and generator build")
		}
		for i, x := range m.Items {
			prior := old.Items[i]
			if x.Path != prior.Path || x.Config != prior.Config || x.ConfigFile != prior.ConfigFile || x.Agents != prior.Agents {
				return fmt.Errorf("resume: configuration changed for %s", x.Path)
			}
		}
		*m = old
		return nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s: batch needs an empty directory or -resume", dir)
	}
	data, err := yaml.Marshal(p.spec)
	if err != nil {
		return err
	}
	if err := export.WriteData(filepath.Join(dir, "batch.yaml"), data); err != nil {
		return err
	}
	if p.spec.Base != "" {
		if err := export.WriteData(filepath.Join(dir, "base.yaml"), p.base); err != nil {
			return err
		}
	}
	m.Plan, err = m.planHash(dir)
	if err != nil {
		return err
	}
	return export.WriteJSON(path, false, m)
}

// Publish the entire case in one rename. If interrupted before the manifest
// checkpoint, reconstruct its expected digests before accepting the directory.
func buildCase(root string, c config.Config, x *batchItem, outputs []string) (analysis.Report, bool, error) {
	dir := filepath.Join(root, x.Path)
	fi, err := os.Lstat(dir)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return analysis.Report{}, false, err
	}
	if exists && !fi.IsDir() {
		return analysis.Report{}, false, errors.New("expected case directory")
	}
	if exists && x.Hash != "" {
		r, err := verifyCase(dir, *x, outputs, workload.Version, workload.CurrentFormat)
		return r, true, err
	}
	d, err := workload.Generate(c)
	if err != nil {
		return analysis.Report{}, false, err
	}
	r, err := analysis.Analyze(d)
	if err != nil {
		return analysis.Report{}, false, err
	}
	if x.Hash != "" && (x.Hash != r.Hash || x.Replay != r.Parts["replay"]) {
		return analysis.Report{}, false, errors.New("regenerated workload differs from frozen input")
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return analysis.Report{}, false, err
	}
	stage, err := os.MkdirTemp(parent, ".generating-*")
	if err != nil {
		return analysis.Report{}, false, err
	}
	defer os.RemoveAll(stage)
	data, err := config.EffectiveYAML(c)
	if err != nil {
		return analysis.Report{}, false, err
	}
	if configFileHash(data) != x.ConfigFile {
		return analysis.Report{}, false, errors.New("generated config differs from batch plan")
	}
	if err = export.WriteData(filepath.Join(stage, "config.yaml"), data); err != nil {
		return analysis.Report{}, false, err
	}
	if err = export.WriteJSON(filepath.Join(stage, "workload.json"), false, d); err != nil {
		return analysis.Report{}, false, err
	}
	for _, key := range outputs {
		switch key {
		case "events":
			err = export.WriteFile(filepath.Join(stage, "input-events.jsonl"), false, func(w io.Writer) error { return export.Events(d, w, false) })
		case "analysis":
			err = export.WriteJSON(filepath.Join(stage, "analysis.json"), false, r)
		case "deploy":
			err = export.Deploy(d, filepath.Join(stage, "deployment"))
		}
		if err != nil {
			return analysis.Report{}, false, err
		}
	}
	files, err := exportsHash(stage, outputs)
	if err != nil {
		return analysis.Report{}, false, err
	}
	if x.Files != "" && x.Files != files {
		return analysis.Report{}, false, errors.New("regenerated exports differ")
	}
	x.Hash, x.Replay, x.Files = r.Hash, r.Parts["replay"], files
	if exists {
		r, err = verifyCase(dir, *x, outputs, workload.Version, workload.CurrentFormat)
		return r, true, err
	}
	return r, false, os.Rename(stage, dir)
}

func batch(args []string, out, diag io.Writer) error {
	fs := flag.NewFlagSet("batch", flag.ContinueOnError)
	fs.SetOutput(diag)
	path := fs.String("config", "batch.yaml", "batch plan")
	dir := fs.String("dir", "output", "batch directory")
	dry := fs.Bool("dry-run", false, "print expanded plan without writing files")
	resume := fs.Bool("resume", false, "verify and reuse completed cases")
	jobs := fs.Int("jobs", 1, "parallel cases")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *jobs < 1 || *dry && *resume {
		return errors.New("expected positive jobs and at most one of -dry-run and -resume")
	}
	p, err := batchPlan(*path)
	if err != nil {
		return err
	}
	if *dry {
		for j, x := range p.manifest.Items {
			fmt.Fprintf(out, "%s agents=%d mode=%s config=%s\n", x.Path, x.Agents, p.configs[j].Scale.Mode, x.Config)
		}
		_, err = fmt.Fprintf(out, "%d cases\n", len(p.configs))
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	p.manifest.Binary, err = hashFile(exe)
	if err != nil {
		return err
	}
	if err := p.prepare(*dir, *resume); err != nil {
		return err
	}
	return p.execute(*dir, *jobs, out, diag)
}

func (p *plan) execute(dir string, jobs int, out, diag io.Writer) error {
	type result struct {
		index    int
		item     batchItem
		row      []string
		reused   bool
		err      error
		warnings []string
	}
	m := &p.manifest
	tasks := make(chan int)
	done := make(chan result)
	var workers sync.WaitGroup
	items := slices.Clone(m.Items)
	for range min(jobs, len(items)) {
		workers.Go(func() {
			for i := range tasks {
				x := items[i]
				r, used, err := buildCase(dir, p.configs[i], &x, m.Outputs)
				var row []string
				if err == nil {
					row = r.Row(x.Scenario, x.Case, x.Path)
				}
				done <- result{i, x, row, used, err, r.Warnings}
			}
		})
	}
	go func() {
		for i := range items {
			tasks <- i
		}
		close(tasks)
		workers.Wait()
		close(done)
	}()
	rows := make([][]string, len(items))
	var failed, reused int
	var checkpoint error
	for res := range done {
		x := res.item
		x.State, x.Error = "complete", ""
		if res.err != nil {
			failed++
			x.State, x.Error = "failed", res.err.Error()
			fmt.Fprintln(diag, x.Path, res.err)
		} else if res.reused {
			reused++
		}
		for _, msg := range res.warnings {
			fmt.Fprintln(diag, x.Path, msg)
		}
		m.Items[res.index] = x
		rows[res.index] = res.row
		if checkpoint == nil && items[res.index] != x {
			checkpoint = export.WriteJSON(filepath.Join(dir, "manifest.json"), true, m)
		}
	}
	if checkpoint != nil {
		return checkpoint
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d cases failed (see manifest.json)", failed, len(items))
	}
	if err := export.WriteFile(filepath.Join(dir, "summary.csv"), true, func(w io.Writer) error { return analysis.WriteSummary(w, rows) }); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "%d cases, %d generated, %d reused\n", len(items), len(items)-reused, reused)
	return err
}
