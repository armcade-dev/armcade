# Roadmap

What is left for the CLI, in order: each step builds on the one before. The Decky plugin has its own repository
([armcade-decky](https://github.com/armcade-dev/armcade-decky)).

## 1. Switch game identity

Per-game settings need every game's title ID, and XCI is as common as NSP. Today the ID comes from an NSP's ticket,
its plain `.cnmt.xml` or the file name; an XCI, or an NSP with neither, has none.

- [x] `internal/switchfs`: read-only Switch formats, knowing nothing of armcade.
  - PFS0 (NSP, NSZ), moved out of `systems/switch.go`.
  - HFS0 (XCI, XCZ): root partitions, `secure` partition.
  - NCA header: AES-XTS with Nintendo's sector tweak, on `crypto/aes`; program ID and content type.
- [x] `systems.Switch` takes the `header_key` when there is one: ticket → cnmt → NCA header → file name. Without keys
  it works as today.
- [x] The CLI reads `header_key` from the installed `prod_keys` once per command and passes it down.
- [ ] Check against the real collection (the WD disk, read-only): every NSP and XCI gets its ID, matching Eden's.

## 2. Per-game settings

- [x] `config specs|get|set|unset --emulator <e> --game <path>`: the game's identity picks the adapter's per-game file
  (Eden: `custom/<TITLEID>.ini` with `key\use_global=false`; Dolphin: `GameSettings/<ID>.ini`).
- [x] `game` scope in the specs: each setting says whether it can be set per game.
- [x] `specs --game` shows the effective value and whether it is the game's own or the emulator's.
- [x] `unset --game` removes the override.
- [x] A game without identity: a coded error (`game_unidentified`); its emulator's settings still apply.

## 3. More settings

Unified keys only where they mean the same in every emulator; the rest stay emulator-specific.

- [x] Asynchronous shaders (`async_shaders`: Eden `use_asynchronous_shaders`, Dolphin hybrid ubershaders).
- [x] CPU backend (Eden `cpu_backend`: NCE / Dynarmic), per game: the TOTK case.
- [x] Aspect ratio (`aspect_ratio`: `auto`, `4:3`, `16:9`, `stretch`), per game: 4:3 games on a 16:9 screen.
  Dolphin, ARMSX2 (not per game yet), DuckStation; not Eden nor PPSSPP (Switch and PSP are 16:9 already).
- [x] Widescreen (`widescreen`: Dolphin's hack for a GameCube game, ARMSX2's patches, not per game yet,
  DuckStation's hack): without it, a 16:9 `aspect_ratio` only stretches the picture.
- [x] GPU accuracy (Eden `gpu_accuracy`: low, medium, high), per game: some games need `high`.
- [ ] VSync off in every emulator, set by armcade rather than a setting: gamescope shows whole frames, so the
  emulator's VSync only adds latency. Check frame pacing on the Odin (one game per emulator, on and off) first.
- Not settings: speed limit (Steam caps the frame rate; fast-forward belongs to hotkeys) and shader cache (on in
  every emulator, nothing gained turning it off).

## 4. Missing commands

- [x] `games show <path>`: system, identity, emulator, effective settings, what is missing to run.
- [x] `emulators show <name>`: versions, system files in detail.
- [x] `doctor`: everything checked, problems listed.
- [x] `device show`: page size, controllers, screen.
- [x] `logs [--follow]`.
- [x] `self uninstall --yes`.

## 5. Next emulators

Each one is an adapter plus its builds in the catalog, and a system that recognises its games by content.

- [ ] **Eden**: v0.2.1 aborts Super Mario Bros. Wonder at boot, the nightly runs it (checked on the Odin in the
  log only). Check it on screen; drop the game's nightly choice once a release fixes it.
- [x] **Dolphin** (GameCube, Wii): builds `dolphin` and `dolphin-dev`; recognise RVZ, ISO, GCZ, WBFS by game ID;
  language per system (GameCube and Wii store it differently); per-game `GameSettings/<ID>.ini`; Steam's pad.
  - [x] Validated on the Odin: Mario Kart Wii with the pad (evdev), render scale, language, async shaders.
- [ ] **ARMSX2** (PS2) on aarch64: BIOS as a required system file; disc serial as identity; builds `armsx2` and
  `armsx2-nightly`; `render_scale`.
  - [x] Steam's pad.
  - [x] Language: set in the PS2's own menu, booted with `run --bios ps2` (kept in the BIOS's `.nvm`).
  - [ ] Per-game settings (files named after the game's ELF CRC).
  - [x] CHD dumps, through libchdr.
  - [ ] CSO and ZSO dumps.
  - [x] Validated on the Odin: Gradius V (CHD) with the pad, BIOS, render scale.
  - [ ] PCSX2 for x86_64.
- [x] No dialog over games: each emulator's first-run, quit-confirmation, update and panic dialogs kept off
  (Dolphin `-C` overrides, Eden and ARMSX2 prepared before each run).
- [x] **RetroAchievements**: `retroachievements login|status|logout` ([design](retroachievements.md)), the
  account written into ARMSX2, Dolphin (over HTTP: its AppImage cannot reach HTTPS), DuckStation and PPSSPP.
  - [x] DuckStation validated with a real account (Retroid Pocket Duo).
  - [ ] Validate ARMSX2, Dolphin and PPSSPP with a real account, signed in by `ra login`.
  - [ ] `hardcore` as armcade's choice, written into every emulator.
  - [ ] Dolphin over HTTPS, once its AppImage verifies it (an upstream fix in `Common/HttpRequest.cpp`).
- [x] **DuckStation** (PlayStation): rolling `latest` and `preview` AppImages (aarch64, x86_64); BIN/CUE, CHD, ISO by
  serial; BIOS as a required system file; `controller`, `render_scale`, per game too; `run --bios psx`.
  - [ ] `.m3u` multi-disc games, PBP, ECM.
  - [x] Validated on the Retroid Pocket Duo: both screens, touch, the Steam pad, 3x.
  - [ ] Validate on the single-screen Odin.
- [x] **PPSSPP** (PSP): official AppImages (aarch64, x86_64); ISO, CSO, CHD by `PARAM.SFO`'s `DISC_ID`;
  `render_scale` and `language`, per game too.
  - [ ] ZSO (LZ4) and PSN `EBOOT.PBP`.
  - [ ] Validate on the Odin.
- [x] **RPCS3** (PS3): AppImages (aarch64, x86_64); JB folders and ISOs by `PARAM.SFO`'s `TITLE_ID`; dialogs off.
  - [x] Firmware through `emulators files add`, installed by RPCS3 itself, headless.
  - [x] Settings (`config.yml`, per game too) and the Steam pad (evdev).
  - [x] A missing disc key as a problem (`disc_key_missing`).
  - [ ] x86_64 (another repository), PSN packages.
- [x] **melonDS** (DS): the `drm-leasing` build of `virtudude/melonDS` (aarch64), which draws the bottom screen
  on a dual-screen handheld's second panel; `.nds` and zipped ROMs by the header's game code; `controller`,
  `language`, `render_scale`, `renderer`, `screen_layout`.
  - [x] Validated on the Retroid Pocket Duo: both screens, touch, the Steam pad, saves.
  - [ ] Validate on the single-screen Odin.
  - [ ] DS BIOS and firmware as optional system files.
  - [ ] DSi games (DSi mode, its BIOS and NAND).
  - [ ] x86_64.
  - [ ] Our own build (upstream plus the lease commit) if the fork stalls.
  - [ ] Titles from the ROM's banner.
- [x] **Azahar** (3DS): the `drm-leasing` AppImage (aarch64), bottom screen on a dual-screen handheld's second panel
  with touch; NCSD, NCCH, 3DSX and compressed forms by program ID; encrypted dumps refused (`game_encrypted`);
  `controller`, `render_scale` (3 on install), `region`, `async_shaders`, `graphics_api`, `screen_layout`.
  - [ ] `language`: in the console's binary config save, as Dolphin's `SYSCONF`.
  - [ ] CIA install, with updates and DLC.
  - [ ] Identity of compressed dumps without `titleinfo` (inside the zstd content).
  - [ ] x86_64 (upstream's AppImage as a second origin).
  - [ ] Own build (current Azahar plus the lease patch) if the fork stalls; it also fixes `GHSA-h74v-5mw8-qg8r`.
  - [ ] RetroAchievements.
  - [ ] Validate on the Odin.

- [x] **RetroArch** (classic consoles): one emulator, the frontend as an AppImage
  (`pkgforge-dev/RetroArch-AppImage-Enhanced`, aarch64 and x86_64) or the system's, all its builds sharing its menu
  assets, core info, shaders and cores (`retroarch_cores.json` recommends them); the libretro core chosen per system
  and per game, the recommended ones first, installed from the buildbot by `run`; NES, SNES, Game Boy, GBA, N64, Virtual Boy, Mega Drive, 32X, Master System, Game Gear, SG-1000, Sega CD,
  Dreamcast, PC Engine, Atari 2600/7800/Lynx, Neo Geo Pocket and WonderSwan recognised; `controller`; the cores'
  BIOS; RetroAchievements.
  - [x] The core dropdown in the plugin (`emulators list` cores, `--core`).
  - [x] Validate on a device through `armcade run` from a Steam shortcut: the Ozone menu, Steam's pad, the exit.
  - [x] Settings of a core through its options (`config --core`: `render_scale`, `widescreen` for SwanStation,
    Mupen64Plus-Next and Flycast).
  - [ ] Per game, in RetroArch's game options files; more cores and settings (`aspect_ratio`), their tables checked
    against each core's options dumped offline.
  - [ ] Shaders (a CRT filter) as a setting.
  - [ ] Saturn, arcade and Neo Geo, PC Engine CD; `.m3u` multi-disc games.
  - [ ] Cores that ignore SIGTERM (melonDS DS hangs unloading itself) before they are recommended.
  - [ ] Try `retroarch-system` with a distribution's package; a nightly build (`retroarch-nightly`), which shares
    the cores and resources as any build does.

## 6. Controllers

To review: what armcade sets today is `controller=steam`, player 1 bound to Steam's virtual gamepad in Eden.

- [ ] Every emulator bound to Steam's virtual gamepad the same way.
- [ ] Profiles: named controller profiles, loaded per emulator and per game.
- [ ] Hotkeys: a common combination to quit or open the emulator menu.
- [ ] More than one player.

## 7. Updating armcade

- [x] `self update [--check] [--version <v>]`: the CLI updates itself from its GitHub releases, checked against
  `SHA256SUMS` and swapped atomically, for use without Decky.
- [ ] The plugin copies its bundled CLI only when it is newer than the installed one (`version --json`), so it never
  downgrades a CLI updated this way.

## Not now

- Remote catalog: the embedded one is enough.
- System or Flatpak builds of an emulator: they fit the build model when needed (a source type per build, a command
  prefix to launch, a config location per build).
