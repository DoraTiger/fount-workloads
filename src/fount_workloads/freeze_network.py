"""Freeze initial peer links and private behavior assignments for one corpus."""
import hashlib
import itertools
import json
import math
import random


def digest(data):
    return hashlib.sha256(json.dumps(data, sort_keys=True, separators=(",", ":"),
                                     allow_nan=False).encode()).hexdigest()


def adjacency(data, recipe):
    if not isinstance(recipe, dict) or not isinstance(recipe.get("seed"), str):
        raise ValueError("topology requires a string seed")
    nodes = sorted(data["nodes"])
    rng = random.Random(recipe["seed"])
    shuffle = recipe.get("shuffle_nodes", True)
    if type(shuffle) is not bool:
        raise ValueError("shuffle_nodes must be boolean")
    if shuffle:
        rng.shuffle(nodes)
    peers = {n: set() for n in nodes}
    explicit = "edges" in recipe
    expected = {"seed", "edges"} if explicit else {"seed", "edge_count", "skew"}
    actual = set(recipe)
    if not explicit:
        actual.discard("shuffle_nodes")
    if actual != expected:
        raise ValueError(f"topology settings must be {sorted(expected)}")

    def link(a, b):
        if a == b or a not in peers or b not in peers or b in peers[a]:
            raise ValueError(f"invalid or duplicate edge {a}, {b}")
        peers[a].add(b)
        peers[b].add(a)

    if explicit:
        for a, b in recipe["edges"]:
            link(a, b)
    # A provider needs continuous one-hop supply while its parent version is live.
    supply = {}
    for owner, entry in data["nodes"].items():
        versions = {}
        for event in entry["events"]:
            if event["kind"] == "publish":
                versions[event["version"]] = [event["capability"], event["at_ns"], math.inf]
            elif event["kind"] == "withdraw":
                versions[event["version"]][2] = event["at_ns"]
        for cap, start, end in versions.values():
            supply.setdefault(cap, []).append((owner, start, end))
    edges = ((cap, dep) for cap, value in data["dependencies"].items()
             for dep in (value if isinstance(value, list) else [value]) if dep is not None)
    for cap, dep in sorted(edges):
        for owner, start, end in sorted(supply[cap]):
            at = start
            while at < end:
                live = [(stop, p) for p, begin, stop in supply[dep]
                        if p != owner and begin <= at < stop]
                neighbors = [(stop, p) for stop, p in live if p in peers[owner]]
                if neighbors:
                    at = max(neighbors)[0]
                elif live and not explicit:
                    longest = max(live)[0]
                    p = rng.choice(sorted(p for stop, p in live if stop == longest))
                    link(owner, p)
                    at = longest
                else:
                    raise ValueError(f"{owner}/{cap} lacks neighboring {dep} at {at} ns")

    if not explicit:
        budget, skew = recipe["edge_count"], recipe["skew"]
        if type(budget) != int or type(skew) not in (int, float) or not math.isfinite(skew) or not 0 <= skew <= 8:
            raise ValueError("require integer edge_count and skew in [0,8]")
        weight = {p: (i + 1) ** -skew for i, p in enumerate(nodes)}
        # Rank absent edges by weighted sampling without replacement. Join components
        # before filling the remaining slots, so all feasible budgets attain connectivity.
        components = {n: n for n in nodes}

        def root(n):
            while components[n] != n:
                components[n] = components[components[n]]
                n = components[n]
            return n

        for a in nodes:
            for b in sorted(peers[a]):
                components[root(a)] = root(b)
        count = sum(map(len, peers.values())) // 2
        minimum = count + len({root(n) for n in nodes}) - 1
        if not minimum <= budget <= len(nodes) * (len(nodes)-1) // 2:
            raise ValueError(f"edge_count infeasible for this realization (minimum {minimum})")
        ranked = []
        if count < budget:
            for a, b in itertools.combinations(nodes, 2):
                if b not in peers[a]:
                    key = rng.expovariate(weight[a] * weight[b])
                    ranked.append((key, a, b))
            ranked.sort()
        for _, a, b in ranked:
            if root(a) != root(b):
                link(a, b)
                components[root(a)] = root(b)
                count += 1
        for _, a, b in ranked:
            if count == budget:
                break
            if b not in peers[a]:
                link(a, b)
                count += 1
    return {n: sorted(peers[n]) for n in sorted(nodes)}


