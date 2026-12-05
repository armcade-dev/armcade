<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/armcade-mark-on-dark.svg">
    <img src="docs/assets/armcade-mark-on-light.svg" alt="Armcade" width="112">
  </picture>
</p>

<h1 align="center">armcade</h1>

<p align="center">
  <strong>Your retro games, in Steam.</strong><br>
  Pick your folders. Armcade does the rest. You never see an emulator.
</p>

<p align="center">
  <a href="https://github.com/armcade-dev/armcade/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/armcade-dev/armcade?label=release&color=ff3d7f&labelColor=17122f"></a>
  <a href="https://github.com/armcade-dev/armcade/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/armcade-dev/armcade/ci.yml?branch=main&label=ci&labelColor=17122f"></a>
  <a href="LICENSE"><img alt="License: GPL-3.0-only" src="https://img.shields.io/badge/license-GPL--3.0--only-9b3dff?labelColor=17122f"></a>
</p>

---

Armcade puts your retro games in the Steam library of SteamOS-like **ARM** handhelds: a gamescope session with
Steam in game mode, aarch64 first, x86_64 too. Think [EmuDeck](https://www.emudeck.com/) or
[RetroDECK](https://retrodeck.net/), built for ARM.

This repository is the `armcade` CLI: it recognises games, installs and configures emulators and runs games. The UI
is a [Decky](https://decky.xyz/) plugin, [armcade-decky](https://github.com/armcade-dev/armcade-decky), which adds
your games to Steam and calls the CLI for everything else.

> **Status: early.** Releases are `0.x`: the CLI's JSON contract may still change between minor versions.

## Why

Emulation on ARM handhelds works, but getting a game from a ROM folder to a polished Steam entry takes hours of
hand-tuning per emulator: the right build for your kernel, controller names that differ between SDL versions,
launch flags that hide the emulator's windows, language settings buried in binary system files, Steam shortcuts that
only stick with Steam closed. Armcade turns that knowledge into defaults.

## What it does

| | |
|---|---|
| **Library** | Recognises each game by its content, not its name or folder, and gives it a clean title. The plugin adds it to Steam, with artwork from [SteamGridDB](https://www.steamgriddb.com/) (an API key of your own). |
| **Launch** | Every game starts with `armcade run <path>`: it checks the game, its emulator and the system files, installs the emulator (and core) when missing, then hands over. Shortcuts keep working without the plugin. |
| **Emulators** | Installs and updates each emulator from its own releases, or uses the one your system installed. |
| **Defaults** | Player 1 on Steam's controller, fullscreen, no dialog a controller cannot answer. |
| **Settings** | In plain words, per emulator and per game: resolution, aspect ratio, widescreen, language, region. |
| **RetroAchievements** | Sign in once; every emulator that supports it uses the account. |

## Systems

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

Dual-screen handhelds get the DS and 3DS bottom screen on their second panel, with touch.

## Devices

| Device | OS | Status |
|---|---|---|
| AYN Thor | [ArmadaOS](https://armadaos.dev/) | Reference device |
| AYN Odin 3 | [ArmadaOS](https://armadaos.dev/) | Tested |
| Retroid Pocket Duo | [ArmadaOS](https://armadaos.dev/) | Tested (dual screen) |

Any SteamOS-like system with Decky Loader should work: device specifics (page size, controllers, screens) are
detected, not hard-coded.

## Install

The Decky plugin will bundle the CLI. Until it is released, or to use the CLI on its own, take the static binary of the
[latest release](https://github.com/armcade-dev/armcade/releases/latest); it has no dependencies:

```sh
mkdir -p ~/.local/share/armcade/bin
curl -fL -o ~/.local/share/armcade/bin/armcade \
  "https://github.com/armcade-dev/armcade/releases/latest/download/armcade-linux-$(uname -m)"
chmod +x ~/.local/share/armcade/bin/armcade
```

`~/.local/share/armcade/bin/armcade` is the path every Steam shortcut runs. Each release lists the files'
checksums in `SHA256SUMS`. From then on, `armcade self update` installs each new release, checked against them
(`--check` only says whether there is one).

## Use

```sh
armcade doctor                                 # what each system needs: emulator, system files, Vulkan, space
armcade games list ~/ROMs --long               # every game in the folder and below, recognised by content
armcade games show ~/ROMs/snes/"ActRaiser (USA).zip"
armcade run ~/ROMs/snes/"ActRaiser (USA).zip"  # installs its emulator and core if missing, then plays it
armcade config specs --emulator dolphin        # an emulator's settings and their values
```

Every command takes `--json` for programs. [docs/cli.md](docs/cli.md) has the commands, their output and the error
codes.

## Documentation

- [Architecture](docs/architecture.md): the CLI and the plugin, and how they talk.
- [CLI](docs/cli.md): commands, JSON contract, error codes.
- [Emulators](docs/emulators.md): what Armcade sets up in each one, and why.
- [RetroAchievements](docs/retroachievements.md): how each emulator signs in.
- [Roadmap](docs/roadmap.md): what is left.
- [Changelog](CHANGELOG.md).

## What it won't do

Armcade never downloads games, BIOS, firmware or keys. Bring dumps of games and consoles you own.

## Legal

Armcade is licensed under the [GNU GPL v3 only](LICENSE) (SPDX: `GPL-3.0-only`). Emulators are downloaded from
their own projects and keep their own licenses; Armcade does not redistribute them.

Armcade is not affiliated with or endorsed by Valve, Nintendo, Sony, the emulator projects, RetroAchievements or
SteamGridDB. Trademarks belong to their owners.
