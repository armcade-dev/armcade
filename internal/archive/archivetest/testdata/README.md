Made with 7-Zip 26.06 (`7z a -mtm- -mtr- -m0=<codec>`, so without times or attributes), as CI has no 7-Zip and the Go
library only reads. The ROMs are not games: `Mario Kart DS (Europe).nds` is
`systemstest.NDSHeader("AMCP", "MARIOKARTDS", 0)`; `game.sfc` is 512 zero bytes (a copier header) and 32 KiB of `0xA5`.

| File | Holds |
|---|---|
| `lzma2.7z`, `lzma.7z`, `copy.7z`, `ppmd.7z`, `bzip2.7z`, `deflate.7z` | The `.nds`, with that codec |
| `snes.7z` | `game.sfc` |
| `folder.7z` | A folder, `roms`, and `roms/game.sfc`; without attributes, nothing but its size tells the folder |
| `two.7z` | The `.nds` and a `readme.txt` |
| `rom-and-empty.7z` | The `.nds` and an empty `empty.nds` |
| `emptyfile.7z` | An empty `empty.nds` |
| `encrypted.7z`, `encrypted-names.7z` | The `.nds`, with a password (`-psecret`); the second hides the names too (`-mhe=on`) |
