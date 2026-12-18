package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type report struct {
	Generator string            `json:"generator"`
	Format    string            `json:"format"`
	Hash      string            `json:"sha256"`
	Parts     map[string]string `json:"digests"`
	Config    config            `json:"config"`
	Size      dimensions        `json:"size"`
	Source    string            `json:"statistics_source"`
	Stats     statistics        `json:"statistics"`
	Warnings  []string          `json:"warnings"`
}

func (d document) analyze() (report, error) {
	w := d.Workload
	// Both the generator and the loader check v4 and v5 before returning a document.
	stats := w.Stats
	var err error
	if w.Format == formatV3 {
		stats, err = w.checkedStats()
		if err != nil {
			return report{}, err
		}
	}
	r := report{Generator: d.Generator, Format: w.Format, Hash: d.Hash, Config: w.Config, Size: w.Size, Stats: stats, Source: "recomputed_with_recorded_generation_counters_and_fit_estimates", Warnings: []string{}}
	if !checkedFormat(w.Format) {
		r.Source = "legacy_recorded"
	}
	if f := stats.Report.Fit; f != nil && !f.WithinTolerance {
		r.Warnings = append(r.Warnings, "observed coverage outside tolerance")
	}
	if o := stats.Report.Origins; o != nil && o.Target > o.Professional {
		r.Warnings = append(r.Warnings, fmt.Sprintf("professional roots limited by eligible slots: %d of %d", o.Professional, o.Target))
	}
	r.Parts, err = d.fingerprints()
	return r, err
}

// Use the frozen order of the records. Projection columns never include
// a quality value in supply or a target in the request clock.
func (d document) fingerprints() (map[string]string, error) {
	w := d.Workload
	parts := map[string]string{}
	for key, data := range map[string]any{"config": w.Config, "workflow": w.Capabilities, "quality_changes": w.Changes} {
		sum, err := digest(data)
		if err != nil {
			return nil, err
		}
		parts[key] = sum
	}
	if w.Format == currentFormat {
		h := sha256.New()
		enc := json.NewEncoder(h)
		for _, a := range w.Agents {
			for _, s := range a.Services {
				if err := enc.Encode([3]int{a.ID, s.Capability, len(s.CIs)}); err != nil {
					return nil, err
				}
			}
		}
		var published []float64
		for _, x := range w.Lifecycle {
			if x.Logit != nil {
				published = append(published, *x.Logit)
				x.Logit = nil
			}
			if err := enc.Encode(x); err != nil {
				return nil, err
			}
		}
		parts["ci_lifecycle"] = fmt.Sprintf("%x", h.Sum(nil))
		sums, err := digest(published)
		if err != nil {
			return nil, err
		}
		parts["quality_published"] = sums
	}
	for _, part := range []string{"topology", "supply", "quality_initial", "quality_factors", "root_schedule", "root_targets", "replay"} {
		h := sha256.New()
		enc := json.NewEncoder(h)
		switch part {
		case "replay":
			// Only the document checksum is metadata in the init record.
			d.Hash = ""
			if err := d.export(h, false); err != nil {
				return nil, err
			}
		case "root_schedule":
			for _, x := range w.Requests {
				if err := enc.Encode([3]int64{int64(x.Agent), int64(x.Sequence), x.At}); err != nil {
					return nil, err
				}
			}
		case "root_targets":
			// Group by requester so a change of clock alone cannot change the targets.
			targets := make([][]int, len(w.Agents))
			for j, x := range w.Requests {
				targets[x.Agent] = append(targets[x.Agent], j)
			}
			for i, ids := range targets {
				for seq, index := range ids {
					x := w.Requests[index]
					row := []any{i, seq, x.Capability}
					if x.Origin != "" {
						row = append(row, x.Origin)
					}
					if err := enc.Encode(row); err != nil {
						return nil, err
					}
				}
			}
		default:
			if part == "quality_factors" && len(w.Analysis.Agents) != len(w.Agents) {
				continue
			}
			for i, a := range w.Agents {
				if part == "topology" {
					if err := enc.Encode([]any{i, a.Community, a.Contacts}); err != nil {
						return nil, err
					}
					continue
				}
				for j, s := range a.Services {
					row := []any{i, s.Capability}
					switch part {
					case "quality_initial":
						if w.Format == currentFormat {
							row = append(row, s.CIs)
						} else {
							row = append(row, s.LegacyLogit)
						}
					case "quality_factors":
						if len(w.Analysis.Agents[i].Factors) != len(a.Services) {
							return nil, fmt.Errorf("missing quality factors on agent %d", i)
						}
						row = append(row, w.Analysis.Agents[i].Factors[j])
					}
					if err := enc.Encode(row); err != nil {
						return nil, err
					}
				}
			}
		}
		parts[part] = fmt.Sprintf("%x", h.Sum(nil))
	}
	return parts, nil
}

