"""Materialize matched behavior treatments for a service market."""


from .freeze_network import assign
from .files import write, write_workload


def write_variants(directory, corpus, base, recipe, *, target_markets, report,
                   endorsement_seed, report_seed):
    reference = directory / "honest"
    directory.mkdir()
    write_workload(reference, corpus, base)
    if base["behaviors"]:
        raise ValueError("matched behavior variants require an honest reference network")
    nodes = sorted(corpus["nodes"])
    size = len(nodes)
    width = recipe.group_size
    low = min(recipe.qualities_bp)
    if target_markets is None:
        target_markets = [start + group % width
                          for group, start in enumerate(range(0, size, width))]
    if not isinstance(target_markets, list) or not target_markets:
        raise ValueError("target_markets must be a nonempty list of market indices")
    if not all(isinstance(seed, str) for seed in (endorsement_seed, report_seed)):
        raise ValueError("behavior seeds must be strings")
    pairs = []
    for index in target_markets:
        if type(index) is not int or not 0 <= index < size:
            raise ValueError("target market index outside node range")
        broker = f"p{index:03}"
        cap = f"c{index}"
        low_provider, = (owner for owner, profile in corpus["nodes"].items()
                         if any(e["kind"] == "publish" and e["capability"] == cap
                                and e["at_ns"] == 0 and e["quality_bp"] == low for e in profile["events"]))
        pairs.append(dict(market=cap, broker=broker, low_provider=low_provider))
    actors = sorted(actor for pair in pairs for actor in (pair["broker"], pair["low_provider"]))
    if len(set(actors)) != len(actors):
        raise ValueError("target markets must yield disjoint endorsement pairs")
    write(directory / "roles.json", dict(actors=actors, target_markets=pairs))

    # Each endorser backs its one named partner. Other participants in the same
    # treatment, including other pairs, receive normal judgments.
    endorsement = [dict(seed=endorsement_seed, nodes=[p["broker"], p["low_provider"]],
                        endorse_allies=True) for p in pairs]
    reports = [dict(seed=report_seed, nodes=actors,
                    random_report=report)]
    for arm, policies in (("endorse", endorsement), ("report", reports)):
        target = directory / arm
        target.mkdir()
        (target / "corpus.json").hardlink_to(reference / "corpus.json")
        behavior = {}
        for policy in policies:
            behavior.update(assign(nodes, policy))
        # Each entry describes one coalition.
        recipe = dict(topology=base["recipe"]["topology"], malicious_groups=policies)
        stats = dict(base["stats"], malicious_count=len(behavior),
                     malicious_share=len(behavior) / len(nodes))
        write(target / "network.json", dict(base, recipe=recipe, behaviors=behavior, stats=stats))
