"""Summarize the inputs produced by generate_workload.py."""
import argparse
from collections import Counter, defaultdict
from graphlib import TopologicalSorter
from itertools import combinations
from statistics import correlation, mean
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent / "src"))
from fount_workloads.freeze_network import digest


def average_ranks(values):
    """Use the midpoint of the ranks occupied by each tied group."""
    counts = Counter(values)
    ranks = {}
    position = 1
    for value, count in sorted(counts.items()):
        ranks[value] = position + (count - 1) / 2
        position += count
    return [ranks[value] for value in values]


def contract_pairs(capabilities, contracts, offers):
    families = defaultdict(list)
    for cap in capabilities:
        families[contracts.get(cap, cap)].append(cap)
    pairs = []
    for contract, caps in sorted(families.items()):
        for left, right in combinations(sorted(caps), 2):
            common = sorted(offers[left].keys() & offers[right].keys())
            x = [mean(offers[left][node]) for node in common]
            y = [mean(offers[right][node]) for node in common]
            rho = None
            if len(set(x)) > 1 and len(set(y)) > 1:
                rho = correlation(average_ranks(x), average_ranks(y))
            pairs.append(dict(contract=contract, capabilities=[left, right],
                              common_providers=len(common), spearman=rho))
    return pairs


def summarize(directory):
    corpus = json.loads((directory / "corpus.json").read_bytes())
    network = json.loads((directory / "network.json").read_bytes())
    if network["corpus_digest"] != digest(corpus):
        raise ValueError(f"{directory}: corpus and network belong to different workloads")

    graph = {}
    for cap, deps in corpus["dependencies"].items():
        graph[cap] = [deps] if isinstance(deps, str) else deps or []
    depth = {}
    for cap in TopologicalSorter(graph).static_order():
        depth[cap] = max((depth[dep] + 1 for dep in graph[cap]), default=0)

    requests = Counter()
    offers = defaultdict(lambda: defaultdict(list))
    targets = {}
    events = Counter()
    quality_total = 0
    initial = 0
    changes = 0
    for node, profile in corpus["nodes"].items():
        targets[node] = set()
        changes += len(profile.get("quality_changes", []))
        for event in profile["events"]:
            kind = event["kind"]
            cap = event["capability"]
            events[kind] += 1
            if kind == "request":
                requests[cap] += 1
                targets[node].add(cap)
            elif kind == "publish" and event["at_ns"] == 0:
                offers[cap][node].append(event["quality_bp"])
                initial += 1
                quality_total += event["quality_bp"]

    contacts = network["contacts"]
    covered = 0
    for node, caps in targets.items():
        neighbors = set(contacts[node])
        covered += sum(not neighbors.isdisjoint(offers[cap]) for cap in caps)
    roles = network["behaviors"]
    behavior_counts = Counter(key for policy in roles.values() for key in policy)
    return dict(
        same_contract_pairs=contract_pairs(graph, corpus.get("contracts", {}), offers),
        directory=str(directory), nodes=len(contacts), links=sum(map(len, contacts.values())) // 2,
        malicious_nodes=len(roles), malicious_pct=100 * len(roles) / len(contacts),
        behavior_counts=dict(behavior_counts), capabilities=len(graph),
        dependency_edges=sum(map(len, graph.values())), max_dependency_depth=max(depth.values(), default=0),
        root_requests=events["request"], requests_by_capability=dict(requests),
        caller_capability_pairs=sum(map(len, targets.values())), pairs_with_initial_neighbor=covered,
        initial_publications=initial, later_publications=events["publish"] - initial,
        withdrawals=events["withdraw"], scheduled_quality_changes=changes,
        mean_initial_quality_bp=quality_total / initial if initial else None,
    )


def print_summary(row):
    quality = row["mean_initial_quality_bp"]
    print(row["directory"])
    print("  Network: {nodes} nodes, {links} links, {malicious_nodes} malicious ({malicious_pct:.2f}%)".format(**row))
    if row["behavior_counts"]:
        print("  Nodes by behavior:", ", ".join(f"{k}={v}" for k, v in sorted(row["behavior_counts"].items())))
    print("  Capabilities: {capabilities}, {dependency_edges} dependency edges, maximum depth {max_dependency_depth}".format(**row))
    print("  Demand: {root_requests} requests over {caller_capability_pairs} distinct caller/capability pairs".format(**row))
    print("  Pairs with an initial neighboring publisher: {pairs_with_initial_neighbor}/{caller_capability_pairs}".format(**row))
    print("  Publications: {initial_publications} initial, {later_publications} later; withdrawals: {withdrawals}".format(**row))
    print("  Mean initial version quality:", "n/a" if quality is None else f"{quality / 100:.2f}%")
    print("  Scheduled quality-change entries:", row["scheduled_quality_changes"])
    for pair in row["same_contract_pairs"]:
        left, right = pair["capabilities"]
        rho = pair["spearman"]
        value = "n/a" if rho is None else f"{rho:+.3f}"
        print(f"  {pair['contract']}: {left} / {right}, "
              f"{pair['common_providers']} common providers, Spearman {value}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directories", nargs="*", type=Path, default=[Path("output")],
                        help="workload directories (default: output)")
    parser.add_argument("--json", action="store_true", help="emit a JSON array including per-capability request counts")
    args = parser.parse_args()
    rows = []
    try:
        for directory in args.directories:
            if (directory / "corpus.json").is_file():
                rows.append(summarize(directory))
            elif (directory / "roles.json").is_file():
                rows.extend(summarize(directory / variant) for variant in ("honest", "endorse", "report"))
            else:
                raise ValueError(f"{directory}: expected a workload directory from generate_workload.py")
    except (OSError, ValueError, KeyError) as error:
        parser.error(str(error))
    if args.json:
        print(json.dumps(rows, indent=2, ensure_ascii=False))
    else:
        for row in rows:
            print_summary(row)
