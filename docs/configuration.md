# Workload configuration

English · [简体中文](configuration_zh.md)

## Step 1. Choose or generate the parameters

Choose an example from the table. Run it as supplied, or copy its YAML and edit the fields in the last column.

| What you want to change | Example YAML | Fields to edit |
| --- | --- | --- |
| Shape of the dependency graph and each node’s request mix | [graph.yaml](../examples/graph.yaml) | `graph` sets the number of capabilities, dependency depth and suppliers. `requests` sets targets and weights per caller. |
| Provider positions and request targets within groups | [groups.yaml](../examples/groups.yaml) | `groups.provider_sets` sets positions, `groups.capabilities` defines capabilities and `groups.demand.phases` sets request targets. |
| Version releases and withdrawals | [market.yaml](../examples/market.yaml) | `market.first_release_seconds` sets the first update time. `cycle_seconds` and `overlap_seconds` set the update interval and overlap. |
| Honest, endorsement and random-report variants of one workload | [behavior.yaml](../examples/behavior.yaml) | Set `target_markets` to a list of market indices to change the targets. `report` controls random reporting. |
| Supply and demand in a service catalogue | [market.yaml](../examples/open-market/market.yaml), [document-market.yaml](../examples/open-market/document-market.yaml) | `services` describes dependencies and supply, `demand` controls requests and `malicious.share_bp` sets the malicious fraction. |

To start with your own graph, run `python generate_param.py` and edit `output/params.yaml`. Use `python generate_param.py --full params-full.yaml` to export all built-in settings with comments.

## Step 2. Edit assignments and generate the workload

Run the workload generator with the YAML from step 1. For example, `python generate_workload.py examples/graph.yaml output/graph` writes node events to `output/graph/corpus.json` and the network to `output/graph/network.json`. With no arguments, `python generate_workload.py` reads `output/params.yaml` if present and writes the workload in `output/`. Use `--set key=value` to change a setting for one run.

To name a supplier or edit an individual request, use one of the detailed recipes below, or expand your own rules before generating the JSON files.

| What you want to edit | Example YAML | What to change |
| --- | --- | --- |
| Which nodes supply a capability and what a caller requests in a cycle | [services.yaml](../examples/services.yaml) | Edit `services.<name>.providers` or `demand[].cycle`. |
| Individual requests, releases or network settings | [explicit.yaml](../examples/explicit/explicit.yaml) | Edit events in [chain.yaml](../examples/explicit/chain.yaml) and neighbors or behavior in [chain-network.yaml](../examples/explicit/chain-network.yaml). Pass `explicit.yaml` to the generator. Keep all three files together when copying the example. |

To derive a detailed recipe from your own graph or group rules, expand the step 1 YAML. A graph expands to `services` and `demand`. Group rules expand to an explicit corpus and network. For example:

```sh
python generate_param.py output/resolved.yaml --from-file examples/graph.yaml
# Edit the provider lists or caller cycles in output/resolved.yaml.
python generate_workload.py output/resolved.yaml output/graph-edited
```

## Step 3. Export the events for each node

`python generate_transaction.py` reads the workload directory from step 2. For the edited graph, run `python generate_transaction.py output/graph-edited`. Each node has its own `node.json` and `events.jsonl` under `output/graph-edited/transactions/`.

If you edit the detailed YAML, generate the workload from that file and export the events again. If you edit the rules from which it was generated, expand them first. Add `--override` to any command whose output you want to replace.

## Document-market parameters

The [document-market example](../examples/open-market/document-market.md) uses the following top-level YAML settings. Pass `--set key=value` to `generate_workload.py` to override a setting for one run.