func loadReport(path string) (report, error) {
	var d document
	if err := d.load(path); err != nil {
		return report{}, fmt.Errorf("%s: %w", path, err)
	}
	return d.analyze()
}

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
		return writeFile(dest, false, f)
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
				if err := writeSummary(&computed, rows); err != nil {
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
			return write(func(w io.Writer) error { return writeSummary(w, rows) })
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		*path = filepath.Join(*dir, "workload.json")
	}
	r, err := loadReport(*path)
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
		ref, err := loadReport(against)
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

const personalColumns = ",core_limit,related_limit,exploration_limit,core_requests,core_miss,personal_related_requests,personal_related_miss,exploration_requests,exploration_miss,explicit_requests,explicit_miss,distinct_mean,groups_mean,top_share_mean"

func writeSummary(dst io.Writer, rows [][]string) error {
	w := csv.NewWriter(dst)
	header := "scenario,case,seed,agents,mode,seconds,capabilities,groups,communities,providers,requests,rate_mode,rate,degree,edges,changes,multiple,single,outside,no_external,outside_rate,local_requests,local_miss,related_requests,related_miss,other_requests,other_miss,requesters,repeats,first,linked,linked_rate,linked_requesters,entry_requests,used_entries,entries,dependency_total,coverage_within_tolerance,config_sha256,workload_sha256,replay_sha256,path"
	// Preserve the column layout of older batches. Mixed batches
	// include the most recent columns, with blank scope fields for older cases.
	const professional = ",primary_groups_per_community,professional_inputs,professional_common,professional_related,professional_multiple,professional_single,professional_outside,professional_no_external,professional_self,professional_composites,professional_fully_covered"

	const origins = ",target_professional,eligible_slots,professional_roots,any_roots,any_outside,root_inputs,root_inputs_self,root_inputs_outside,root_inputs_no_external,root_fully_covered"
	const continuity = ",any_stage_pairs,same_any_stage_group,professional_stage_pairs,same_professional_stage_group,target_pairs,same_target_group"
	base := strings.Count(header, ",") + 1
	throughProfessional := base + strings.Count(professional, ",")
	var extension string
	for _, row := range rows {
		if len(row) > throughProfessional+strings.Count(personalColumns+origins+continuity, ",") {
			extension = professional + personalColumns + origins + continuity + ",ci_initial,ci_parallel_pairs,ci_published,ci_withdrawn,ci_resumed,ci_retired,ci_final_active,ci_parallel_corr,ci_successor_corr"
			break
		}
		if len(row) > throughProfessional+strings.Count(personalColumns+origins, ",") {
			extension = professional + personalColumns + origins + continuity
			break
		}
		if len(row) > throughProfessional+strings.Count(personalColumns, ",") {
			extension = professional + personalColumns + origins
			break
		}
		if len(row) > throughProfessional {
			extension = professional + personalColumns
			continue
		}
		if extension == "" && row[base] != "0" {
			extension = professional
		}
	}
	header += extension
	columns := strings.Split(header, ",")
	if err := w.Write(columns); err != nil {
		return err
	}
	for _, row := range rows {
		if len(row) < len(columns) {
			row = append(row, make([]string, len(columns)-len(row))...)
			if strings.HasSuffix(extension, origins) {
				// Rows generated with professional_ratio=0 omit the new report.
				idx := func(name string) int { return slices.Index(columns, name) }
				row[idx("target_professional")] = "0"
				row[idx("professional_roots")] = "0"
				row[idx("any_roots")] = row[idx("requests")]
				row[idx("any_outside")] = row[idx("outside")]
			}
		}
		if err := w.Write(row[:len(columns)]); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func (r report) row(x batchItem) []string {
	c, z, s, m := r.Config, r.Size, r.Stats, r.Stats.Report
	b := m.Business
	var fields []string
	add := func(values ...any) {
		for _, v := range values {
			fields = append(fields, fmt.Sprint(v))
		}
	}
	add(x.Scenario, x.Case, c.Seed, c.Agents, c.Scale.Mode, c.Duration, z.Capabilities, z.Groups, z.Communities, z.Providers, s.Roots, c.Demand.Mode, c.Demand.Rate, m.Degree, s.Edges, s.Changes, s.Multiple, s.Single, s.Outside, s.NoExternal)
	if s.Roots == 0 {
		add("")
	} else {
		add(float64(s.Outside) / float64(s.Roots))
	}
	for _, k := range []string{"local", "related", "other"} {
		v := m.ByCategory[k]
		add(v.Multiple+v.Single+v.Outside+v.NoExternal, v.Outside)
	}
	add(b.Requesters, b.Repeats, b.First, b.Linked)
	if b.LinkedRate == nil {
		add("")
	} else {
		add(*b.LinkedRate)
	}
	add(b.Participants, b.EntryRoots, b.UsedEntries, m.Entries, b.ReachSum)
	if m.Fit == nil {
		add("")
	} else {
		add(m.Fit.WithinTolerance)
	}
	add(r.Parts["config"], r.Hash, r.Parts["replay"], x.Path)
	p := m.Professional
	add(c.Affinity.Primary, p.Inputs, p.Common, p.Related, p.Candidates.Multiple, p.Candidates.Single, p.Candidates.Outside, p.Candidates.NoExternal, p.Self, p.Composite, p.Full)
	if p := m.Personal; p != nil {
		add(c.Demand.Scope[0], c.Demand.Scope[1], c.Demand.Scope[2])
		for _, k := range []string{"core", "related", "exploration", "explicit"} {
			v := p.ByKind[k]
			add(v.Multiple+v.Single+v.Outside+v.NoExternal, v.Outside)
		}
		if b.Distinct == nil {
			add("", "", "")
		} else {
			add(b.Distinct.Mean, b.Groups.Mean, b.TopShare.Mean)
		}
	}
	if o := m.Origins; o != nil {
		if m.Personal == nil {
			fields = append(fields, make([]string, strings.Count(personalColumns, ","))...)
		}
		v := o.Inputs
		add(o.Target, o.Eligible, o.Professional, o.Any, o.AnyCandidates.Outside, v.Inputs, v.Self, v.Candidates.Outside, v.Candidates.NoExternal, v.Full)
	}
	if c := m.Continuity; c != nil {
		add(m.StagePairs, m.StageRepeats, c.ProfessionalPairs, c.ProfessionalRepeats, m.TargetPairs, m.TargetRepeats)
	}
	if v := m.CI; v != nil {
		add(v.Initial, v.Counts[1]+v.Counts[2], v.Published, v.Withdrawn, v.Resumed, v.Retired, v.Final)
		for _, x := range []*float64{v.Parallel, v.Successor} {
			if x == nil {
				add("")
			} else {
				add(*x)
			}
		}
	}
	return fields
}
