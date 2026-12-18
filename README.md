# Fount Workloads

English · [简体中文](README_zh.md)

Fount Workloads is a Go command-line tool for generating reproducible workloads for networks of agents. It creates an initial topology, a graph of capability dependencies, and a schedule of service updates and requests. You can replay the same workload in different systems while each system handles discovery, provider selection, and downstream calls.

## Generate a workload

Build from the repository root with Go 1.25 or later. The defaults are embedded in the binary.

```sh
make build
./build/fount-workloads all -dir output/demo
./build/fount-workloads validate -dir output/demo
```

Without Make, run `go build -trimpath -o build/fount-workloads ./cmd/fount-workloads`. Use `make check` to check formatting, run `go vet`, and test with the race detector. `make clean` removes only the executable.

The default run schedules 12,000 root requests across 1,000 agents and 100 capabilities over 60 simulated seconds. Validation prints the workload checksum and the replay digest.

| File in `output/demo` | What to use it for |
|---|---|
| `config.yaml` | Edit the parameters for a new run. |
| `workload.json` | Save the complete workload, including the effective configuration, statistics, and checksum. |
| `input-events.jsonl` | Load the initial state and replay scheduled events in order. |

For a smaller example, [the eight-agent configuration](examples/market.yaml) defines the network edges and six capabilities explicitly. Market research and procurement review both depend on price analysis, which in turn depends on quotes.

```sh
./build/fount-workloads all -config examples/market.yaml -dir output/eight -deploy-dir output/eight/deployment
./build/fount-workloads analyze -dir output/eight -out output/eight/analysis.json
```

## Customize the schedule

```sh
./build/fount-workloads init -dir output/custom
# Edit output/custom/config.yaml before continuing.
./build/fount-workloads generate -dir output/custom
./build/fount-workloads events -dir output/custom
./build/fount-workloads events -dir output/custom -roots-only -events output/custom/roots.jsonl
```

Use `-config`, `-workload`, and `-events` to set individual file paths. The `all` command reuses an existing configuration. To replace generated files, use `-force`. Running `init -force` resets the configuration to the defaults.

To try a different scale, save the following as `custom.yaml` and run `./build/fount-workloads all -config custom.yaml -dir output/network`. Omitted fields inherit the [defaults](internal/config/defaults.yaml).

```yaml
version: 1
seed: 42
agents: 32
duration_seconds: 30
demand:
  rate_mode: per_agent
  requests_per_second: 2
  professional_ratio: 0.6
```

A `professional` request starts a composite capability on the originating agent. An `any` request asks for a capability through a local request handler. The generator preserves each agent's request times. If too few requests come from agents with composite capabilities, the CLI reports the shortfall and assigns the remaining requests to `any`.

## Replay events and export node files

The JSONL stream starts with `init`, `capability`, and `agent` records. Event times (`at_ns`) are nanoseconds from the start of the run. At equal timestamps, process instance changes first, then quality changes, then requests. The schedule supplies the parameters for computing each service's success probability. Your application samples outcomes and decides whether to accept a delivery.

Each provider starts with one to three instances of a given capability by default. An instance is identified by `agent`, `capability`, and `ci_id`. The [lifecycle example](examples/ci-lifecycle.yaml) shows how to publish, withdraw, resume, and retire an instance. The [coverage example](examples/coverage.yaml) adjusts the distribution of initial candidate counts for `any` requests.

```sh
./build/fount-workloads deploy -dir output/demo
```

Map logical node IDs to hosts using `deployment/topology.json`. Give each node its own `nodes/000000/config.json` with its initial contacts and services. Schedule requests from either the per-node `requests.jsonl` files or the global stream. Using both duplicates requests. Keep the global stream for instance and quality changes. Deployment always requires a new directory, even with `-force`.

## Generate a batch

```sh
./build/fount-workloads batch -config examples/batch.yaml -dir output/batch -dry-run
./build/fount-workloads batch -config examples/batch.yaml -dir output/batch -jobs 2
./build/fount-workloads validate -dir output/batch
./build/fount-workloads batch -config output/batch/batch.yaml -dir output/batch -resume
```

The [batch example](examples/batch.yaml) generates 12 workloads with two network sizes, three seeds, and two quality settings. Check `manifest.json` for the status of each case and `summary.csv` for the results. The [small-network plan](examples/small-markets.yaml) also exports per-node files for 16, 32, and 64 agents.

Resume with the same binary and unchanged batch files. To compare replay inputs, run `./build/fount-workloads validate -workload A.json -against B.json`. Version 0.5.0 writes `fount-next/v5` and reads v1–v4 workloads for validation and event export.

[Configuration and file formats (Chinese)](docs/configuration_zh.md) · [MIT license](LICENSE)
