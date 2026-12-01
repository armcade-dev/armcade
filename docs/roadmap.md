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
- [ ] Candidates to review: GPU accuracy, VSync, speed limit, aspect ratio, shader cache.

## 4. Missing commands

- [x] `games show <path>`: system, identity, emulator, effective settings, what is missing to run.
- [x] `emulators show <name>`: versions, system files in detail.
- [x] `doctor`: everything checked, problems listed.
- [x] `device show`: page size, controllers, screen.
- [x] `logs [--follow]`.
- [x] `self uninstall --yes`.

## 5. Next emulators

Each one is an adapter plus its builds in the catalog, and a system that recognises its games by content.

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
  account written into ARMSX2 and PPSSPP (Eden has no achievements; Dolphin's AppImage cannot reach HTTPS).
  - [ ] Validate on the Odin with a real account.
  - [ ] `hardcore` as armcade's choice, written into every emulator.
  - [ ] DuckStation: its token is encrypted with a key from `/etc/machine-id` and the user.
  - [ ] Dolphin, once its AppImage verifies HTTPS (an upstream fix in `Common/HttpRequest.cpp`).
- [x] **DuckStation** (PlayStation): rolling `latest` and `preview` AppImages (aarch64, x86_64); BIN/CUE, CHD, ISO by
  serial; BIOS as a required system file; `controller`, `render_scale`, per game too; `run --bios psx`.
  - [ ] `.m3u` multi-disc games, PBP, ECM.
  - [ ] Validate on the Odin.
- [x] **PPSSPP** (PSP): official AppImages (aarch64, x86_64); ISO, CSO, CHD by `PARAM.SFO`'s `DISC_ID`;
  `render_scale` and `language`, per game too.
  - [ ] ZSO (LZ4) and PSN `EBOOT.PBP`.
  - [ ] Validate on the Odin.
- [ ] **hakuX** (Xbox) on aarch64: HLE, so no BIOS, MCPX ROM or HDD image; ISO and XISO; title ID from the disc's
  `default.xbe` certificate. No Linux release upstream: our port (branch `eg/linux-aarch64` of a hakuX clone) runs
  Halo's menu headless on the Odin at full speed. Left before an adapter:
  - [ ] SDL3 front end: window (under gamescope), controller input, audio.
  - [ ] Zero-copy guest RAM through `VK_EXT_external_memory_host` (Turnip has it).
  - [ ] Where the builds come from: our fork's releases, or upstream if it takes the port.

## 6. Controllers

To review: what armcade sets today is `controller=steam`, player 1 bound to Steam's virtual gamepad in Eden.

- [ ] Every emulator bound to Steam's virtual gamepad the same way.
- [ ] Profiles: named controller profiles, loaded per emulator and per game.
- [ ] Hotkeys: a common combination to quit or open the emulator menu.
- [ ] More than one player.

## Not now

- Remote catalog: the embedded one is enough.
- System or Flatpak builds of an emulator: they fit the build model when needed (a source type per build, a command
  prefix to launch, a config location per build).