| Setting | What it controls |
| --- | --- |
| `nodes`, `tps`, `seconds` | Population, root requests per second per node and request window. Use `--set nodes=128` to scale the edge count and initial supplier counts relative to the recipe. |
| `seed`, `topology.edge_count`, `topology.skew` | The example draws a connected graph with 232 edges. Skew changes the sampling weights of potential neighbors. |
| `services.<name>.requires`, `contract`, `providers` | Set the immediate dependency, contract and supplier count. Each composite provider has a neighboring supplier for its input. |
| `placement` | The default, `coverage`, treats supplier counts as minima and adds neighboring offers for caller interests and dependencies. The examples specify `fixed`, which holds each count exactly and leaves root discovery to the caller. |
| `demand.max_interests`, `entry_weights`, `mean_session_seconds` | Each caller draws 1–3 entry points. Higher weights make an entry more likely to be included. At the start of each session the caller picks one of these entries and draws a session length using a four-second mean. |
| `demand.component_share`, `standalone_share` | Each request goes to a component of the active entry point with probability 0.25 or to the caller’s standalone leaf with probability 0.10. The rest go to the entry point itself. If the entry has no component, it receives the component requests too. |
| `quality.mean_bp`, `scale_bp`, `loading` | The mean and scale use basis points (100 basis points = 1 percentage point). `loading` weights the provider’s shared quality factor. An individual service can override this weight. |
| `versions.mean_interval_seconds`, `overlap_seconds` | Each supplier and capability draws its own release intervals (120 seconds on average). Zero disables new releases. The example withdraws the old version two seconds after publishing its successor. |
| `versions.declared_share`, `change_sd_bp` | Each release declares its predecessor with probability 0.6. Its quality is drawn around that supplier’s **initial** version quality with a standard deviation of 500 basis points, rounded and clipped to 0–10000. |
| `versions.ranking` | The default, `original`, uses initial quality as the baseline. With `alternating`, even generations use the quality at the opposite initial rank, averaged across ties, plus the original bounded perturbation. |
| `malicious.seed`, `share_bp`, `corrupt_output_bp`, `endorse_allies` | The role seed orders the nodes. The selected count is the population times `share_bp / 10000`, rounded down. Selected nodes receive an 80% corruption probability and an ally list in this example. |

### Supply, demand and scale

With `fixed` placement, set the contacts, demand preferences, supplier budgets and dependencies before placement. The seed gives an initial portfolio size for each node and overlap counts for capabilities with a common contract. The allocator first preserves both. If necessary it can exchange portfolio sizes between nodes. If the sampled distribution itself is infeasible, the allocator moves the fewest offers from the initial draw subject to the configured counts and dependency coverage. An incompatible topology and supplier budget produce a placement error.

Add or remove named capabilities and their dependencies in `services`. Use `demand.targets` to restrict direct requests, for example to `[document_index, field_extract]`. Omitting the list allows the full catalogue. A capability whose root demand stops can continue to serve a composite provider. A recipe can also specify changes during a run.

```yaml
changes:
  capabilities: {period_seconds: 20, reserve: 6, add: 1, remove: 1}
  demand:       {period_seconds: 15, reserve: "20%", add: 2, remove: 2}
  quality:      {period_seconds: 5, amount: "10%", delta_bp: 500}
```

| Setting | Population and effect |
| --- | --- |
| `capabilities` | Reserve six types that have never been offered. Every twenty seconds, introduce one from this reserve and permanently retire one previously live type. An empty reserve supplies no further additions. Retirement withdraws every version of the type and ends its root demand. Every live parent retains a supplier for its dependency. |
| `demand` | Reserve 20% of the allowed root types. Every fifteen seconds, start demand for two types and stop demand for two. Requests follow caller preferences over active, eligible targets. A short window can contain no requests for an eligible type. |
| `quality` | Every five seconds, draw 10% of the live supplier–capability pairs. Change their private success probabilities by an offset of up to 500 basis points (five percentage points) from nominal version quality. The offset persists until the pair is drawn again. A quality change produces no public release. |

Replacing a version preserves the root request sequence for its capability, including when the old version withdraws at the instant its successor appears. Retiring the entire type ends ordinary requests for it. To test a stale client that continues to request a retired type, keep those requests in an explicit event recipe.

A percentage in `reserve` uses the initial pool. The denominators for `add` and `remove` are the dormant and active pools at the start of the period. The denominator for `amount` is the number of live supplier–capability pairs at the tick. Percentages round down. Absolute counts are capped at the pool size. Omitting either direction leaves its count at zero. Ticks occur strictly before the end of the request window. Size the reserve for the longest run. This example needs five distinct introductions in 120 seconds (at 20, 40, 60, 80 and 100 seconds). Positive TPS requires a live root target with positive demand weight in every period. With private quality changes enabled, the initial quality stays fixed and successor qualities reserve room for the permitted offsets so every version's effective probability stays within 0–100%.

Changing `tps` changes the number of roots per node per second. Release and change periods use elapsed seconds. Extending `seconds` appends events and preserves the earlier time window. Resizing `nodes` scales a generated edge budget and each supplier count proportionately, rounded to integers with at least one supplier per type. The catalogue keeps the same types. An explicitly listed topology retains its edges. With `--set nodes=128 --set services.field_extract.providers=14`, the requested population has exactly 14 such suppliers. Use `generate_transaction.py` for node inputs or `generate_param.py --from-file` to inspect and edit a resolved schedule.

### Choosing a seed

The top-level `seed` controls draws for links, requests, providers, qualities and release times. Quote numeric seeds as strings, for example `seed: "42"`. To reproduce an allocation, record the configuration and the versions of the generator and solver.

`malicious.seed` determines the order of nodes for behavior assignment. `malicious.share_bp` determines how many nodes to select from the start of that list.

