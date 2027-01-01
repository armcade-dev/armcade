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

<p align="center">
  <a href="https://armcade.dev">armcade.dev</a> ·
  <a href="https://armcade.dev/cli">CLI reference</a> ·
  <a href="https://discord.gg/xChZfWQVYz">Discord</a>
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
| **Library** | Recognises each game by its content, not its name or folder, and gives it a clean title; a multi-disc game (GameCube, PlayStation, Mega-CD, Saturn, Dreamcast) is one game, its discs a playlist the emulator swaps. The plugin adds it to Steam, with artwork from [SteamGridDB](https://www.steamgriddb.com/) (an API key of your own). |
| **Launch** | Every game starts with `armcade run <path>`: it checks the game, its emulator and the system files, installs the emulator (and core) when missing, then hands over. Shortcuts keep working without the plugin. |
| **Emulators** | Installs and updates each emulator from its own releases, or uses the one your system or a Flatpak installed. Opened on its own menus, for what Armcade has no setting for, its game list shows your games. |
| **Defaults** | Player 1 on Steam's controller, fullscreen, no dialog a controller cannot answer. |
| **Settings** | In plain words, per emulator, per platform or RetroArch core where the emulator tells them apart, and per game: resolution, aspect ratio, widescreen, language, region, and RetroArch's screen filters (CRT, LCD). |
| **RetroAchievements** | Sign in once; every emulator that supports it uses the account, and the plugin shows each game's progress in Steam. |

## Systems

| System | Emulator |
|---|---|
| PlayStation | [DuckStation](https://github.com/stenzek/duckstation) |
| PlayStation 2 | [ARMSX2](https://github.com/ARMSX2/ARMSX2) (ARM), [PCSX2](https://pcsx2.net/) (x86_64) |
| PSP | [PPSSPP](https://www.ppsspp.org/) |
| PlayStation 3 | [RPCS3](https://rpcs3.net/) |
| GameCube, Wii | [Dolphin](https://dolphin-emu.org/) |
| Nintendo DS | [melonDS](https://melonds.kuribo64.net/) |
| Nintendo 3DS | [Azahar RF](https://github.com/rfandango/azahar-rf), the Adreno-tuned build of [Azahar](https://azahar-emu.org/) |
| Nintendo Switch | [Eden](https://git.eden-emu.dev/eden-emu/eden); `.nup` files, [Banana Native](https://git.eden-emu.dev/Wick3dPhant0m/BananaNative); on aarch64, chosen per game, [Peanuts Native](https://github.com/armcade-dev/peanuts-native-linux) (experimental) |
| Nintendo Switch 2 | [Banana Native](https://git.eden-emu.dev/Wick3dPhant0m/BananaNative), `.nup` files, the games its build supports |
| Xbox | [hakuX-lr](https://github.com/portare-ch/hakuX-lr), a libretro core, in RetroArch |
| Xbox 360 | [Xendroid+](https://github.com/phforner0/Xendroid-Plus) (ARM), [Xenia Edge](https://github.com/has207/xenia-edge) |
| NES, SNES, Game Boy (Color, Advance), N64, Virtual Boy, Mega Drive, Master System, Game Gear, SG-1000, Mega-CD, 32X, Saturn, Dreamcast, PC Engine, Atari 2600, 7800 and Lynx, Neo Geo Pocket (Color), WonderSwan (Color) | [RetroArch](https://www.retroarch.com/), with the libretro core you pick per system or per game |

Dual-screen handhelds get the DS and 3DS bottom screen on their second panel, with touch. On x86_64, Armcade does not
install a Nintendo DS or 3DS emulator yet.

## Devices

| Device | OS | Status |
|---|---|---|
| AYN Odin 3 Portal | [ArmadaOS](https://armadaos.dev/) | Reference device |
| AYN Odin 3 | [ArmadaOS](https://armadaos.dev/) | Tested |
| AYN Thor | [ArmadaOS](https://armadaos.dev/) | Tested |
| Retroid Pocket 6 | [ArmadaOS](https://armadaos.dev/) | Tested |
| Retroid Pocket Nova | [ArmadaOS](https://armadaos.dev/) | Tested |
| Retroid Pocket Duo | [ArmadaOS](https://armadaos.dev/) | Tested (dual screen) |

Any SteamOS-like system with Decky Loader should work: device specifics (page size, controllers, screens) are
detected, not hard-coded.

## Install

On the handheld, in desktop mode or over SSH:

```sh
curl -fsS https://armcade.dev | sh
```

It installs the [Decky plugin](https://github.com/armcade-dev/armcade-decky), which brings the CLI along. If Steam
has no Decky Loader, it offers to install it first, with Decky's own installer; without Steam, it installs the CLI on
its own. Either way `armcade` lands in `~/.local/share/armcade/bin/armcade`, the path every Steam shortcut runs,
linked from `~/.local/bin`. Every download is checked against its release's `SHA256SUMS`.
[Read the script](https://armcade.dev/install) first if you like; `sh -s -- -y` answers yes to its question.

By hand, the CLI is one static binary with no dependencies:

```sh
mkdir -p ~/.local/share/armcade/bin
curl -fL -o ~/.local/share/armcade/bin/armcade \
  "https://github.com/armcade-dev/armcade/releases/latest/download/armcade-linux-$(uname -m)"
chmod +x ~/.local/share/armcade/bin/armcade
```

From then on, `armcade self update` installs each new release, checked against its checksums (`--check` only says
whether there is one).

## Use

```sh
armcade doctor                                 # what each system needs: emulator, system files, Vulkan, space
armcade games list ~/ROMs --long               # every game in the folder and below, recognised by content
armcade games show ~/ROMs/snes/"ActRaiser (USA).zip"
armcade run ~/ROMs/snes/"ActRaiser (USA).zip"  # installs its emulator and core if missing, then plays it
armcade config specs --emulator dolphin        # an emulator's settings and their values
```

Every command takes `--json` for programs. The [CLI reference](https://armcade.dev/cli) explains each command;
[docs/cli.md](docs/cli.md) has the commands, their output and the error codes in full.

## Documentation

- [Architecture](docs/architecture.md): the CLI and the plugin, and how they talk.
- [CLI](docs/cli.md): commands, JSON contract, error codes.
- [Emulators](docs/emulators.md): what Armcade sets up in each one, and why.
- [RetroAchievements](docs/retroachievements.md): how each emulator signs in.
- [Roadmap](docs/roadmap.md): what is left.
- [Changelog](CHANGELOG.md).

## What it won't do

Armcade never downloads games, BIOS, firmware or keys. Bring dumps of games and consoles you own.

## Support

Armcade is a spare-time project. If it is useful to you, you can support it on [Ko-fi](https://ko-fi.com/armcade).
Donations fund Armcade only; to support an emulator, donate to its project.

## Legal

Armcade is licensed under the [GNU GPL v3 only](LICENSE) (SPDX: `GPL-3.0-only`). Emulators are downloaded from
their own projects and keep their own licenses; Armcade does not redistribute them.

Armcade is not affiliated with or endorsed by Valve, Nintendo, Sony, the emulator projects, RetroAchievements or
SteamGridDB. Trademarks belong to their owners.
