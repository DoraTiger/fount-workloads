package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DoraTiger/fount-workloads/internal/analysis"
	"github.com/DoraTiger/fount-workloads/internal/export"
)

func inspect(cmd string, args []string, out, diag io.Writer) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(diag)
	dir := fs.String("dir", "output", "workload or batch directory")
	path := fs.String("workload", "", "single workload JSON")
	var dest, against, same string
	if cmd == "analyze" {
		fs.StringVar(&dest, "out", "", "new JSON or batch CSV file (default stdout)")
	} else {
		fs.StringVar(&against, "against", "", "reference workload JSON")
		fs.StringVar(&same, "same", "", "comma-separated components (default replay)")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || same != "" && against == "" {
		return errors.New("unexpected arguments or -same without -against")
	}
	write := func(f func(io.Writer) error) error {
		if dest == "" {
			return f(out)
		}
		return export.WriteFile(dest, false, f)
	}
	if *path == "" {
		_, err := os.Stat(filepath.Join(*dir, "manifest.json"))
		if err == nil {
			if against != "" {
				return errors.New("-against requires a single workload")
			}
			rows, err := inspectBatch(*dir, diag)
			if err != nil {
				return err
			}
			if cmd == "validate" {
				var computed bytes.Buffer
				if err := analysis.WriteSummary(&computed, rows); err != nil {
					return err
				}
				saved, err := os.ReadFile(filepath.Join(*dir, "summary.csv"))
				if err != nil {
					return err
				}
				if !bytes.Equal(saved, computed.Bytes()) {
					return errors.New("summary.csv disagrees with frozen inputs")
				}
				_, err = fmt.Fprintf(out, "valid: %d cases\n", len(rows))
				return err
			}
			return write(func(w io.Writer) error { return analysis.WriteSummary(w, rows) })
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		*path = filepath.Join(*dir, "workload.json")
	}
	r, err := analysis.Load(*path)
	if err != nil {
		return err
	}
	if cmd == "analyze" {
		return write(func(dst io.Writer) error { return json.NewEncoder(dst).Encode(r) })
	}
	for _, msg := range r.Warnings {
		fmt.Fprintln(diag, msg)
	}
	if against != "" {
		ref, err := analysis.Load(against)
		if err != nil {
			return err
		}
		if same == "" {
			same = "replay"
		}
		for _, k := range strings.Split(same, ",") {
			k = strings.TrimSpace(k)
			if k == "workload" {
				if r.Hash != ref.Hash {
					return fmt.Errorf("different workload: %s vs %s", r.Hash, ref.Hash)
				}
				continue
			}
			if r.Parts[k] == "" || ref.Parts[k] == "" {
				return fmt.Errorf("unknown or unavailable component %q", k)
			}
			if r.Parts[k] != ref.Parts[k] {
				return fmt.Errorf("different %s: %s vs %s", k, r.Parts[k], ref.Parts[k])
			}
		}
	}
	_, err = fmt.Fprintf(out, "valid: %s sha256=%s replay=%s\n", r.Format, r.Hash, r.Parts["replay"])
	return err
}
