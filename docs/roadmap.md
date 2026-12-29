# Roadmap

What is left for the CLI. What is done is in the [changelog](../CHANGELOG.md); the Decky plugin has its own
repository ([armcade-decky](https://github.com/armcade-dev/armcade-decky)).

## 1. Settings

- [ ] `vsync`, off by default in every emulator that has it, per emulator and per game: gamescope shows whole
  frames, so the emulator's VSync only adds latency. A game that paces worse without it turns it back on.
- [ ] The console's language from Steam's by default, in every emulator with one (Eden, Dolphin, PPSSPP, melonDS,
  Azahar, RPCS3, Xenia, Vita3K), and the region where the console ties them (Switch, 3DS). Eden has neither setting
  yet. The CLI never calls Steam: the plugin passes the language.
- [ ] The player's name from Steam's (the one friends see), set on an emulator's first install, then the
  emulator's: Eden's profile, Xenia's gamertag (today "Armcade"), PPSSPP's nickname, melonDS's firmware, Azahar's
  and RPCS3's user. The plugin passes it too.
- [ ] Folders set in an emulator's config are its own: armcade reads them and never pins its own over them.
  RetroArch's `armcade.cfg` still pins `system_directory`, `savefile_directory` and `savestate_directory` on
  every run; check PPSSPP, Azahar and Dolphin's folders too. (melonDS, DuckStation and Eden: done.)
- [ ] Raw emulator keys from the UI (`eden:Section/key`), for settings the vocabulary does not cover.
- [ ] Device classes (SoC, screen) with tuned presets per emulator in armcade's vocabulary (`render_scale`,
  `vsync`), loaded as data: a shared format with Armada Emulation, each project mapping it to native keys.
- Not settings: speed limit (Steam caps the frame rate; fast-forward belongs to hotkeys) and shader cache (on in
  every emulator, nothing gained turning it off).

## 2. Emulators

Each one is an adapter plus its builds in the catalog, and a system that recognises its games by content.

- **hakuX-lr** (original Xbox): a RetroArch core from [`portare-ch/hakuX-lr`](https://github.com/portare-ch/hakuX-lr)'s
  releases (aarch64 with FEX, x86_64 with KVM, `.sha256` per asset), not the buildbot: the first core with an origin
  of its own. No BIOS nor hard disk image.
  - [ ] Validate on x86_64, with `/dev/kvm` (validated on the Odin).
- **Vita3K** (PS Vita): continuous AppImages (aarch64, x86_64).
  - [ ] Firmware (`PSVUPDAT.PUP`, `PSP2UPDAT.PUP`) through `emulators files add`, installed by Vita3K itself.
  - [ ] Games by `sce_sys/param.sfo`'s `TITLE_ID`: decrypted folders and `.vpk`. Vita3K runs games installed into
    its own `ux0`, so a game must be run from its path without a copy armcade keeps.
  - [ ] Dialogs off, the Steam pad, `render_scale`, `language`, per game too.
  - [ ] Validate on the Odin.
- **ARMSX2** (PS2)
  - [ ] ZSO dumps (LZ4, which Go's standard library lacks).
- **PCSX2** (PS2 on x86_64)
  - [ ] Validate on an x86_64 device (Steam Deck): the AppImage run extracted, the BIOS, the Steam pad, a game's
    settings, RetroAchievements.
- **Banana Native** (Switch and Switch 2 games in NUP files, aarch64)
  - [ ] Validate its first-use setup (the pack tools' download, the `tools` step) on a clean device.
  - [ ] `.nx` archives, which it reads too.
  - [ ] Switch 2 Editions: a Switch game whose update is one keeps its Switch title ID, so it reads as `switch`.
  - [ ] NUP files holding only updates of a base they lack, or add-ons: not games yet. Preparing a game takes the
    ones beside it, so they should be its `extras`, and one added later ask to prepare the game again.
  - [ ] `games prepare` validated on the Odin with the group (a scope of the user's systemd): from the plugin's
    backend, a cancel, an armcade killed while preparing.
  - [ ] The compiling-shaders screen of a game's first start, which upstream now has: seen from Steam on the Odin.
- **Eglantine** (Switch 2, x86_64 first): an emulator derived from Eden, for the devices Banana Native cannot run on.
  Official AppImages (x86_64, aarch64) from
  [`Eglantine-Community/Eglantine`](https://github.com/Eglantine-Community/Eglantine).
  - [ ] Check what Eden's adapter covers: config files, keys and firmware, dialogs off, the Steam pad.
  - [ ] `switch2` defaults to it on x86_64; Banana Native stays the default on aarch64.
  - [ ] Validate on an x86_64 device (Steam Deck): it is early and demanding.
- **Peanuts Native** (Switch, aarch64): a fork of Banana Native with more Switch games, read from NSP and XCI, and a
  second screen for some. Waits for a Linux release
  ([PR 130](https://github.com/igawa6/peanuts-native/pull/130), an AppImage based on Banana Native's).
  - [ ] Its adapter from Banana Native's: `games prepare`, its own packs folder, the user's keys and firmware.
  - [ ] A choice per game; Eden stays the Switch's default.
  - [ ] The second screen on the Thor ([PR 2164](https://github.com/igawa6/peanuts-native/pull/2164)).
- **Eden**: drop Super Mario Bros. Wonder's nightly choice once a release runs it (v0.2.1 aborts it at boot).
- **Dolphin**: RetroAchievements over HTTPS, once its AppImage verifies it (an upstream fix in
  `Common/HttpRequest.cpp`). The Flatpak (`dolphin-flatpak`) already does: checked on the Odin.
- **Disc sets** (multi-disc games as one game, [cli.md](cli.md#disc-sets)): choosing the disc to boot; a core
  that takes no `.m3u` (ClownMDEmu, YabaSanshiro) runs the first disc alone.
- **DuckStation**: PBP, ECM.
- **PPSSPP**: ZSO (LZ4) and PSN `EBOOT.PBP`. Game updates (`PBOOT.PBP` in `PSP/GAME/<ID>/`) once a release
  loads them, which then share the DLC's folder; DLC packs as folders of their own, merged when copied.
- **RPCS3**: x86_64 (another repository), PSN packages.
- **melonDS** (DS)
  - [ ] DS BIOS and firmware as optional system files.
  - [ ] DSi games (DSi mode, its BIOS and NAND).
  - [ ] x86_64.
  - [ ] Our own build (upstream plus the lease commit) if the fork stalls.
- **Azahar** (3DS)
  - [ ] `language`: in the console's binary config save, as Dolphin's `SYSCONF`.
  - [x] Updates and DLC: their CIAs unpacked into `updates.dir` and linked into the SD card.
  - [ ] Games as CIAs: unpacked as updates are, booting their content 0 (an NCCH).
  - [ ] Updates and DLC as `.zcia` (Azahar's compressed CIA), and CIAs copied into `updates.dir` by hand.
  - [ ] Identity of compressed dumps without `titleinfo` (inside the zstd content).
  - [ ] x86_64 (upstream's AppImage as a second origin).
  - [ ] Own build (current Azahar plus the lease patch) if the fork stalls; it also fixes `GHSA-h74v-5mw8-qg8r`.
  - [x] Azahar RF ([`FeralAI/azahar-rf-drm-lease-appimage`](https://github.com/FeralAI/azahar-rf-drm-lease-appimage),
    tuned for Adreno, with the lease) as builds of the adapter, `azahar-rf` and `azahar-rf-rc`: what Armada
    Emulation installs; coordinate ports with Armada rather than build the same fork twice.
  - [ ] Options per build: RF has no OpenGL, and its `resolution_factor` takes quarter steps.
  - [ ] RF's defaults in `config specs` (`async_shaders` is on in RF, off upstream).
  - [x] Validate Azahar RF on the Odin: install (stable and RC) and Mario Kart 7 played and quit.
  - [ ] Azahar RF's settings round-trip on the Odin, and its lease on the Duo.
  - [ ] RetroAchievements.
  - [ ] Validate on the Odin.
- **Xenia Edge** (Xbox 360)
  - [ ] Games on Demand and XBLA packages (STFS), title updates and DLC into `content/`.
  - [ ] Titles from a title database (an XEX holds none).
- **RetroArch**
  - [ ] More cores' options, their tables checked against each core's options dumped offline.
  - [ ] The recommended shaders on a device weaker than the Odin 3, where only the CRT ones were timed.
  - [ ] Arcade and Neo Geo, PC Engine CD.
  - [x] Saturn on the Retroid Nova: Panzer Dragoon Saga, a set of four discs, recognised, found by
    RetroAchievements, started with Beetle Saturn and closed leaving its saves; a missing BIOS told and added.
  - [ ] Saturn on the Odin: Beetle Saturn at full speed in a demanding game (else YabaSanshiro is the default), both
    cores quitting on SIGTERM, YabaSanshiro under gamescope (it has run on no device), changing discs from the pad.
  - [x] System files a core needs for one of its platforms alone (a Mega-CD BIOS), in `doctor` and
    `emulators files list --system`.
  - [ ] File names a single core accepts (PicoDrive's older Mega-CD BIOS names): the lookup does not know the core, so
    adding them for all would report Genesis Plus GX ready with a file it cannot read.
  - [ ] System files a game needs of its own, among `games show`'s problems: the BIOS of its region (Beetle Saturn
    and the Mega-CD cores load a game with no other), an arcade game's.
  - [ ] Each game's core and problems in `games list --long`: the plugin joins `doctor` and the listing itself.
  - [ ] Saturn: the saves Beetle Saturn names after the content besides its `.srm` (`.bcr`, `.smpc`) carried to a
    set; `psx_bios` told by content, not size (a `saturn_bios.bin` in `system/` is taken for one).
  - [ ] Saturn: `render_scale` for YabaSanshiro, a recommended shader, the ROM cartridges, ST-V.
  - [ ] Cores that ignore SIGTERM (melonDS DS hangs unloading itself) before they are recommended.
  - [ ] Try `retroarch-system` with a distribution's package; a nightly build (`retroarch-nightly`), which shares
    the cores and resources as any build does.

## 3. Compressed discs

CHD saves space on DVD systems (PS2, Xbox). libchdr only reads CHDs: writing one needs a CHD v5 writer of our own
(hunks compressed with zlib or zstd, its map) or `chdman` alongside armcade.

- [ ] `games compress <path> --to <folder>`: an ISO into a CHD, as a job with progress, checked by reading it back;
  the ISO is kept unless `--remove`.
- [ ] `games decompress <path>`: a CHD of a DVD back into an ISO (libchdr already reads it).
- [ ] A game's choices and settings follow it when its identity does not change.
- [ ] CD images (BIN/CUE) into CHD and back, with their tracks.

## 4. RetroAchievements

A game's achievements hang on the hash of its dump, which each emulator computes with `rcheevos`; a dump with
another hash shows none (Crash Bandicoot 3 in [retroachievements.md](retroachievements.md)). Knowing it before
running tells the player whether a game has achievements and which dump to look for.

- [ ] The hash of a game checked on a device for uncompressed carts, BIN/CUE, ISO and CSO discs and the Famicom
  Disk System (zips and CHDs are, in [retroachievements.md](retroachievements.md#validated)).
- [ ] Plugin: `ra hash` after an import (the library's progress and Steam's game page are done).
- [ ] Validate on a device: `allprogress` (hardcore within unlocked, zero-progress games, `[]`, size and time, `c=81`),
  refused-token answers, its `Achievements` against the listing and the core set, ~20 serial requests (429?),
  `systemgames` entries with no achievements, the array order against the site.
- [ ] `hardcore` as armcade's choice, written into every emulator.

## 5. Controllers

- [ ] Profiles: named controller profiles, loaded per emulator and per game.
- [ ] Hotkeys: a common combination to quit or open the emulator menu.
- [ ] More than one player.

## 6. Emulators installed by other tools

Armada Emulation (ArmadaOS' Decky plugin) installs emulators too: Flatpaks and AppImages in `~/Applications`. Armcade
runs them without managing them, as it does system builds.

- [x] Flatpak builds (`<name>-flatpak`, by app ID) of Dolphin, PPSSPP, melonDS, Azahar, Eden and DuckStation, found
  by their deploy and run with `flatpak run`; install, update and remove are the other tool's (`emulator_unmanaged`).
  Not RetroArch (its cores) nor RPCS3 (its firmware install runs outside `run`).
- [ ] Commands that act on the build a problem names (its `build`), whoever installed it:
  - `emulators install <build> --core` for a build armcade does not manage (a system or Flatpak RetroArch): refused
    today, and through the program's name it downloads armcade's own AppImage, which becomes the active build; only
    `run` installs such a core.
  - `emulators files add <id>` where the id is also the program's name (`eden`): with that build not installed it
    falls to the program's active one, so it reports ok and writes to another build's folder.
  - `emulators files add rpcs3-system firmware=…` with the build named: today it runs armcade's own RPCS3, downloading
    it if absent.
- [ ] Installing Flatpaks from armcade. Not planned until an emulator needs it.
- [ ] AppImages in `~/Applications` as external builds, by the names Armada Emulation installs them under
  (`Cemu.AppImage`, `melonDS.AppImage`); version unknown, as for system builds.
- [ ] A marker both tools read saying who manages an emulator, so each shows the other's as such.
- [ ] A tool resetting an emulator's config (Armada Emulation's Reset Configuration replaces the whole file) loses
  armcade's keys: `run` writes the pad and the RetroAchievements account back when they are gone.

## 7. Closing games

Steam closes a game with SIGINT, then SIGTERM a second later. Some emulators do not exit cleanly on it (DuckStation
from its AppImage: handled; RetroArch's melonDS DS core hangs unloading itself).

- [ ] Each adapter says how its emulator quits cleanly (a signal, a hotkey, its own command) and `run` translates
  Steam's signals into it. That needs `run` to stay the emulator's parent, as for mounted builds, without losing
  what `exec` gives Steam (focus, playtime, Exit game).
- [ ] Check with ArmadaOS whether `armada-game-launch` forwards the signals as they are or kills on its own timeout.
- [ ] Eden: on the Odin, the Flatpak's log stops before Exit game with no shutdown lines (its `eden-launcher` script
  runs Eden as a child, without `exec`). Compare with the AppImage; if Eden is killed rather than closed, add it here.

## 8. Saves

Built on the parent `run` of 7: it knows when the game ends.

- [ ] Saves' folders per emulator, read from its config (see 1), listed by a command.
- [ ] Backup after each run: the game's saves, a few versions kept.
- [ ] Sync between devices (a folder the user picks; later a service).

## 9. Updates

- [ ] `self update` installs only a release with the running armcade's `api` (`version --json` of the downloaded
  binary): the plugin runs it on every load, and a release with another `api` would leave the device with a CLI its
  plugin does not understand until the plugin is updated.

## Not now

- Games in groups of processes, as a prepare's tools are (`internal/proc`), to tell what runs and stop all of it:
  Steam already tells the plugin what runs, and closes it.
- Remote catalog: the embedded one is enough.
- DS titles from the ROM's banner: in a zip, reaching it inflates what comes before (1.4–3.4 MiB in four ROMs on the
  Odin, 50–120 ms each in Python), and its lines (`MARIO KART DS` / `Nintendo`) read worse than No-Intro names.