def role_order(nodes, seed):
    return sorted(nodes, key=lambda n: hashlib.sha256(f"{seed}/{n}".encode()).digest())


def role_members(nodes, policy):
    if not isinstance(policy, dict) or not isinstance(policy.get("seed"), str):
        raise ValueError("malicious policy requires a string seed")
    if ("nodes" in policy) == ("share_bp" in policy):
        raise ValueError("specify either nodes or share_bp")
    if "nodes" in policy:
        chosen = sorted(policy["nodes"])
        if len(set(chosen)) != len(chosen) or not set(chosen) <= set(nodes):
            raise ValueError("unknown or duplicate malicious node")
    else:
        bp = policy["share_bp"]
        if type(bp) != int or not 0 <= bp <= 10000:
            raise ValueError("share_bp must be an integer in [0,10000]")
        ordered = role_order(nodes, policy["seed"])
        chosen = sorted(ordered[:len(nodes)*bp//10000])
    return chosen


def assign(nodes, policy):
    chosen = role_members(nodes, policy)
    if set(policy) - {"seed", "nodes", "share_bp", "endorse_allies", "random_report", "corrupt_output_bp"}:
        raise ValueError("unknown behavior setting")
    endorse = policy.get("endorse_allies", False)
    if type(endorse) != bool:
        raise ValueError("endorse_allies must be boolean")
    corrupt = policy.get("corrupt_output_bp", 0)
    if type(corrupt) != int or not 0 <= corrupt <= 10000:
        raise ValueError("corrupt_output_bp must be an integer in [0,10000]")
    report = policy.get("random_report")
    if report is not None:
        if not isinstance(report, dict) or set(report) != {"numerator", "denominator", "limit"} or not all(
            type(v) == int and 0 <= v < 2**32 for v in report.values()
        ) or not (0 < report["numerator"] <= report["denominator"] and report["limit"]):
            raise ValueError("invalid random_report settings")
    if chosen and not (endorse and len(chosen) >= 2 or report or corrupt):
        raise ValueError("selected nodes need an active behavior")
    behaviors = {}
    for n in chosen:
        behavior = {}
        if corrupt:
            behavior["CorruptOutputBP"] = corrupt
        if endorse and len(chosen) > 1:
            behavior["EndorseAllies"] = [other for other in chosen if other != n]
        if report:
            behavior["RandomReportSend"] = {"Seed": digest([policy["seed"], n]),
                                            **{k.title(): v for k, v in report.items()}}
        behaviors[n] = behavior
    return behaviors


def freeze(data, recipe):
    if data["schema"] not in {"peer-events.v1", "peer-events.v2"} or set(recipe) != {"topology", "malicious"}:
        raise ValueError("invalid corpus or network recipe")
    behaviors = assign(sorted(data["nodes"]), recipe["malicious"])
    contacts = adjacency(data, recipe["topology"])
    degrees = sorted(map(len, contacts.values()))
    total = sum(degrees)
    gini = sum((2*i-len(degrees)+1)*d for i, d in enumerate(degrees)) / (len(degrees)*total) if total else 0
    return {"schema": "peer-network.v1", "corpus_digest": digest(data), "recipe": recipe,
            "contacts": contacts, "behaviors": behaviors, "stats": {
                "edge_count": total//2, "max_degree": max(degrees), "degree_gini": gini,
                "malicious_count": len(behaviors), "malicious_share": len(behaviors)/len(contacts)}}
