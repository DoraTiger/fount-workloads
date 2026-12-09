"""Generate synthetic service workloads from YAML settings."""
import json
from pathlib import Path
from tempfile import TemporaryDirectory

import yaml

from .catalogue import build_catalogue, resize_market, resolve as resolve_catalogue
from .defaults import settings_defaults
from .behaviors import write_variants
from .files import write_workload
from .freeze import freeze
from .freeze_network import freeze as freeze_network
from .grouped import expand_groups
from .graph import graph_recipe
from .services import build_services
from .market import MarketRecipe, build_market


def mapping(value, name):
    if not isinstance(value, dict):
        raise ValueError(f"{name} must be a mapping")
    return value


def combine(base, updates):
    result = base.copy()
    for key, value in updates.items():
        if isinstance(result.get(key), dict) and isinstance(value, dict):
            result[key] = combine(result[key], value)
        else:
            result[key] = value
    return result


def read_recipe(value, directory, name):
    if isinstance(value, str):
        path = directory / value
        raw = path.read_text(encoding="utf-8")
        if path.suffix.lower() == ".json":
            try:
                return mapping(json.loads(raw), name)
            except json.JSONDecodeError:
                pass  # Previously accepted YAML can also have a .json suffix.
        value = yaml.safe_load(raw)
    return mapping(value, name)


def load_settings(config, overrides):
    base = settings_defaults()
    directory = config.parent if config else Path.cwd()
    supplied = read_recipe(config.name, directory, "configuration") if config else {}
    if supplied.get("mode") == "catalogue":
        node_counts = [yaml.safe_load(arg.partition("=")[2]) for arg in overrides if arg.startswith("nodes=")]
        if node_counts and node_counts[-1] != supplied["nodes"]:
            supplied = resize_market(supplied, node_counts[-1])
    if "services" not in supplied and any(item.startswith("services.") for item in overrides):
        supplied["services"] = base["services"].copy()
    if any(item.startswith("requests.by_node.") for item in overrides):
        requests = mapping(supplied.setdefault("requests", {}), "requests")
        requests.setdefault("by_node", base["requests"]["by_node"].copy())
    for item in overrides:
        path, sep, raw = item.partition("=")
        keys = path.split(".")
        if not sep or not all(keys):
            raise ValueError(f"expected KEY=VALUE, got {item!r}")
        if len(keys) > 1 and keys[0] in {"network", "corpus"} and isinstance(supplied.get(keys[0]), str):
            supplied[keys[0]] = read_recipe(supplied[keys[0]], directory, keys[0])
        parent = supplied
        for key in keys[:-1]:
            parent = mapping(parent.setdefault(key, {}), key)
        if keys[:-1] == ["network", "topology"] or (supplied.get("mode") == "catalogue" and keys[:-1] == ["topology"]):
            alternatives = {"layout": ("edges", "edge_count", "skew", "shuffle_nodes"),
                            "edges": ("layout", "edge_count", "skew", "shuffle_nodes"),
                            "edge_count": ("layout", "edges"), "skew": ("layout", "edges")}
            for other in alternatives.get(keys[-1], ()):
                parent.pop(other, None)
        if (keys[:-1] == ["network", "malicious"] or
                (supplied.get("mode") == "catalogue" and keys[:-1] == ["malicious"])) and keys[-1] in {"share_bp", "nodes"}:
            parent.pop("nodes" if keys[-1] == "share_bp" else "share_bp", None)
        parent[keys[-1]] = yaml.safe_load(raw)
    if supplied.get("mode") == "catalogue":
        fields = {"mode", "seed", "nodes", "tps", "seconds", "services", "demand",
                  "quality", "versions", "topology", "malicious", "changes", "placement"}
        unknown = set(supplied) - fields
        if unknown:
            raise ValueError(f"unknown catalogue settings: {unknown}")
        return supplied
    unknown = set(supplied) - set(base)
    if unknown:
        raise ValueError(f"unknown settings: {unknown}")
    # Edges, a generated topology and named layout are alternative descriptions.
    net = supplied.get("network")
    if isinstance(net, dict):
        topology = net.get("topology", {})
        policy = net.get("malicious", {})
        if isinstance(topology, dict) and ("edges" in topology or "edge_count" in topology):
            base["network"]["topology"].pop("layout")
        if isinstance(policy, dict) and "nodes" in policy:
            base["network"]["malicious"].pop("share_bp")
    # Service names belong to the recipe. A supplied graph replaces the example graph.
    if "services" in supplied:
        base["services"] = {}
    if "mode" not in supplied and ("graph" in supplied or "requests" in supplied):
        supplied["mode"] = "graph"
    elif "mode" not in supplied and "market" in supplied:
        supplied["mode"] = "market"
    # An explicit node-override map defines the full set of exceptional callers.
    if isinstance(supplied.get("requests"), dict) and "by_node" in supplied["requests"]:
        base["requests"]["by_node"] = {}
    settings = combine(base, supplied)
    mode = settings["mode"]
    if mode not in ("explicit", "market", "behaviors", "services", "graph", "groups"):
        raise ValueError(f"unknown generation mode: {mode}")
    if mode == "explicit":
        settings["corpus"] = read_recipe(settings["corpus"], directory, "corpus")
        settings["network"] = read_recipe(settings["network"], directory, "network")
    else:
        if not isinstance(settings["seed"], str):
            raise ValueError("seed must be a string")
        mapping(settings["market"], "market")
        mapping(settings["network"], "network")
        if set(settings["network"]) != {"topology", "malicious"}:
            raise ValueError("network requires topology and malicious")
        topology = mapping(settings["network"]["topology"], "topology")
        if "layout" in topology and topology["layout"] is None:
            topology["layout"] = "complete" if mode in {"services", "graph"} else "grouped"
        mapping(settings["network"]["malicious"], "malicious")
    return settings


