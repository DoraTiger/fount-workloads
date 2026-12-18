package analysis

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/export"
	"github.com/DoraTiger/fount-workloads/internal/workload"
)

type Report struct {
	Generator string              `json:"generator"`
	Format    string              `json:"format"`
	Hash      string              `json:"sha256"`
	Parts     map[string]string   `json:"digests"`
	Config    config.Config       `json:"config"`
	Size      config.Dimensions   `json:"size"`
	Source    string              `json:"statistics_source"`
	Stats     workload.Statistics `json:"statistics"`
	Warnings  []string            `json:"warnings"`
}

func Analyze(d workload.Document) (Report, error) {
	w := d.Workload
	// Both the generator and the loader check v4 and v5 before returning a document.
	stats := w.Stats
	var err error
	if w.Format == workload.FormatV3 {
		stats, err = w.CheckedStats()
		if err != nil {
			return Report{}, err
		}
	}
	r := Report{Generator: d.Generator, Format: w.Format, Hash: d.Hash, Config: w.Config, Size: w.Size, Stats: stats, Source: "recomputed_with_recorded_generation_counters_and_fit_estimates", Warnings: []string{}}
	if !workload.CheckedFormat(w.Format) {
		r.Source = "legacy_recorded"
	}
	if f := stats.Report.Fit; f != nil && !f.WithinTolerance {
		r.Warnings = append(r.Warnings, "observed coverage outside tolerance")
	}
	if o := stats.Report.Origins; o != nil && o.Target > o.Professional {
		r.Warnings = append(r.Warnings, fmt.Sprintf("professional roots limited by eligible slots: %d of %d", o.Professional, o.Target))
	}
	r.Parts, err = Fingerprints(d)
	return r, err
}

// Use the frozen order of the records. Projection columns never include
// a quality value in supply or a target in the request clock.
func Fingerprints(d workload.Document) (map[string]string, error) {
	w := d.Workload
	parts := map[string]string{}
	for key, data := range map[string]any{"config": w.Config, "workflow": w.Capabilities, "quality_changes": w.Changes} {
		sum, err := workload.Digest(data)
		if err != nil {
			return nil, err
		}
		parts[key] = sum
	}
	if w.Format == workload.CurrentFormat {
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
		sums, err := workload.Digest(published)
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
			if err := export.Events(d, h, false); err != nil {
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
						if w.Format == workload.CurrentFormat {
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

func Load(path string) (Report, error) {
	var d workload.Document
	if err := d.Load(path); err != nil {
		return Report{}, fmt.Errorf("%s: %w", path, err)
	}
	return Analyze(d)
}
