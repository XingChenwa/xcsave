# GTA VI story conversion

Local Go adapter derived from the owner's earlier `xcsaveps5` ASAV codec.
The original Python reference implementation is not included in this
repository. The cipher parameters, integrity states and checksum seed in that
codec are credited to Alfizari's tool. Existing project license and notices
apply; this adapter adds no runtime, network service or editor-module
dependency.

Supported title: `PPSA01547`. File roles: `SARCdddd` and `memory.dat`.
Supported representations: validated JSAV v3 and signed/encrypted ASAV v1,
mode 3, flags 0x180. The target's original template determines representation,
slot identity, header fields, manual allocation and the 2 MiB autosave tail.

For local PC editor copies, `DecodePCV2` and `EncodePCV2` support the v2
container with the same validation and a required original template. The
console entry points remain scoped to JSAV v3 and ASAV v1. The PC adapter
checks the saved copy before export and keeps slot companion files outside
the editor workspace.

This adapter copies the validated inner game bytes. It does not rewrite game
progress, player/account identifiers, system metadata or unsupported formats.
Authentication, JSON/index layout, capacity and decoding of the generated
container are checked before any workspace write.

`ImportPCV2` authenticates a PS5 source and an Xbox destination template using
the existing codec, retains the destination slot identity, and carries the
source's story and display metadata into a new v2 copy. An authenticated
source's compressed representation is retained. The generated copy must
decode to the same JSAV; checks and cipher parameters are unchanged.