## How to read the YAML

YAML uses indentation to group settings. In a graph recipe the fields are nested as follows.

```text
nodes, seed              → node population and reproducible draws
graph
  capabilities           → how many distinct capabilities exist
  roots, depth, branches → how the capabilities depend on one another
  shared_downstream      → whether parents can reuse a downstream capability
  providers              → which nodes may supply each capability and how many do
tps, seconds             → request budget per node
requests
  capabilities, weights  → targets and shares within that budget
  by_node                → changes for a particular node
network                  → initial peer links and behavior assignments
```

`graph.capabilities` sets the size of the catalogue. `requests.capabilities` specifies which of those capabilities each caller requests, or how many to draw. With 12 capabilities, two targets per caller and eight requests, weights of 3 to 1 give six requests for the first target and two for the second. To override a field, use its full path, as in `--set graph.depth=3`. The command line takes precedence over the YAML, and the YAML takes precedence over the defaults.

## Part 1. Generation parameters

### Nodes and request volume

```yaml
nodes: 16
seed: s01
tps: 2
seconds: 4
```

Each of the 16 nodes issues eight root requests in this window. The seed makes graph construction, provider placement and per-node demand reproducible.

### Capability graph and supply

```yaml
graph:
  capabilities: 12
  depth: 3
  branches: 3
  roots: 2
  shared_downstream: true
  providers: 2
```

`capabilities` sets the total number of capabilities. `depth` is the longest root-to-leaf path in edges. `branches` limits the outgoing dependencies per capability. `roots` sets the number of capabilities with no incoming dependency edge. With `shared_downstream: false`, each root belongs to a separate tree. Setting `branches: 1` makes those trees independent chains. With sharing enabled, parents with spare child slots can link to the same capability in the following layer, including across trees.

Capability IDs run from `k000` through the last generated index. When reducing the capability count, update any explicit IDs in `requests.by_node` as well (the sample names `k007`).

The depth applies to the longest path across the graph. Individual chains may be shorter and a root may be isolated. A root request can target any configured capability, including an internal or leaf capability.

`providers` sets the number of suppliers per capability. To restrict placement, use `providers: {count: 2, pool: [p003, p007, p010]}`. With one supplier per capability, adjacent layers use alternating node pools so each dependency has a peer supplier.

### Root demand

```yaml
requests:
  capabilities: 2
  weights: [3, 1]
  by_node:
    p000: {capabilities: [k003, k007], weights: [1, 1]}
```

`capabilities` accepts either a count or an ordered list of capability IDs. With a count, the generator draws that many distinct targets for each node. A list names the targets directly. The default is two targets per node.

`weights` gives relative request shares in the same order as the list or draw. Here most nodes issue six requests to their first capability and two to their second. The built-in weights are `[3, 1]`. Set `weights: null` for equal shares. Fractional weights are accepted, and zero excludes a target from the schedule.

`by_node` overrides individual fields for named nodes. Other fields inherit the common settings. An explicit `by_node` mapping replaces the built-in exceptions; use `by_node: {}` to apply the common settings to every node. In this example `p000` issues four requests each to `k003` and `k007`. If a node uses a different number of targets, give it matching weights or use `weights: null` for equal shares.

The generator allocates whole requests over the configured window by largest remainder. With eight requests and weights `[7, 3]`, the counts are six and two. A small positive share can round to zero. The generator shuffles a repeatable cycle with these counts and writes it to the expanded YAML. Provider placement has its own random stream.

## Part 2. Expanded workload YAML

To inspect the exact edges, provider IDs and request cycles before generating events, run `python generate_param.py resolved.yaml --from-file params.yaml`. Run `python generate_workload.py resolved.yaml generated/resolved` to consume that recipe.

- `nodes` takes a count (IDs start at `p000`) or a list of names.
- In `services`, each key names a capability. Its optional `requires` accepts one identifier or a list of required downstream identifiers. A branching corpus uses `peer-events.v2` with a dependency list per capability. Single-downstream corpora retain the v1 scalar encoding.
- For `providers`, a list fixes the owners. Use `{count: 2, pool: [p001, p002, p003]}` to sample without replacement. Omitting the pool samples from all nodes. Each capability has a seed stream keyed by its name.
- Each `demand` entry selects `callers` with the same list or count syntax and supplies a `cycle` of root capability names. Each selected caller issues `tps × seconds` requests in cyclic order. A caller has one schedule.
- Each selected owner publishes one version at time zero. Optional `quality_bp` fixes its quality; otherwise `market.mean_bp`, `market.scale_bp` and the service's `loading` (default `market.loading`) determine it.
- The default network connects every pair of nodes. To build a sparse network, list links in `network.topology.edges` or set `edge_count` and `skew`. Every provider of a composite capability needs a neighbor for each dependency. The generator reports a placement error if this condition fails. A root request can still target a capability without a reachable supplier. Reusing the seed reproduces the placement.

