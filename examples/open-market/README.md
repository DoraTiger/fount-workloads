# A service market on a sparse peer network

[简体中文](README_zh.md)

This example generates a connected peer network, places services among its nodes and gives each caller a sequence of requests. The catalogue includes services that share a downstream component, so different requests can depend on the same supplier pool.

## Business model

The catalogue has 11 business entry points and 24 capabilities that callers can request directly. Document indexing, record checking and product indexing share field extraction. Accommodation and shopping estimates use currency conversion. Hotel and store searches use the same location lookup. A media digest needs a video card, the card needs a thumbnail, and the thumbnail needs a decoded frame. A caller can also request currency conversion on its own. The catalogue names each service’s immediate dependency. [Service catalogue](market.yaml)

Alibaba’s production traces show which microservices a request calls, including chains of calls. In DeathStarBench, hotel search calls geographic search and room rates. Google’s Online Boutique gives browsing and checkout different request weights. The example uses these patterns for dependencies and demand. Its YAML sets contact density, session lengths, request shares, supplier qualities and release rates. [Alibaba trace](https://github.com/alibaba/clusterdata/tree/master/cluster-trace-microservices-v2021) · [SoCC study](https://cds-macau.github.io/publication/conference-paper/characterizing-microservice-dependency-and-performance-alibaba-trace-analysis/) · [Hotel search implementation](https://github.com/delimitrou/DeathStarBench/blob/master/hotelReservation/services/search/server.go) · [Online Boutique load generator](https://github.com/GoogleCloudPlatform/microservices-demo/blob/main/src/loadgenerator/locustfile.py)

## Configuration fields

- `topology` sets the edge count and distribution of links. `services` specifies supplier counts and immediate dependencies. With `placement: fixed`, the generator assigns the exact counts and ensures that each composite provider has a neighbor offering its required component.
- `demand` controls the number of interests per caller, session lengths and request shares. A request can target the active entry point, a component on its dependency path or a standalone leaf.
- `quality` sets the quality distribution. `versions` controls release intervals, overlap and the probability of declaring a predecessor. Set `mean_interval_seconds` to 0 to disable updates.
- `malicious` configures node behaviors. The generator multiplies the node count by the fraction in `share_bp` (in basis points) and rounds down. It writes the selected nodes’ settings to `behaviors` in `network.json`.

Each capability in this catalogue has at most one direct dependency, so the output uses `peer-events.v1`. Use [`graph` mode](../../docs/workload-model.md) for multiple direct dependencies. Workloads with branching dependencies use `peer-events.v2`.

## Generate node inputs

Run these commands from the repository root.

```sh
python generate_workload.py examples/open-market/market.yaml output/open-market/world
python generate_transaction.py output/open-market/world
```

Each node has its own `node.json` and `events.jsonl` under `output/open-market/world/transactions/`. See the [configuration guide](../../docs/configuration.md) for the full list of settings.
