# FOUNT workloads

English · [简体中文](README_zh.md)

Fount Workloads generates synthetic workloads from YAML. The configuration defines capability dependencies, providers, network links and request patterns. The generator writes the network settings and each node’s requests, publications and withdrawals.

## Quick start

Download and extract the repository, then open a terminal in its root directory. Run `python --version` to check that you have Python 3.10 or later. If your Python command is `python3` or `py`, substitute it for `python` in the commands below. Install the generator and its dependencies once.

```sh
python -m pip install .
```

| Step | Command | Input and output |
| --- | --- | --- |
| 1. Prepare the parameters | `python generate_param.py` | Edit the generated `output/params.yaml` or choose a ready-made example such as [graph.yaml](examples/graph.yaml). |
| 2. Generate the workload | `python generate_workload.py` | Reads `output/params.yaml` and writes `output/corpus.json` (capabilities and node events) and `output/network.json` (neighbors and behavior). To use an example, pass its YAML path. |
| 3. Export node transactions | `python generate_transaction.py` | Reads the workload in `output/` and writes per-node settings and event streams to `output/transactions/`. |

To adjust a particular supplier or caller after setting the graph or group rules, [expand the rules into editable YAML](docs/configuration.md#step-2-edit-assignments-and-generate-the-workload) before generating the workload in step 2.

After running the three commands with their defaults, open `output/transactions/node-p000/events.jsonl`. Eight lines contain `"kind":"request"`. Four request `k003` and four request `k007`. Across the network, 16 nodes at 2 requests per second for 4 seconds produce 128 root requests.

To double the request window, change `seconds: 4` to `seconds: 8` in `output/params.yaml`, then regenerate the workload and export its events.

```sh
python generate_workload.py --override
python generate_transaction.py --override
```

## Use an example configuration

Pass the YAML file and an output directory to the generator. These commands use the [document service catalogue](examples/open-market/document-market.md) with a ten-second request window. The `--set` option applies to this invocation and leaves the YAML file unchanged.

```sh
python generate_workload.py examples/open-market/document-market.yaml output/documents --set seconds=10
python generate_transaction.py output/documents
```

## Inspect the output

Under `output/documents/`, `corpus.json` contains dependencies, quality settings and node events. `network.json` contains neighbors and behavior settings. The export creates the following files under `transactions/`.

| File | Contents |
| --- | --- |
| `node-p000/node.json` | Settings for node `p000`, including neighbors, behaviors, capability contracts and quality parameters |
| `node-p000/events.jsonl` | Events in local order, one JSON object per line. Publication and withdrawal times (`at_ns`) are in nanoseconds |
| `input-events.jsonl` | All local event streams concatenated in node-ID order |

Run `python analyze_workload.py output/documents` to see the node count, dependency depth, request count and version event counts. Add `--json` for a machine-readable summary that includes requests per capability.

## Documentation

- [Examples by generation mode](docs/reference-inputs.md)
- [Configuration fields and command-line options](docs/configuration.md)
- [Dependencies, request allocation and provider quality](docs/workload-model.md)
- [Multi-domain catalogue](examples/open-market/README.md) and [document service catalogue](examples/open-market/document-market.md)

## License

[MIT License](LICENSE)
