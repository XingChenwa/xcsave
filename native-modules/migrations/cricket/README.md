# Cricket 24 native module

CUSA43293 Career000-Career999/CareerData.SAV, version 21. Select one complete career image. Edits cumulative ability points and recognized active goals, mirrors progress counters and updates target text. Preserves unknown fields and schema layout; uses ordinary bounded zlib recompression. Original and native decompressed payloads match exactly on synthetic validation. Read-only schema dictionary and original trophy guide included. Limits: 64 MiB decompressed data, 65,536 schema fields. Real-console reads remain unverified.

Complete corresponding native Go sources and build tooling are included in assets/source.zip. Extract, install Go 1.26, and run `python3 scripts/build-native-modules.py --module cricket-24-career-editor`. Python is only a developer packaging dependency, never an editor runtime.
