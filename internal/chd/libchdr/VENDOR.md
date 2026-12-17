# libchdr

Vendored from https://github.com/rtissera/libchdr at commit 93d8c239ff0d4e8d7722985992649fce12d2463b (2026-04-24),
the one Blip pins, with only what its `unity.c` compiles: `include/` (dr_flac: public domain or MIT-0), `src/`, and
from `deps/` LZMA SDK 25.01
(public domain), miniz 3.1.1 (Unlicense, in `miniz.h`) and zstd 1.5.7's decoder (BSD, in `zstd.h`).

libchdr is BSD-3-Clause (`LICENSE.txt`). It is compiled once, here; `internal/rahash` includes its headers and calls
its symbols. To update: copy the same files from a newer commit, update this note, and `go clean -cache`, as Go does
not rebuild `rahash` when only headers it includes from here change.
