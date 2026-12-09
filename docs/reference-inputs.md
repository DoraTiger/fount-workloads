# Examples by generation mode

English · [简体中文](reference-inputs_zh.md)

Run these commands from the repository root. To use another example, substitute its YAML path and choose a new output directory.

```sh
python generate_workload.py examples/groups.yaml output/groups
python generate_transaction.py output/groups
```

| `mode` | Example file | Purpose |
| --- | --- | --- |
| `graph` | [graph.yaml](../examples/graph.yaml) | Generate a dependency graph and weighted requests for each caller. |
| `services` | [services.yaml](../examples/services.yaml) | Name providers and specify repeating request sequences. |
| `explicit` | [explicit/explicit.yaml](../examples/explicit/explicit.yaml) | Read individual events and links from separate files. |
| `groups` | [groups.yaml](../examples/groups.yaml) | Repeat a provider layout within each group of nodes. |
| `market` | [market.yaml](../examples/market.yaml) | Schedule version releases and withdrawals. |
| `behaviors` | [behavior.yaml](../examples/behavior.yaml) | Generate network files with different node behaviors. |
| `catalogue` | [open-market/market.yaml](../examples/open-market/market.yaml) | Generate supply and demand from a multi-domain catalogue. |
| `catalogue` | [open-market/document-market.yaml](../examples/open-market/document-market.yaml) | Define document services, shared components and supplier counts. |

Keep the three YAML files in `explicit/` together when copying that example. The `behaviors` mode writes `roles.json` and creates separate `honest`, `endorse` and `report` directories. See the [configuration guide](configuration.md) for field definitions.
