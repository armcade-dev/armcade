# RetroAchievements

One sign-in in Armcade; every emulator that supports [RetroAchievements](https://retroachievements.org/) gets the
same account. In v1: `armcade retroachievements login|status|logout|hash|game` (alias `armcade ra …`).

## Credentials

| | Login token ("connect token") | Web API key |
|---|---|---|
| Used by | Emulators: sign in and submit achievements | Web API (`API_Get*.php`): profiles, games, progress |
| Obtained | Signing in with user + password from a client (`dorequest.php`, `r=login2`) | Shown on the user's settings page |
| In Armcade | Yes: written into each emulator | Not needed (maybe later, to show progress in the UI) |

The login token belongs to the **account**, not to the emulator: any client can sign in with user + token.

```text
UI › RetroAchievements: user + password (Steam keyboard)
  → armcade ra login --username <u>          (password from stdin, never in argv)
  → POST https://retroachievements.org/dorequest.php, body r=login2&u=<u>&p=<p>  → Token
  → ~/.config/armcade/secrets.json (plain text, 0600, directory 0700); the password is never stored
  → token written right away into every supporting emulator
```

| Emulator | Where the account goes (adapters implementing `AchievementsUser`) |
|---|---|
| ARMSX2 | `PCSX2.ini` `[Achievements] Username`, `Enabled`; token in `inis/secrets.ini` `[Achievements] Token` (ARMSX2 itself moves a token found in `PCSX2.ini` there). Hardcore: `ChallengeMode`, off by default |
| PPSSPP | `ppsspp.ini` `[Achievements] AchievementsUserName`, `AchievementsEnable`; token alone in `PSP/SYSTEM/ppsspp_retroachievements.dat`, 0600. Hardcore: `AchievementsChallengeMode`, on by default |
| DuckStation | `settings.ini` `[Cheevos] Username`, `Enabled`, and `Token` encrypted as DuckStation does: AES-128-CBC, zero padded, base64, keyed by the SHA-256 of `/etc/machine-id` and the user hashed 100 times more (first half the key, second the vector). Hardcore: `ChallengeMode`, off by default |
| Dolphin | `RetroAchievements.ini` `[Achievements] Username`, `ApiToken`, `Enabled`, and `HostUrl` over plain HTTP (see [Dolphin](#dolphin)). Hardcore: `HardcoreEnabled`, on by default |
| RetroArch | Its `armcade.cfg` (appended over `base.cfg`, see [RetroArch](emulators.md#retroarch)): `cheevos_username`, `cheevos_token`, `cheevos_enable`, 0600; signing out also removes the copy RetroArch saved in `base.cfg`. Every core plays through it. Hardcore: `cheevos_hardcore_mode_enable`, on by default |
| melonDS | — (no RetroAchievements in melonDS, upstream or the build armcade installs) |
| Eden, RPCS3, Azahar | — (RetroAchievements has no Switch, PS3 or 3DS sets) |

- One sign-in for all present and future emulators (all use `rcheevos`): `login` writes every supporting
  adapter's config, installed or not, so one installed later already has it.
- A token an emulator cleared (it signs out after a refused login) is written back by `run` before the game starts,
  when armcade holds an account.
- `ra logout` signs every supporting emulator out and turns achievements off; `self uninstall` deletes
  `secrets.json` with the rest of armcade's folders (emulators keep the account: later).
- Hardcore is the emulator's own setting, shown by `ra status`; armcade does not change it yet. The defaults differ
  (ARMSX2 off, PPSSPP on): a `hardcore` choice written into every emulator comes later.
- The plugin backend must not log `callable` arguments (the password passes through it on its way to stdin).

## A game's achievements

`ra game <path>` ([cli.md](cli.md#ra-game)) tells whether a game has achievements before it runs, and, signed in,
the player's progress, for the plugin to show on Steam's game page.

- RetroAchievements knows a game by the hash of its dump, which emulators compute with `rcheevos`' `rc_hash`.
  Armcade links the same `rc_hash` (`internal/rahash`), so its hash is the emulators': CHD and CSO images, zipped
  ROMs (read without inflating them whole), a disc's executable, a ROM without its header.
- Not hashed, `ra_unsupported`: systems RetroAchievements has no sets for (Switch, PS3, 3DS, Xbox, Xbox 360) and
  formats `rc_hash` cannot read (RVZ, WIA, GCZ, WBFS, CISO for GameCube and Wii; `.cdi`). A dump it cannot hash
  (a disc whose executable it cannot find) is `ra_unhashable`.
- The hash is found in the console's listing (`systemgames`, no account needed, ~1 MB for SNES), cached 7 days. A
  Famicom Disk System disk (`.fds`) is an `nes` game to armcade but has a console of its own there (81).
  Not there: `ra_dump_unknown`, another dump of the game may have achievements.
- Signed in, the core set's official achievements (`achievementsets`, cached 7 days) and the player's unlocks
  (`unlocks`, softcore and hardcore, never cached) are read with the account's token. Nothing is written: no
  `startsession`, `ping` or award, so the player is never shown as playing.
- The achievement RetroAchievements adds for an unknown client (`101000001`, "Warning: Unknown Emulator") is left out,
  as unofficial ones (`Flags` 5) are.

## Hardcore

- Hardcore approval is **per emulator**. RetroAchievements identifies the client that submits achievements by its
  User-Agent (client name, numeric version, `rcheevos` version) and only accepts hardcore unlocks from approved
  emulators ([ARMSX2 #942](https://github.com/ARMSX2/ARMSX2/pull/942) adds the `rcheevos` clause for that reason).
- Armcade only signs in and distributes the token; achievements are always submitted by the emulator with its own
  User-Agent. Armcade does not affect hardcore validity.
- Approved emulators disable save states, rewind, slow motion and cheats in hardcore. Adapters must respect that,
  e.g. only `[Gecko_RetroAchievements_Verified]` codes in Dolphin.

## Dolphin

The official Linux AppImage (`master-2609-201`) cannot reach `https://` hosts: its bundled curl (mbedTLS) has no CA
bundle path ([#13228](https://github.com/dolphin-emu/dolphin/pull/13228) sets it at build time; libcurl ignores
`CURL_CA_BUNDLE`/`SSL_CERT_FILE`). Login fails with
`mbedTLS: The certificate is not correctly signed by the trusted CA` and Dolphin then clears `ApiToken`.

So armcade writes `[Achievements] HostUrl = http://retroachievements.org` (validated: login, game identification
and hardcore sessions over plain HTTP; images still fail on `https://media.retroachievements.org`), and removes it
on `ra logout`.

The cost, accepted to have achievements in Dolphin at all: the token, which does not rotate, travels unencrypted
on every network the handheld joins, and plain HTTP lets anyone on the path alter responses. It applies to every
Dolphin build sharing armcade's config, `dolphin-system` included, whose own curl would reach HTTPS: they share
`RetroAchievements.ini`. A Flatpak keeps its own config and its runtime has CA certificates: armcade removes its
`HostUrl`, so it signs in to Dolphin's default HTTPS host.

Drop `HostUrl` when a Dolphin build ships CA certificates or upstream probes the system CA bundle at runtime in
`Common/HttpRequest.cpp`.

## Validated

2026-11-12, AYN Thor (ArmadaOS):

| Check | Result |
|---|---|
| Password login from a non-emulator client (`r=login2` with user + password, User-Agent `Armcade/0.0.0-dev`) | `Success: true`; returns the same token ARMSX2 already had: a new sign-in does not rotate it, so tokens written into emulators stay valid |
| Token login from a non-emulator client (`r=login2` with user + token) | `Success: true`; returned token is the stored one |
| Login response fields | `User`, `Token`, `Score`, `SoftcoreScore`, `AccountType`, `Permissions`, `AvatarUrl`, `AvatarUpdatedAt`, `Messages` |
| ARMSX2 sign-in from its UI | Works; token (16 chars) in `inis/secrets.ini` |
| Token copied from ARMSX2 into Dolphin, `HostUrl` over HTTP | Logged in; Super Mario Galaxy 2 (EUR) identified (game 190), hardcore enabled, sets loaded |
| Same with the default HTTPS host | Login fails (no CA bundle) and Dolphin clears the token |
| Jak and Daxter USA Rev 1 in ARMSX2 | `Unknown game` (RetroAchievements supports specific dumps) |

2026-12-05, Retroid Pocket Duo (ArmadaOS), DuckStation 20261126.0140 signed in by `ra login`:

| Check | Result |
|---|---|
| The token armcade encrypts, read by DuckStation | Signed in: it adds `AvatarURL` to `[Cheevos]`, keeps the token and downloads the account's progress |
| Castlevania: Symphony of the Night (USA), `SLUS-00067` | Identified, achievements shown |
| Crash Bandicoot 3: Warped (Europe), `SCES-01420` | Nothing shown: DuckStation's list holds one hash for the game, seemingly not this dump's |

## Precedent and open points

- [RetroDECK](https://retrodeck.readthedocs.io/en/latest/wiki_development/api/do-cheevos-login/) does the same:
  its `cheevos_login` signs in with user + password and uses the result to enable achievements in its emulators.
- Armcade identifies itself with `User-Agent: Armcade/<version> (+https://armcade.dev)`.
- Optional before release: ask RetroAchievements' developers whether they want anything else from such clients.
