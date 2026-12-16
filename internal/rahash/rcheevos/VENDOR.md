# rcheevos

Vendored from https://github.com/RetroAchievements/rcheevos at tag `v12.5.0`, the one Blip pins, with only what
`rc_hash` needs: `include/` (whole), `src/rc_compat.h` and from `src/rhash/` the files `../rahash.c` compiles,
`hash.c`, `hash_rom.c`, `hash_disc.c`, `cdreader.c` and `md5.c`, with their headers.

Left out: `hash_encrypted.c` and `aes.*` (3DS titles, which need console keys to decrypt; armcade never decrypts a
dump: `RC_HASH_NO_ENCRYPTED`), `hash_zip.c` (MS-DOS and ArduboyFX archives: `RC_HASH_NO_ZIP`; armcade reads zip
entries itself) and `rc_compat.c` (the C89 and Windows helpers, unused here). The rest of rcheevos (runtime, client,
server API) is not used.

rcheevos is MIT (`LICENSE`). To update: copy the same files from a newer tag and update this note.
