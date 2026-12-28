# RetroAchievements

One sign-in in Armcade; every emulator that supports [RetroAchievements](https://retroachievements.org/) gets the
same account. In v1: `armcade retroachievements login|status|logout|hash|list|show` (alias `armcade ra …`).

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
| ARMSX2, PCSX2 | `PCSX2.ini` `[Achievements] Username`, `Enabled`; token in `inis/secrets.ini` `[Achievements] Token` (the program itself moves a token found in `PCSX2.ini` there). Hardcore: `ChallengeMode`, off by default |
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
- `ra logout` signs every supporting emulator out, turns achievements off and removes the account's cached progress
  and unlocks; `self uninstall` deletes
  `secrets.json` with the rest of armcade's folders (emulators keep the account: later).
- Hardcore is the emulator's own setting, shown by `ra status`; armcade does not change it yet. The defaults differ
  (ARMSX2 and PCSX2 off, PPSSPP on): a `hardcore` choice written into every emulator comes later.
- The plugin backend must not log `callable` arguments (the password passes through it on its way to stdin).

## A game's achievements

`ra show <path>` ([cli.md](cli.md#ra-show)) tells whether a game has achievements before it runs, and, signed in,
the player's progress, its story and each achievement, for the plugin to show on Steam's game page.
`ra list <path>...` ([cli.md](cli.md#ra-list)) gives each game of a library its game and the player's progress.
`ra hash` is what both start from: the hash of each game, with no network. `list` and `show` add the `game` found by
that hash and, signed in, the account's data; `list` makes the library's view (one request per console), `show` the
game page's (one game, all its achievements).

- RetroAchievements knows a game by the hash of its dump, which emulators compute with `rcheevos`' `rc_hash`. Armcade
  links the same `rc_hash` (`internal/rahash`), so its hash is the emulators': CHD and CSO images, ROMs in a zip or 7z
  (read without decompressing them whole), a disc's executable, a ROM without its header. RVZ, which `rc_hash` does not
  read, is hashed as the ISO it holds (`internal/rvz`, as Dolphin reads it: Wii partitions hashed and encrypted again
  with the key the image carries, so no console key is needed); only Zstandard and uncompressed RVZs, Dolphin's default
  and the only ones seen.
- Not hashed, `ra_unsupported`: systems RetroAchievements has no sets for (Switch, PS3, 3DS, Xbox, Xbox 360) and
  formats `rc_hash` cannot read (WIA, GCZ, WBFS, CISO for GameCube and Wii; `.cdi`). A dump it cannot hash
  (a disc whose executable it cannot find) is `ra_unhashable`.
- The hash is found in the console's listing (`systemgames`, no account needed, ~1 MB for SNES), cached 7 days with
  only the games that have achievements (most have none). A Famicom Disk System disk (`.fds`) is an `nes` game to
  armcade but has a console of its own there (81). Not there: `ra_dump_unknown`, the game has no achievements or
  another dump of it has them.
- Requests (`POST /dorequest.php`, serial, 10 s each, only reads), each cached under
  `~/.local/share/armcade/cache/retroachievements/`:

  | Command | Request | Cache | Fresh |
  |---|---|---|---|
  | `list`, `show` | `systemgames s=<console>`, lazily at a console's first game | `console-<c>.json` | 7 days |
  | `list`, signed in | `allprogress c=<console>`, once per console | `progress-<c>.json` | 5 minutes |
  | `show`, signed in | `achievementsets g=<game>` | `game-<id>.json` | 7 days |
  | `show`, signed in | `unlocks h=0`, then `h=1` unless `h=0` is empty | `unlocks-<id>.json` | fallback only |

- `progress-<c>.json` is `{user, fetched_at, games: {id: {unlocked, unlocked_hardcore}}}`: a game it does not list
  has none unlocked. `unlocks-<id>.json` is `{user, fetched_at, unlocked[], hardcore[]}`. Unlocks are always fetched,
  as they change while playing; their cache stands in only when the request fails.
- Write-through: the unlocks `show` fetches update that game's counts in `progress-<console>.json` (`fetched_at`
  untouched), so the next `list` is right after play with zero requests.
- Stale use: a cached copy of the same user stands in at any age when its request fails, with the problem.
- Account caches carry `user`: another user's file is a miss, never shown, and is overwritten. `ra logout` removes
  them.
- Nothing is written on the account: no `startsession`, `ping` or award, so the player is never shown as playing.
- A refused token (HTTP 401/403, or 200 with `Success: false` and invalid credentials) is `auth_failed` and stops the
  requests that carry the token (`systemgames` goes on); no answer is `download_failed` and stops all of them: one
  invocation never waits on more than one failure.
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

2026-12-13 and 2026-12-17, AYN Odin 3 (ArmadaOS), User-Agent `Armcade/<version>`. The requests the old `ra game`
(replaced by `ra show`) made (`POST /dorequest.php`, form):

| Request | Auth | Answer used |
|---|---|---|
| `r=systemgames&s=<console>` | none | `Response[]`: `ID`, `Title`, `ImageUrl`, `NumAchievements`, `Points`, `SupportedHashes[]` |
| `r=achievementsets&g=<game>&u&t` | token (401 `invalid_credentials` without) | `Sets[]` with `Type` (`core`, …) and `Achievements[]`: `ID`, `Title`, `Description`, `Points`, `Flags` (3 core, 5 unofficial), `BadgeURL`, `BadgeLockedURL`, `Type`, `Rarity`, `RarityHardcore`; ~200–290 KB |
| `r=allprogress&c=<console>&u&t` | token | `Response{<id>: {Achievements, Unlocked, UnlockedHardcore}}`: every game of the console with a set, played or not (SNES 1205, 33 KB, 0.2 s); unplayed ones lack `Unlocked*` |
| `r=unlocks&g=<game>&h=0\|1&u&t` | token | `UserUnlocks[]` (ids); `h=0` lists softcore and hardcore unlocks, `h=1` hardcore only |
| Any of the above from an unknown client | — | Adds achievement `101000001` "Warning: Unknown Emulator" (`Flags` 3), also listed in `unlocks h=0` |

`ra hash` and the old `ra game` (v0.4.0-21) over a library of zips, CHDs, RVZs, 3DS and Xbox images and Switch NSPs:

| Check | Result |
|---|---|
| Hashes against Blip's, validated on the AYN Thor | Super Mario World (USA) `cdd3c8c3…`, Super Mario 64 (USA) `20b854b2…`, A Link to the Past (USA) `608c22b8…`, all zipped: equal, and each found by `ra game` (games 228, 10003, 355) |
| Found by `ra game`, one per system and format | Zipped SNES, N64, NES (iNES header), GBA, GBC, Mega Drive, NDS; PS1 CHD of 1, 2 and 3 tracks (Tekken 3, Symphony of the Night); Dreamcast GD-ROM CHD (Soulcalibur); PS2 CHD (God of War); PSP CHD (LocoRoco) |
| `ra_dump_unknown` | Jak and Daxter (USA) (Rev 1) PS2 CHD, as ARMSX2 says (above); CTR (Europe) PS1 CHD |
| `ra_unsupported` | GameCube and Wii RVZ (`format` `.rvz`); Switch, 3DS, Xbox (`format` empty) |
| Time to hash, no cache | 0.01–0.3 s a game (God of War 6.1 GB CHD 0.31 s, Soulcalibur 0.17 s, Super Mario 64 0.13 s): discs are read up to their executable. `ra hash --recursive` over 89 games: 4 s cold, under 1 s cached, no `ra_unhashable` |
| `ra game` time | First call 0.3–1.2 s (downloads the console's listing and the game's achievements), cached 0.2–0.35 s; far below the 10 s per-request timeout |
| Achievement count | `ra game` gives as many achievements as `allprogress`'s `Achievements` (Super Mario World 89 and 20 unlocked, A Link to the Past 109, Super Mario 64 114): the warning and unofficial ones are left out |
| Console listings cached | 11 consoles, largest NDS (18) 1.05 MiB, then PS2 0.84 MiB and SNES 0.81 MiB; all below the 4 MiB read limit |
| Achievement `Type` | `progression`, `missable`, `win_condition`, or none |
| Not in the library, not checked on a device | Uncompressed carts, BIN/CUE, ISO and CSO discs, Famicom Disk System |

`ra list` and `ra show` (v0.4.0-30), same library and account, 2026-12-18:

| Check | Result |
|---|---|
| `ra list` over 89 games, 11 consoles | Fully cold (hashes, listings, progress) 8.6 s; listings cached, progress not 1.6 s; all cached 0.23 s. 40 `ra_unsupported`, 7 `ra_dump_unknown`, the rest with `game` and `progress` |
| Counts | Super Mario World 20/89 (20 hardcore) in `ra list` (`allprogress`) and `ra show` (`unlocks`): `Unlocked` counts hardcore unlocks too, as `unlocks h=0`; Mario Kart 64 3/72 |
| `ra show` Super Mario World | 89 achievements, no warning; `story` 1/2, next the win condition; 4 missables locked; `rarity_hardcore` as `RarityHardcore` (47.27). 0.35 s with no game cache |
| Refused token (a random one) | `allprogress`, `unlocks`, `achievementsets`: HTTP 401 `{"Success":false,"Status":401,"Code":"invalid_credentials"}`; `ra list` and `ra show` give `auth_failed` with the last-known progress and achievements |
| Offline (no route) | Cached: last-known data with `download_failed`, 0.23 s; no cache: `download_failed` on every RA-capable game, 4.8 s (hashing) |
| 20 serial `allprogress` | All HTTP 200, 3.1 s; no rate limit seen |
| `systemgames` entries with 0 achievements | 40–80 % of each listing (SNES 1650 of 2855); left out of the cache since (`ra_dump_unknown`): the 11 listings take 1.8 MB, not 5.1 (SNES keeps 1205 games, as many as `allprogress` lists) |
| `ra logout` | Removes `progress-*` and `unlocks-*`, keeps listings, achievements and hashes |
| Not checked | Array order against the site's (its game page is rendered by scripts) |

RVZ (v0.5.0+, `internal/rvz`), Odin 2, 2026-12-19, 9 GameCube and 5 Wii RVZs (Zstandard, 128 KiB chunks):

| Check | Result |
|---|---|
| Against `dolphin-tool convert -f iso` (Dolphin 2609b), byte for byte (`TestMatchesDolphin`) | Mario Kart: Double Dash!! (USA), GameCube, 1.4 GB: equal, 10 s; Super Paper Mario (Europe) (Rev 1), Wii, 4.7 GB: equal, 30 s |
| Hash of the RVZ against the hash of its ISO | Equal: `adad8934…` and `eb616534…` |
| `ra show` | 12 of 14 found (F-Zero GX, Wind Waker, Mario Kart Wii, Super Mario Galaxy 1 and 2, New Super Mario Bros. Wii…); Twilight Princess and Pikmin 2 (Europe) `ra_dump_unknown`. 0.35–0.6 s a GameCube game, 0.5–1.2 s a Wii one, no cache |

## Precedent and open points

- [RetroDECK](https://retrodeck.readthedocs.io/en/latest/wiki_development/api/do-cheevos-login/) does the same:
  its `cheevos_login` signs in with user + password and uses the result to enable achievements in its emulators.
- Armcade identifies itself with `User-Agent: Armcade/<version> (+https://armcade.dev)`.
- Optional before release: ask RetroAchievements' developers whether they want anything else from such clients.
