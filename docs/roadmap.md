# Roadmap

What is left for the CLI. What is done is in the [changelog](../CHANGELOG.md); the Decky plugin has its own
repository ([armcade-decky](https://github.com/armcade-dev/armcade-decky)).

## 1. Checks on real games

- [ ] Switch identity against the real collection (the WD disk, read-only): every NSP and XCI gets its ID, matching
  Eden's.
- [ ] Eden v0.2.1 aborts Super Mario Bros. Wonder at boot, the nightly runs it (checked on the Odin in the log
  only). Check it on screen; drop the game's nightly choice once a release fixes it.
- [ ] RetroAchievements in ARMSX2, Dolphin and PPSSPP with a real account, signed in by `ra login`.
- [ ] DuckStation, PPSSPP and melonDS on the single-screen Odin.

## 2. Settings

- [ ] VSync off in every emulator, set by armcade rather than a setting: gamescope shows whole frames, so the
  emulator's VSync only adds latency. Check frame pacing on the Odin (one game per emulator, on and off) first.
- Not settings: speed limit (Steam caps the frame rate; fast-forward belongs to hotkeys) and shader cache (on in
  every emulator, nothing gained turning it off).

## 3. Emulators

Each one is an adapter plus its builds in the catalog, and a system that recognises its games by content.

- **hakuX-lr** (original Xbox): a RetroArch core from [`portare-ch/hakuX-lr`](https://github.com/portare-ch/hakuX-lr)'s
  releases (aarch64 with FEX, x86_64 with KVM, `.sha256` per asset), not the buildbot: the first core with an origin
  of its own. No BIOS nor hard disk image.
  - [ ] XISO, Redump ISO and CHD recognised, the title ID from the default XBE's certificate.
  - [ ] Installed and updated like a buildbot core (`emulators list`, `--core`, `emulators update`).
  - [ ] `render_scale` through its options; widescreen and 60 fps patches are RetroArch cheats, not settings.
  - [ ] Validate on the Odin (aarch64 needs glibc 2.38) and, with `/dev/kvm`, on x86_64.
- **Vita3K** (PS Vita): continuous AppImages (aarch64, x86_64).
  - [ ] Firmware (`PSVUPDAT.PUP`, `PSP2UPDAT.PUP`) through `emulators files add`, installed by Vita3K itself.
  - [ ] Games by `sce_sys/param.sfo`'s `TITLE_ID`: decrypted folders and `.vpk`. Vita3K runs games installed into
    its own `ux0`, so a game must be run from its path without a copy armcade keeps.
  - [ ] Dialogs off, the Steam pad, `render_scale`, `language`, per game too.
  - [ ] Validate on the Odin.
- **ARMSX2** (PS2)
  - [ ] Per-game settings (files named after the game's ELF CRC), `aspect_ratio` and `widescreen` included.
  - [ ] CSO and ZSO dumps.
- **PCSX2** (PS2 on x86_64): ARMSX2's upstream, the most compatible and maintained PS2 emulator. Official AppImages
  (x86_64 only): builds `pcsx2` (stable releases) and `pcsx2-nightly` (pre-releases); `ps2` defaults to it on x86_64.
  - [ ] One adapter with ARMSX2, the root apart: both keep `inis/PCSX2.ini` (PCSX2 under `$XDG_CONFIG_HOME/PCSX2`),
    so the BIOS, dialogs off, the Steam pad, settings and RetroAchievements carry over.
  - [ ] Check the `[UI]` keys and the settings version against PCSX2's, which may run ahead of the fork's.
  - [ ] Validate on an x86_64 device (Steam Deck).
- **Dolphin**: RetroAchievements over HTTPS, once its AppImage verifies it (an upstream fix in
  `Common/HttpRequest.cpp`).
- **DuckStation**: `.m3u` multi-disc games, PBP, ECM.
- **PPSSPP**: ZSO (LZ4) and PSN `EBOOT.PBP`.
- **RPCS3**: x86_64 (another repository), PSN packages.
- **melonDS** (DS)
  - [ ] DS BIOS and firmware as optional system files.
  - [ ] DSi games (DSi mode, its BIOS and NAND).
  - [ ] x86_64.
  - [ ] Our own build (upstream plus the lease commit) if the fork stalls.
  - [ ] Titles from the ROM's banner.
- **Azahar** (3DS)
  - [ ] `language`: in the console's binary config save, as Dolphin's `SYSCONF`.
  - [ ] CIA install, with updates and DLC.
  - [ ] Identity of compressed dumps without `titleinfo` (inside the zstd content).
  - [ ] x86_64 (upstream's AppImage as a second origin).
  - [ ] Own build (current Azahar plus the lease patch) if the fork stalls; it also fixes `GHSA-h74v-5mw8-qg8r`.
  - [ ] RetroAchievements.
  - [ ] Validate on the Odin.
- **Xenia Edge** (Xbox 360)
  - [ ] Validate on a device: boot, the profile armcade writes, Turnip.
  - [ ] Games on Demand and XBLA packages (STFS), title updates and DLC into `content/`.
  - [ ] Titles from a title database (an XEX holds none).
- **RetroArch**
  - [ ] Per game, in RetroArch's game options files; more cores and settings (`aspect_ratio`), their tables checked
    against each core's options dumped offline.
  - [ ] Shaders (a CRT filter) as a setting.
  - [ ] Saturn, arcade and Neo Geo, PC Engine CD; `.m3u` multi-disc games.
  - [ ] Cores that ignore SIGTERM (melonDS DS hangs unloading itself) before they are recommended.
  - [ ] Try `retroarch-system` with a distribution's package; a nightly build (`retroarch-nightly`), which shares
    the cores and resources as any build does.

## 4. Compressed discs

CHD saves space on DVD systems (PS2, Xbox). libchdr only reads CHDs: writing one needs a CHD v5 writer of our own
(hunks compressed with zlib or zstd, its map) or `chdman` alongside armcade.

- [ ] `games compress <path> --to <folder>`: an ISO into a CHD, as a job with progress, checked by reading it back;
  the ISO is kept unless `--remove`.
- [ ] `games decompress <path>`: a CHD of a DVD back into an ISO (libchdr already reads it).
- [ ] A game's choices and settings follow it when its identity does not change.
- [ ] CD images (BIN/CUE) into CHD and back, with their tracks.

## 5. RetroAchievements

A game's achievements hang on the hash of its dump, which each emulator computes with `rcheevos`; a dump with
another hash shows none (Crash Bandicoot 3 in [retroachievements.md](retroachievements.md)). Knowing it before
running tells the player whether a game has achievements and which dump to look for.

- [ ] The hash of a game as RetroAchievements computes it, per system: `rcheevos`' `rc_hash` linked through cgo, as
  libchdr is, so it matches the emulators' for every format (CHD, CSO, RVZ, a disc's executable, a ROM's header).
- [ ] `games show` gives it, with its RetroAchievements game ID and achievement count looked up online (cached),
  and a problem when the hash is unknown: a dump RetroAchievements does not support.
- [ ] `hardcore` as armcade's choice, written into every emulator.

## 6. Controllers

- [ ] Profiles: named controller profiles, loaded per emulator and per game.
- [ ] Hotkeys: a common combination to quit or open the emulator menu.
- [ ] More than one player.

## Not now

- Remote catalog: the embedded one is enough.
- Flatpak builds of an emulator: they fit the build model when needed, as system builds (`<name>-system`) did.
