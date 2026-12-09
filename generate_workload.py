"""Generate a workload from a YAML parameter file or recipe."""
import argparse
from pathlib import Path
import sys

if __name__ == "__main__":
    sys.path.insert(0, str(Path(__file__).resolve().parent / "src"))
    import yaml
    from fount_workloads.generate import generate

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("parameters", nargs="?", type=Path, help="input YAML (default: output/params.yaml if present, otherwise built-ins)")
    parser.add_argument("output", nargs="?", type=Path, default=Path("output"), help="workload directory (default: output/)")
    parser.add_argument("--set", action="append", default=[], metavar="KEY=VALUE")
    parser.add_argument("--override", action="store_true", help="replace existing workload files")
    args = parser.parse_args()
    try:
        config = args.parameters
        if config is None and Path("output/params.yaml").exists():
            config = Path("output/params.yaml")
        generate(config, args.output, args.set, override=args.override)
    except (OSError, ValueError, KeyError, TypeError, yaml.YAMLError) as error:
        parser.error(str(error))
    print(f"Workload saved to {args.output}")
