package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/DoraTiger/fount-workloads/internal/config"
	"github.com/DoraTiger/fount-workloads/internal/workload"

	"go.yaml.in/yaml/v3"
)

type seedRange struct {
	Start uint64 `yaml:"start"`
	Count int    `yaml:"count"`
}
type scenarioSpec struct {
	Name     string         `yaml:"name"`
	Override map[string]any `yaml:"override,omitempty"`
}
type batchSpec struct {
	Version   int              `yaml:"version"`
	Name      string           `yaml:"name"`
	Base      string           `yaml:"base,omitempty"`
	Seeds     seedRange        `yaml:"seeds"`
	Scenarios []scenarioSpec   `yaml:"scenarios"`
	Matrix    map[string][]any `yaml:"matrix,omitempty"`
	Outputs   []string         `yaml:"outputs,omitempty"`
}

type plan struct {
	spec     batchSpec
	base     []byte
	configs  []config.Config
	manifest manifest
}

var scenarioName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// Merge only the two levels in a workload config. Arrays replace whole
// fields, so an explicit zero, false, or empty list survives the overlay.
func merge(base, over map[string]any) map[string]any {
	dst := maps.Clone(base)
	for k, v := range over {
		if sub, ok := v.(map[string]any); ok {
			fields := map[string]any{}
			if old, ok := dst[k].(map[string]any); ok {
				maps.Copy(fields, old)
			}
			maps.Copy(fields, sub)
			dst[k] = fields
		} else {
			dst[k] = v
		}
	}
	return dst
}

func batchPlan(path string) (*plan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p := new(plan)
	s := &p.spec
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(s); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF || s.Version != 1 || s.Seeds.Count < 1 || uint64(s.Seeds.Count-1) > math.MaxUint64-s.Seeds.Start {
		return nil, errors.New("batch requires one version 1 document and a valid seeds.start/count range")
	}
	if s.Name == "" {
		s.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if s.Scenarios == nil {
		s.Scenarios = []scenarioSpec{{Name: "default"}}
	}
	if len(s.Scenarios) == 0 {
		return nil, errors.New("empty scenarios")
	}
	for i, v := range s.Outputs {
		if (v != "events" && v != "analysis" && v != "deploy") || slices.Contains(s.Outputs[:i], v) {
			return nil, fmt.Errorf("unknown or duplicate output %q", v)
		}
	}
	slices.Sort(s.Outputs)
	base := map[string]any{"version": 1}
	if s.Base != "" {
		file := s.Base
		if !filepath.IsAbs(file) {
			file = filepath.Join(filepath.Dir(path), file)
		}
		p.base, err = os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		cfg, err := config.Read(p.base)
		if err != nil {
			return nil, fmt.Errorf("base: %w", err)
		}
		if cfg.Version != 1 {
			return nil, errors.New("base requires version 1")
		}
		if err = yaml.Unmarshal(p.base, &base); err != nil {
			return nil, err
		}
		s.Base = "base.yaml"
	}
	p.manifest = manifest{Version: 1, Name: s.Name, Generator: workload.Version, Format: workload.CurrentFormat, Outputs: s.Outputs}
	axes := slices.Sorted(maps.Keys(s.Matrix))
	for _, k := range axes {
		if len(s.Matrix[k]) == 0 || k == "seed" || k == "version" || strings.Count(k, ".") > 1 {
			return nil, fmt.Errorf("invalid matrix axis %q", k)
		}
		if _, sub := s.Matrix[strings.Split(k, ".")[0]]; sub && strings.Contains(k, ".") {
			return nil, fmt.Errorf("overlapping axis %s", k)
		}
	}
	seen := map[string]bool{}
	for _, sc := range s.Scenarios {
		if !scenarioName.MatchString(sc.Name) || seen[sc.Name] {
			return nil, fmt.Errorf("invalid or duplicate scenario %q", sc.Name)
		}
		seen[sc.Name] = true
		if _, set := sc.Override["seed"]; set {
			return nil, errors.New("use seeds instead of a seed override")
		}
		if _, set := sc.Override["version"]; set {
			return nil, errors.New("version is not a scenario parameter")
		}
		index := 0
		var expand func(int, map[string]any) error
		expand = func(pos int, obj map[string]any) error {
			if pos < len(axes) {
				key := axes[pos]
				k, field, nested := strings.Cut(key, ".")
				for _, value := range s.Matrix[key] {
					if nested {
						value = map[string]any{field: value}
					}
					if err := expand(pos+1, merge(obj, map[string]any{k: value})); err != nil {
						return err
					}
				}
				return nil
			}
			index++
			data, err := yaml.Marshal(obj)
			if err != nil {
				return err
			}
			c, err := config.Read(data)
			if err != nil {
				return err
			}
			if err := workload.CheckLayout(c); err != nil {
				return err
			}
			for offset := range s.Seeds.Count {
				c.Seed = s.Seeds.Start + uint64(offset)
				sum, err := workload.Digest(c)
				if err != nil {
					return err
				}
				snapshot, err := config.EffectiveYAML(c)
				if err != nil {
					return err
				}
				p.configs = append(p.configs, c)
				p.manifest.Items = append(p.manifest.Items, batchItem{Scenario: sc.Name, Case: index, Seed: c.Seed, Agents: c.Agents, Path: casePath(sc.Name, index, c.Seed), Config: sum, ConfigFile: configFileHash(snapshot), State: "pending"})
			}
			return nil
		}
		if err := expand(0, merge(base, sc.Override)); err != nil {
			return nil, fmt.Errorf("%s case %d: %w", sc.Name, index, err)
		}
	}
	return p, nil
}
