`golden.zip` contains synthetic JSAV v3 blocks and ASAV containers, generated
with the owner's earlier independent Python codec (not included in this
repository). No user save, account identifier or console data is included.
`vectors.json` records SHA-256 hashes of the Python codec scripts used to
generate the vectors and independent integrity-tag examples.

The original blocks store sample cash values 7 and 999. Templates include an
automatic slot with a nonzero 2 MiB tail, a manual slot, and a manual slot with
a fixed zero-padded allocation. Expected conversions were produced by the
Python codec's pure LZ4 implementation.

The optional `TestLocalFeedbackConversionReadOnly` reads explicitly supplied
local source/template paths from `XCSAVE_CONVERSION_TEST_SOURCE` and
`XCSAVE_CONVERSION_TEST_TEMPLATE`. It performs conversion in memory and never
writes to either file or connects to a console.
