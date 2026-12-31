# Sonic x Shadow Generations native module

CUSA44422. Select one Sonic SAVEDATA00/gene_PS4.sav image or Shadow game0-game2/gamedata image. Shadow file slot must match same-slot metadata. Supports all known cleared offline ratings, score/time preservation, main-act near-S preset, Shadow rings and owned collection keys, filters and original trophy guidance. Unfinished records and unknown fields are preserved. Save or undo one slot before starting another. Real-console reads remain unverified.

Complete corresponding native Go sources and build tooling are included in assets/source.zip. Extract, install Go 1.26, and run `python3 scripts/build-native-modules.py --module sonic-generations-ps4-editor`. Python is only a developer packaging dependency, never an editor runtime.
