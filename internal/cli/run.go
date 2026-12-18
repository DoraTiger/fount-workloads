package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/export"
	"github.com/DoraTiger/fount-workloads/internal/workload"
)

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

func Run(args []string, out, diag io.Writer) error {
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
		_, err := fmt.Fprintf(out, "fount-workloads %s (%s/%s), %s\n", workload.Version, runtime.GOOS, runtime.GOARCH, workload.CurrentFormat)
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
		if err := export.WriteFile(cfg, cmd == "init" && *force, func(w io.Writer) error { _, e := w.Write(config.Defaults()); return e }); err != nil {
			return err
		}
		fmt.Fprintln(out, cfg)
		if cmd == "init" {
			return nil
		}
	}
	var doc workload.Document
	if cmd == "events" || cmd == "deploy" {
		if err := doc.Load(path); err != nil {
			return fmt.Errorf("load %s: %w", path, err)
		}
	} else {
		data, err := os.ReadFile(cfg)
		if err != nil {
			return err
		}
		c, err := config.Read(data)
		if err != nil {
			return fmt.Errorf("%s: %w", cfg, err)
		}
		doc, err = workload.Generate(c)
		if err != nil {
			return err
		}
		w := doc.Workload
		if err := export.WriteJSON(path, *force, doc); err != nil {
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
		if err := export.Deploy(doc, deployment); err != nil {
			return err
		}
		fmt.Fprintln(out, deployment)
		if cmd == "deploy" {
			return nil
		}
	}
	if err := export.WriteFile(events, *force, func(dst io.Writer) error { return export.Events(doc, dst, roots) }); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, events)
	return err
}
