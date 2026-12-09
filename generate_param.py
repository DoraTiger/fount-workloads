"""Write an editable workload parameter file."""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory
import sys

if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", nargs="?", default=Path("output/params.yaml"), help="parameter file (default: output/params.yaml)", type=Path)
    parser.add_argument("--full", action="store_true", help="export all built-in settings with comments")
    parser.add_argument("--from-file", type=Path, help="expand a catalogue, graph or groups recipe into editable YAML")
    parser.add_argument("--set", action="append", default=[], metavar="KEY=VALUE",
                        help="override a setting when expanding a recipe")
    parser.add_argument("--override", action="store_true", help="replace the existing parameter file")
    args = parser.parse_args()
    if args.full and (args.from_file or args.set):
        parser.error("--full exports built-in defaults; use --from-file or --set to expand a recipe")
    root = Path(__file__).resolve().parent
    sys.path.insert(0, str(root / "src"))
    import yaml
    from fount_workloads.defaults import GRAPH_DEFAULTS, full_defaults_text
    from fount_workloads.generate import write_resolved

    try:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        with TemporaryDirectory(dir=args.output.parent) as temp:
            staged = Path(temp) / "params.yaml"
            if args.from_file or args.set:
                write_resolved(args.from_file, staged, args.set)
            else:
                staged.write_text(full_defaults_text() if args.full else GRAPH_DEFAULTS, encoding="utf-8")
            if args.override:
                staged.replace(args.output)
            elif args.output.exists():
                raise FileExistsError(f"{args.output} already exists; use --override to replace it")
            else:
                args.output.hardlink_to(staged)
    except (OSError, ValueError, KeyError, TypeError, yaml.YAMLError) as error:
        parser.error(str(error))
    print(f"Parameters saved to {args.output}")
