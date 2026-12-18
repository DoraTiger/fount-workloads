package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
)

const currentFormat = "fount-next/v5"
const formatV4 = "fount-next/v4"
const formatV3 = "fount-next/v3"

var version = "0.5.0"

const usage = `Usage: fount-workloads COMMAND [flags]
  init       write an editable YAML configuration
  generate   read YAML and create a self-contained workload
  events     verify a workload and export the replay input as JSONL
  deploy     export topology.json and per-agent config and root files
  all        run all stages, reusing an existing configuration
  validate   verify a workload or batch [-against PATH [-same PART,...]]
  analyze    print analysis JSON or batch CSV [-out PATH]
  batch      expand -config PLAN into -dir DIR [-dry-run] [-resume] [-jobs N]
  version    print build and format versions
Flags: -dir output -config PATH -workload PATH -events PATH -roots-only -deploy-dir PATH -force
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "fount-workloads:", err)
		os.Exit(1)
	}
}

func run(args []string, out, diag io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprint(out, usage)
		return err
	}
	cmd := args[0]
	switch cmd {
	case "validate", "analyze":
		return inspect(cmd, args[1:], out, diag)
	case "batch":
		return batch(args[1:], out, diag)
	case "version", "--version":
		_, err := fmt.Fprintf(out, "fount-workloads %s (%s/%s), %s\n", version, runtime.GOOS, runtime.GOARCH, currentFormat)
		return err
	case "all", "init", "generate", "events", "deploy":
	default:
		return fmt.Errorf("unknown command %q, see help", cmd)
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(diag)
	dir := fs.String("dir", "output", "base directory for default paths")
	force := fs.Bool("force", false, "replace output files (all always preserves an existing config)")
	var cfg, path, events string
	var roots bool
	var deployment string
	if cmd == "all" || cmd == "deploy" {
		fs.StringVar(&deployment, "deploy-dir", "", "new deployment directory (deploy: DIR/deployment, all: optional)")
	}

	if cmd != "events" && cmd != "deploy" {
		fs.StringVar(&cfg, "config", "", "configuration path (config.yaml)")
	}
	if cmd != "init" {
		fs.StringVar(&path, "workload", "", "workload path (workload.json)")
	}
	if cmd == "events" || cmd == "all" {
		fs.StringVar(&events, "events", "", "event stream path (input-events.jsonl)")
		fs.BoolVar(&roots, "roots-only", false, "export only root request records")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	explicitConfig := cfg != ""
	if !explicitConfig {
		cfg = filepath.Join(*dir, "config.yaml")
	}
	if path == "" {
		path = filepath.Join(*dir, "workload.json")
	}
	if events == "" {
		events = filepath.Join(*dir, "input-events.jsonl")
	}
	if cmd == "deploy" && deployment == "" {
		deployment = filepath.Join(*dir, "deployment")
	}
	files := []string{}
	if deployment != "" {
		if _, err := os.Lstat(deployment); err == nil {
			return fmt.Errorf("deployment directory %s already exists: %w", deployment, os.ErrExist)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		files = append(files, deployment)
	}
	if cmd != "events" && cmd != "deploy" {
		files = append(files, cfg)
	}
	if cmd != "init" {
		files = append(files, path)
	}
	if cmd == "events" || cmd == "all" {
		files = append(files, events)
	}
	for i, f := range files {
		full, err := filepath.Abs(f)
		if err != nil {
			return err
		}
		files[i] = full
		for _, prev := range files[:i] {
			same := prev == full
			if !same {
				a, errA := os.Stat(prev)
				b, errB := os.Stat(full)
				same = errA == nil && errB == nil && os.SameFile(a, b)
			}
			if same {
				return fmt.Errorf("paths must be distinct: %s", f)
			}
		}
	}
	if cmd == "all" && !*force {
		for _, path := range []string{path, events} {
			if _, err := os.Lstat(path); err == nil {
				return fmt.Errorf("%s already exists (use -force to replace): %w", path, os.ErrExist)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	_, err := os.Stat(cfg)
	if cmd == "init" || cmd == "all" && errors.Is(err, os.ErrNotExist) {
		if cmd == "all" && explicitConfig {
			return fmt.Errorf("explicit config: %w", err)
		}
		if err := writeFile(cfg, cmd == "init" && *force, func(w io.Writer) error { _, e := w.Write(defaults); return e }); err != nil {
			return err
		}
		fmt.Fprintln(out, cfg)
		if cmd == "init" {
			return nil
		}
	}
	var doc document
	if cmd == "events" || cmd == "deploy" {
		if err := doc.load(path); err != nil {
			return fmt.Errorf("load %s: %w", path, err)
		}
	} else {
		data, err := os.ReadFile(cfg)
		if err != nil {
			return err
		}
		c, err := readConfig(data)
		if err != nil {
			return fmt.Errorf("%s: %w", cfg, err)
		}
		doc, err = generateDocument(c)
		if err != nil {
			return err
		}
		w := doc.Workload
		if err := writeJSON(path, *force, doc); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s (%d agents, %d requests, %d quality changes, %d CI events)\n", path, c.Agents, len(w.Requests), len(w.Changes), len(w.Lifecycle))
		if o := w.Stats.Report.Origins; o != nil {
			fmt.Fprintf(out, "roots: professional %d (target %d, eligible %d), Any %d\n", o.Professional, o.Target, o.Eligible, o.Any)
		}
		if fit := w.Stats.Report.Fit; fit != nil {
			fmt.Fprintf(out, "coverage: expected %.5f, actual %.5f, within tolerance %t\n", fit.Expected, fit.Actual, fit.WithinTolerance)
		}
		if cmd == "generate" {
			return nil
		}
	}
	if deployment != "" {
		if err := doc.deploy(deployment); err != nil {
			return err
		}
		fmt.Fprintln(out, deployment)
		if cmd == "deploy" {
			return nil
		}
	}
	if err := writeFile(events, *force, func(dst io.Writer) error { return doc.export(dst, roots) }); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, events)
	return err
}

// Publish only after a complete write. Link provides exclusive creation
// even when another process races us to the destination.
func writeFile(path string, force bool, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".fount-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	b := bufio.NewWriter(f)
	err = write(b)
	if err == nil {
		err = b.Flush()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if force {
		return os.Rename(f.Name(), path)
	}
	if err = os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists (use -force to replace): %w", path, err)
	}
	return err
}

type document struct {
	Generator string    `json:"generator"`
	Hash      string    `json:"sha256"`
	Workload  *workload `json:"workload"`
}

func generateDocument(c config) (document, error) {
	w, err := generate(c)
	if err != nil {
		return document{}, err
	}
	if _, err := w.checkedStats(); err != nil {
		return document{}, err
	}
	sum, err := digest(w)
	return document{Generator: version, Hash: sum, Workload: w}, err
}

func digest(w any) (string, error) {
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(w); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func checkedFormat(format string) bool {
	return format == formatV3 || format == formatV4 || format == currentFormat
}

func (d *document) load(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(d); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("unexpected data after workload")
	}
	w := d.Workload
	if w == nil || w.Format != "fount-next/v1" && w.Format != "fount-next/v2" && !checkedFormat(w.Format) {
		return errors.New("unsupported workload format")
	}
	hash, err := digest(w)
	if !checkedFormat(w.Format) {
		// New config and analysis fields would change older digests. Verify
		// the original compact object (with its historical field order).
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		var old struct{ Workload json.RawMessage }
		if err := json.NewDecoder(f).Decode(&old); err != nil {
			return err
		}
		var raw bytes.Buffer
		if err := json.Compact(&raw, old.Workload); err != nil {
			return err
		}
		raw.WriteByte('\n')
		hash = fmt.Sprintf("%x", sha256.Sum256(raw.Bytes()))
	}
	if err != nil {
		return err
	}
	if hash != d.Hash {
		return errors.New("workload checksum mismatch")
	}
	if err := w.validate(); err != nil {
		return err
	}
	if w.Format != formatV3 && checkedFormat(w.Format) {
		_, err = w.checkedStats()
	}
	return err
}

func (d document) export(dst io.Writer, roots bool) error {
	enc := json.NewEncoder(dst)
	w := d.Workload
	if !roots {
		if err := enc.Encode(map[string]any{"kind": "init", "format": w.Format, "sha256": d.Hash, "duration_ns": w.Config.Duration * second, "seed": w.Config.Seed, "agents": len(w.Agents), "capabilities": len(w.Capabilities), "outcome": "bernoulli"}); err != nil {
			return err
		}
		for _, c := range w.Capabilities {
			if err := enc.Encode(struct {
				Kind string `json:"kind"`
				capability
			}{"capability", c}); err != nil {
				return err
			}
		}
		for _, a := range w.Agents {
			if err := enc.Encode(struct {
				Kind string `json:"kind"`
				agent
			}{"agent", a}); err != nil {
				return err
			}
		}
	}
	lifecycle, changes := w.Lifecycle, w.Changes
	if roots {
		lifecycle = nil
		changes = nil
	}
	emitUntil := func(at int64) error {
		for len(lifecycle) > 0 && lifecycle[0].At <= at || len(changes) > 0 && changes[0].At <= at {
			if len(lifecycle) > 0 && (len(changes) == 0 || lifecycle[0].At <= changes[0].At) {
				if err := enc.Encode(lifecycle[0]); err != nil {
					return err
				}
				lifecycle = lifecycle[1:]
			} else {
				if err := enc.Encode(struct {
					Kind string `json:"kind"`
					change
				}{"quality_change", changes[0]}); err != nil {
					return err
				}
				changes = changes[1:]
			}
		}
		return nil
	}
	for _, r := range w.Requests {
		if err := emitUntil(r.At); err != nil {
			return err
		}
		if err := encodeRoot(enc, r); err != nil {
			return err
		}
	}
	return emitUntil(math.MaxInt64)
}
