package analysis

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
)

const personalColumns = ",core_limit,related_limit,exploration_limit,core_requests,core_miss,personal_related_requests,personal_related_miss,exploration_requests,exploration_miss,explicit_requests,explicit_miss,distinct_mean,groups_mean,top_share_mean"

func WriteSummary(dst io.Writer, rows [][]string) error {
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

func (r Report) Row(scenario string, index int, path string) []string {
	c, z, s, m := r.Config, r.Size, r.Stats, r.Stats.Report
	b := m.Business
	var fields []string
	add := func(values ...any) {
		for _, v := range values {
			fields = append(fields, fmt.Sprint(v))
		}
	}
	add(scenario, index, c.Seed, c.Agents, c.Scale.Mode, c.Duration, z.Capabilities, z.Groups, z.Communities, z.Providers, s.Roots, c.Demand.Mode, c.Demand.Rate, m.Degree, s.Edges, s.Changes, s.Multiple, s.Single, s.Outside, s.NoExternal)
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
	add(r.Parts["config"], r.Hash, r.Parts["replay"], path)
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