## Part 3. Grouped capability families

Use `mode: groups` when a repeating placement pattern determines both who can supply a capability and which markets a node will visit. See the [group configuration](../examples/groups.yaml).

1. **Place the suppliers.** `groups.size` partitions the nodes. Each member anchors one market. In `provider_sets`, offset zero names its anchor and other offsets count forward within the group, wrapping at the end. Each offset receives one entry from `qualities_bp`. Setting `shuffle_qualities` shuffles the levels once for that market; every family using the set receives the same assignment.
2. **Publish capabilities.** Each entry in `capabilities` names a family, a provider set and its first publication time (`publish_at`, in seconds). `requires` names the required family or families in the same market. `contract` names the family whose contract to use. Optional `repeat_every` publishes a new capability generation on the same providers at that interval. All times are relative to the beginning of the window.
3. **Schedule each caller.** In `demand`, `markets: without_own_supply` selects group markets where the caller has no supply assignment; `all` selects every group market. `shuffle_every_rounds` controls how often to reorder the visits (zero keeps their order). Each phase starts at `from_seconds` and requests its `target` family in the selected market. `switch_delay` delays demand for each later generation after publication. `tag_rounds` marks the first specified number of rounds in that phase as target requests.

In the group example, `p000` supplies `preview0`. Its dependency, `image0`, comes from `p001` and `p002` at offsets 1 and 2. Run `python generate_param.py resolved.yaml --from-file examples/groups.yaml` to inspect the expanded events.

## Part 4. Reference markets and explicit events

In a market recipe, group position determines supply. The request schedule then determines which markets a caller visits.

```text
nodes / group_size          → groups of peers
group position              → broker and suppliers for each market
qualities_bp                → number of leaf suppliers and their quality levels
supply positions            → markets each caller is eligible to visit
warmup_seconds × tps        → initial composite requests per caller
change and release timing   → which leaf is published and requested next
```

### Market inputs

`mode` is `market` or `behaviors`. Set `nodes`, `tps`, `seconds` and `seed`.

### Market layout

In `market`, set `group_size`, ascending `qualities_bp` (one value per leaf provider), and optionally `markets_per_caller`. Set `intermediate_roles` to the ordered capability names between `a` and `c`. Each group needs one broker, one provider per intermediate role, one leaf supplier per quality level, and at least one eligible caller. Roles occupy consecutive positions in cyclic node order. The quality shuffle changes the assigned levels; supplier identities follow their positions. The node count must be divisible by the group size.

### Shuffling

In `market`, `quality_seed` and `demand_seed` independently override the top-level `seed` for quality assignment and visit order. Set `shuffle_qualities` to `false` to assign ascending quality levels in cyclic provider order. `shuffle_every_rounds` sets how many complete visits to the caller’s market list share an order. The default is 1. A positive value shuffles before the first round and at the chosen interval; 0 keeps the eligible market list in its original order.

### Quality and releases

In `market`, `change` selects `stable`, `capability`, `version` or `quality`. `reverse_ranking` controls rank reversal. `broker_quality_bp` sets broker quality and `mean_bp` sets the profile mean. Use `warmup_seconds` for the warmup period, `cycle_seconds` for the interval between changes and `overlap_seconds` for the time old and new versions coexist. `drift_horizon_seconds` sets the minimum duration of the quality schedule.

In `mode: market`, `first_release_seconds` sets the first successor publication and `switch_delay_seconds` delays demand for a newly introduced sibling. Both default to `warmup_seconds`. `target_requests` controls how many post-warmup requests carry the target label; the request budget stays at `tps × seconds` per node.

### Network

In `network`, `topology` sets the initial links and `malicious` assigns node behaviors. To sample links, set `edge_count` and `skew`. The default `shuffle_nodes` is true. Turning it off assigns degree ranks in sorted node order. The `behaviors` mode requires an initial network with no malicious nodes.

### Node behavior settings

Set `target_markets` to market indices, or omit it to select one per group. Each selected broker is paired with its lowest-quality initial supplier. Explicit pairs determine the ally lists in `endorse`; changing `endorsement_seed` keeps the pairs. The `report_seed` supplies per-node report seeds. The `report` fields `numerator`, `denominator` and `limit` specify the reporting probability and limit.

### Explicit inputs

Set `mode` to `explicit`. Supply `corpus` and `network` as YAML mappings or paths. Use this mode for custom dependency chains, quality loadings, role assignments and individually ordered node events.