def publish_dataset(staged, output, override):
    if not output.exists():
        staged.rename(output)
        return
    # A parameter file or user notes can share the directory with the dataset.
    variants = ("honest", "endorse", "report")
    managed = [Path("roles.json")]
    for folder in (Path("."), *(Path(v) for v in variants)):
        managed.extend(folder / name for name in ("corpus.json", "network.json"))
    lock = output / ".publish-workload"
    lock.mkdir()
    saved, installed = [], []
    try:
        for path in managed:
            target = output / path
            if target.parent.is_symlink() or target.is_symlink():
                raise ValueError(f"unexpected symlink in dataset path: {target}")
            if target.exists():
                if not override:
                    raise FileExistsError(f"dataset already exists in {output}; use --override to replace it")
                if not target.is_file():
                    raise ValueError(f"expected a dataset file: {target}")
                backup = staged.parent / "previous" / path
                backup.parent.mkdir(parents=True, exist_ok=True)
                target.rename(backup)
                saved.append((backup, target))
        for source in staged.rglob("*.json"):
            target = output / source.relative_to(staged)
            target.parent.mkdir(parents=True, exist_ok=True)
            source.rename(target)
            installed.append(target)
    except BaseException:
        for target in installed:
            target.unlink()
        for backup, target in saved:
            backup.rename(target)
        raise
    finally:
        lock.rmdir()


def generate(config, output, overrides=(), *, override=False):
    settings = load_settings(config, overrides)
    mode = settings["mode"]
    if output.is_symlink() or (output.exists() and not output.is_dir()):
        raise ValueError(f"expected a dataset directory: {output}")
    output.parent.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=output.parent) as temp:
        result = Path(temp) / "workload"
        if mode == "groups":
            settings = expand_groups(settings)
        if settings["mode"] == "explicit":
            corpus = freeze(settings["corpus"])
            network = freeze_network(corpus, settings["network"])
        elif mode == "catalogue":
            corpus, network = build_catalogue(settings)
        elif mode in {"graph", "services"}:
            if mode == "graph":
                settings.update(graph_recipe(settings))
            corpus, network = build_services(settings)
        else:
            recipe = MarketRecipe(**settings["market"])
            corpus, network = build_market(
                settings["nodes"], settings["tps"], settings["seconds"],
                settings["seed"], recipe, settings["network"],
            )
        if mode == "behaviors":
            write_variants(result, corpus, network, recipe,
                           target_markets=settings["target_markets"], report=settings["report"],
                           endorsement_seed=settings["endorsement_seed"], report_seed=settings["report_seed"])
        else:
            write_workload(result, corpus, network)
        publish_dataset(result, output, override)


def write_resolved(config, output, overrides=()):
    settings = load_settings(config, overrides)
    if settings["mode"] == "groups":
        recipe = expand_groups(settings)
    elif settings["mode"] == "catalogue":
        recipe = resolve_catalogue(settings)
    elif settings["mode"] == "graph":
        recipe = graph_recipe(settings)
        recipe["market"] = {key: settings["market"][key] for key in ("mean_bp", "scale_bp", "loading")}
        recipe["network"] = settings["network"]
    else:
        raise ValueError("recipe expansion supports catalogue, graph and groups modes")
    with output.open("x", encoding="utf-8") as stream:
        stream.write("# Resolved workload recipe.\n")
        yaml.safe_dump(recipe, stream, sort_keys=False)
