"""JSON encoding for workload files."""
import json


def write(path, value):
    with path.open("x", encoding="utf-8", newline="\n") as stream:
        json.dump(value, stream, separators=(",", ":"), sort_keys=True)
        stream.write("\n")


def write_workload(directory, corpus, network):
    directory.mkdir()
    write(directory / "corpus.json", corpus)
    write(directory / "network.json", network)
