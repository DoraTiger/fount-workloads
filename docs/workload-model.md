# Workload model

English · [简体中文](workload-model_zh.md)

The workload specifies service dependencies, suppliers and each node’s requests separately. The same node can publish a version and issue a root request.

## Capability graph and supply

Graph generation starts with the configured number of source capabilities (`graph.roots`). Each starts a separate tree. `graph.capabilities` sets the number of distinct capabilities, `graph.depth` the longest dependency path in edges, and `graph.branches` the maximum number of direct dependencies per capability. Edges connect successive layers. A capability can require multiple downstream capabilities, and `graph.shared_downstream` allows parents from the same or different trees to share a downstream capability. Disabling sharing preserves the independent trees.

For each capability, the generator draws the requested number of distinct providers from the eligible nodes. To save the resulting dependency graph and provider IDs, run `python generate_param.py resolved.yaml --from-file params.yaml`. Each selected provider publishes a version. A dependency identifies the capability to call. The executing node chooses who supplies it.

## Root demand

A root request starts an execution and can address a source, internal or leaf capability. Each node has its own request targets and relative weights. A target list selects capabilities explicitly; a count draws a distinct set for that node. Individual nodes can override the common settings. The demand draw is independent of provider placement, so changing who offers a capability preserves which nodes request it.

In graph mode, `seconds` sets the request window. Each node issues `tps × seconds` root requests over that window. The generator divides the requests in proportion to the target weights, rounding each share down and assigning the remaining requests to the largest fractional remainders. It breaks ties with the node’s seeded random stream. The expanded YAML gives a shuffled request cycle that reproduces those counts over the window. Nodes make any calls required by dependencies during execution.

## Provider quality

Each provider has a seeded standard-normal factor shared across its capabilities and a separate residual for each capability. For loading `w`, the capability factor is `w × shared + sqrt(1 − w²) × residual`. The generator scales it by `scale_bp`, adds `mean_bp`, rounds, and clips to the probability range in basis points. A version publication can specify its own `quality_bp`.

### Reading a version's quality

Quality is a nominal probability of successful execution, expressed in basis points (100 basis points = 1 percentage point). In `corpus.json`, a node's `base_bp` describes the provider, and its `quality_bp` map gives a derived value for each capability. A publication's `quality_bp` gives the starting probability for that exact version. When a recipe omits a version quality, the generator fills it from the capability profile.

An explicit `quality_bp` on a publication takes precedence over the capability default. In `quality_changes`, `at_ns` gives the time in nanoseconds when an offset takes effect. Add the latest applicable `delta_bp` for the capability to the version’s initial quality. For example, a starting quality of 9000 basis points and an offset of −300 give 8700 basis points, or 87%.

### Dataset seed

The generator draws values from the configured seed. Catalogue mode uses separate random streams for each caller’s requests. It also draws the shared provider factor and each capability’s residual independently. The exported `node.json` includes the dataset seed.

## Workload files

`corpus.json` contains the dependency graph, quality profiles, version events and per-node root requests. `network.json` records initial peer links and behavior assignments. The `behaviors` mode also writes `roles.json` to identify its target markets and participants.

See the [configuration guide](configuration.md) for parameter syntax and the [examples by mode](reference-inputs.md) for runnable configurations.

Run `python generate_transaction.py` on the workload directory to export per-node inputs. Each node reads its settings from `node.json` and its ordered events from `events.jsonl`. The combined stream groups events by node ID and keeps their local order. [Quick start](../README.md#quick-start)
