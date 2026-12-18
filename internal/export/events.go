package export

import (
	"encoding/json"
	"io"
	"math"

	"github.com/DoraTiger/fount-workloads/internal/workload"
)

func Events(d workload.Document, dst io.Writer, roots bool) error {
	enc := json.NewEncoder(dst)
	w := d.Workload
	if !roots {
		if err := enc.Encode(map[string]any{"kind": "init", "format": w.Format, "sha256": d.Hash, "duration_ns": w.Config.Duration * workload.Second, "seed": w.Config.Seed, "agents": len(w.Agents), "capabilities": len(w.Capabilities), "outcome": "bernoulli"}); err != nil {
			return err
		}
		for _, c := range w.Capabilities {
			if err := enc.Encode(struct {
				Kind string `json:"kind"`
				workload.Capability
			}{"capability", c}); err != nil {
				return err
			}
		}
		for _, a := range w.Agents {
			if err := enc.Encode(struct {
				Kind string `json:"kind"`
				workload.Agent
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
					workload.Change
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
		if err := EncodeRoot(enc, r); err != nil {
			return err
		}
	}
	return emitUntil(math.MaxInt64)
}

func EncodeRoot(enc *json.Encoder, r workload.Request) error {
	return enc.Encode(struct {
		Kind string `json:"kind" yaml:"kind"`
		workload.Request
	}{"request", r})
}
