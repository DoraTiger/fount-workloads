"""Export a generated workload as per-node settings and ordered event streams."""
import argparse
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
from urllib.parse import quote

sys.path.insert(0, str(Path(__file__).resolve().parent / "src"))
from fount_workloads.freeze_network import digest


def save_json(path, data):
    path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def export_dataset(source, dest):
    corpus = json.loads((source / "corpus.json").read_bytes())
    network = json.loads((source / "network.json").read_bytes())
    if network["corpus_digest"] != digest(corpus):
        raise ValueError(f"{source}: corpus and network belong to different workloads")
    dest.mkdir()
    count = 0
    with (dest / "input-events.jsonl").open("w", encoding="utf-8", newline="\n") as combined:
        for node, profile in sorted(corpus["nodes"].items()):
            folder = dest / ("node-" + quote(node, safe=""))
            folder.mkdir()
            events = profile["events"]
            offered = {e["capability"] for e in events if e["kind"] == "publish"}
            local = dict(node=node, neighbors=network["contacts"][node],
                         behavior=network["behaviors"].get(node, {}), seed=corpus["seed"],
                         dependencies={c: corpus["dependencies"][c] for c in sorted(offered)},
                         contracts={c: corpus["contracts"][c] for c in sorted(offered)
                                    if c in corpus.get("contracts", {})})
            local.update({k: v for k, v in profile.items() if k != "events"})
            save_json(folder / "node.json", local)
            with (folder / "events.jsonl").open("w", encoding="utf-8", newline="\n") as stream:
                for seq, event in enumerate(events):
                    row = json.dumps(dict(node=node, local_seq=seq, **event),
                                     separators=(",", ":"), ensure_ascii=False) + "\n"
                    stream.write(row)
                    combined.write(row)
            count += len(events)
    return count


def generate_transactions(directory, override=False):
    out = directory / "transactions"
    if out.is_symlink() or (out.exists() and not out.is_dir()):
        raise ValueError(f"expected a directory: {out}")
    if out.exists() and not override:
        raise FileExistsError(f"{out} exists; use --override to replace the export")
    with TemporaryDirectory(dir=directory) as tmp:
        staged = Path(tmp) / "transactions"
        if (directory / "corpus.json").is_file():
            count = export_dataset(directory, staged)
        elif (directory / "roles.json").is_file():
            staged.mkdir()
            count = sum(export_dataset(directory / arm, staged / arm)
                        for arm in ("honest", "endorse", "report"))
        else:
            raise ValueError(f"{directory} does not contain a generated workload")
        previous = Path(tmp) / "previous"
        if out.exists():
            out.rename(previous)
        try:
            staged.rename(out)
        except OSError:
            if previous.exists():
                previous.rename(out)
            raise
    return out, count


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", nargs="?", type=Path, default=Path("output"), help="input workload directory (default: output/)")
    parser.add_argument("--override", action="store_true", help="replace the entire transactions directory")
    args = parser.parse_args()
    try:
        path, count = generate_transactions(args.directory, args.override)
    except (OSError, ValueError, KeyError) as error:
        parser.error(str(error))
    print(f"Wrote {count} events to {path}")
