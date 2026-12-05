# Armcade

Your retro games in the Steam library of SteamOS-like **ARM** handhelds. Pick your game folders; Armcade does the
rest. You never see an emulator.

Think [EmuDeck](https://www.emudeck.com/) or [RetroDECK](https://retrodeck.net/), built for aarch64 devices first
(x86_64 next) running a SteamOS-like session (gamescope + Steam game mode). This repo is the `armcade` CLI; the UI is a
[Decky](https://decky.xyz/) plugin, [armcade-decky](https://github.com/armcade-dev/armcade-decky).

> **Status: early development.** No release yet. Design: [docs/architecture.md](docs/architecture.md); what is
> left: [docs/roadmap.md](docs/roadmap.md).

## Why

Emulation on ARM handhelds works, but getting a game from a ROM folder to a polished Steam entry takes hours of
hand-tuning per emulator: the right AppImage for your kernel, controller names that differ between SDL versions,
inverted axes, launch flags that hide the emulator UI, per-game controller profiles, language settings buried in
binary system files, Steam shortcuts that only stick with Steam closed. Armcade turns that knowledge into defaults.

## What it will do

| | |
|---|---|
| **Library** | Pick your folders (internal or external disks); Armcade detects each game's system and the plugin adds it to Steam with a clean title and artwork ([SteamGridDB](https://www.steamgriddb.com/) API key required for artwork). Multi-disc games show up as one game. |
| **Launch** | Every game starts through `armcade run <path>`: checks the file, the emulator and the system files are there, then hands over to the emulator. Works without Steam too. |
| **Emulators** | Installs and updates emulators as AppImages, only versions tested with Armcade, checked against a published sha256, without touching your settings. |
| **Defaults** | Controller mapped, fullscreen, no emulator windows, language taken from Steam, resolution fitted to the screen. |
| **Settings** | In plain words from Steam's UI, per emulator, with per-game overrides (quality, widescreen, controls). No config files. |
| **RetroAchievements** | Sign in once; every supported emulator uses the same account. |

No Steam restarts: shortcuts are managed live through Steam's client API.

## Systems (first wave)

| System | Emulator |
|---|---|
| PlayStation | [DuckStation](https://github.com/stenzek/duckstation) |
| PlayStation 2 | [ARMSX2](https://github.com/ARMSX2/ARMSX2) |
| PSP | [PPSSPP](https://www.ppsspp.org/) |
| PlayStation 3 | [RPCS3](https://rpcs3.net/) |
| GameCube, Wii | [Dolphin](https://dolphin-emu.org/) |
| Nintendo DS | [melonDS](https://melonds.kuribo64.net/) |
| Nintendo 3DS | [Azahar](https://azahar-emu.org/) |
| Nintendo Switch | [Eden](https://git.eden-emu.dev/eden-emu/eden) |
| NES, SNES, Game Boy (Color, Advance), N64, Virtual Boy, Mega Drive, Master System, Game Gear, SG-1000, Mega-CD, 32X, Dreamcast, PC Engine, Atari 2600, 7800 and Lynx, Neo Geo Pocket (Color), WonderSwan (Color) | [RetroArch](https://www.retroarch.com/), with the libretro core you pick per system or per game |

## Devices

| Device | OS | Status |
|---|---|---|
| AYN Thor | [ArmadaOS](https://armadaos.dev/) | Reference device |
| AYN Odin 3 | [ArmadaOS](https://armadaos.dev/) | Test device |
| Retroid Pocket Duo | [ArmadaOS](https://armadaos.dev/) | Test device (dual screen) |

Any aarch64 SteamOS-like system with Decky Loader should work; device specifics (page size, controller names) are
detected, not hard-coded.

## What it won't do

Armcade never downloads games, BIOS, firmware or keys. Bring dumps of games and consoles you own.

## Legal

Armcade is licensed under the [GNU GPL v3 only](LICENSE) (SPDX: `GPL-3.0-only`). Emulators are downloaded from
their own projects and keep their own licenses; Armcade does not redistribute them. Third-party Go modules and
their licenses are listed in the release notices.

Armcade is not affiliated with or endorsed by Valve, Nintendo, Sony, the emulator projects, RetroAchievements or
SteamGridDB. Trademarks belong to their owners.
