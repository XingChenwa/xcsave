# PlayStation Title index

The desktop beta embeds a compact PS4/PS5 Title ID -> name lookup generated
from [`andshrew/PlayStation-Titles`](https://github.com/andshrew/PlayStation-Titles).

- Source commit: `ef70c1e81f1b57efd6d3980f2821d13d7683694d` (2026-12-15)
- License: MIT (Copyright (c) 2022 andshrew); see [`LICENSE`](LICENSE)
- Snapshot: `data/ps_titles.tsv.gz`
- Fields: title ID (without the `_00` suffix), name, region, platform, concept ID
- Compiled binary includes the data and license via `go:embed`.

Regenerate from the repository root:

```powershell
python scripts/build_ps_title_index.py
```

The generator downloads `PS4_Titles.tsv` and `PS5_Titles.tsv` at the pinned
commit. Use `--ps5-file` / `--ps4-file` to build from local copies.
