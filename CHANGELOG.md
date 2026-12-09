# Changelog

## 0.2.0 — 2026-12-10

- Choose coverage-based or fixed supplier placement in a catalogue. Existing recipes without a placement field use coverage.
- Set `versions.ranking` to `alternating` to reverse provider quality ranks in even generations while retaining release variation.
- Schedule capability introductions and retirements, demand changes and quality shifts independently. Expand a catalogue into an explicit recipe with `generate_param.py --from-file`.
