# Game Library

Add your ROM folders once to play games on paired Retro devices, serve games
to consoles, or copy playable files over the network. The server indexes and
delivers the files. Games run on the player. [Tater Tube Retro](https://github.com/TaterTotterson/Tater-Tube-Retro)

| Task | Guide |
| --- | --- |
| Add or scan a game library | [Set up Game Library](#set-up-game-library) · [Library scans](#game-library-scans) |
| Add cover art or organize discs and firmware | [Covers, metadata and discs](#covers-metadata-and-discs) |
| Compress games, manage backups or enable ROM Share | [TaterPak](../TATERPAK.md) · [ROM Share](../TATERPAK.md#rom-share) |
| Connect a console | [Switch](#switch) · [MiSTer](#mister-fpga) · [Xbox Download & Play](#xbox-download--play) · [Xbox 360 Downloads](#xbox-360-downloads) |
| Set up MSU-1 games | [Super Famicom MSU-1](#super-famicom-msu-1) |
| Get game recommendations | [Tater's Picks on Retro](#taters-picks-on-retro) |

See the [Server quick start](../README.md#quick-start) if you still need to install Tater Tube Server.

## Set up Game Library

1. **Add your folders.** In **Game library → ROM & BIOS folders**, choose the
   root of your ROM collection and an optional BIOS folder. For Docker, map
   the folders into the container and select the container paths, such as
   `/media/roms` and `/media/bios`. [Compose example](../docker-compose.yml)
2. **Scan your games.** Select **Save and scan**. System folders can sit
   directly under the root, such as `SNES`, or inside a group, such as
   `Nintendo/N64`. A system with folders for each game, such as
   `3do/Game A/Game A.cue`, still gets one **3DO** entry under **Systems**.
3. **Review system matches.** In **Systems**, turn on **Needs review only**
   to find unidentified folders. Choose a system for each folder that needs
   a match, then select **Save and scan**. You can assign several folders to
   the same system. Your choices are kept when you rescan the same ROM root.
4. **Open Game Center.** Pair once from **Settings → Tater Tube Server** in
   Retro using the code from **Players → Pair player** on the server. Already
   paired? Open **Game Center**. Each player shows the games and ports it
   supports with its installed cores.

Use **Auto** for a parent folder like `microsoft` to let the scanner find
the systems inside it. **Ignore** skips the whole folder tree. To restore an
ignored folder, turn off **Needs review only**, set it to **Auto**, and save
and scan again.

**Overview → Now playing** shows game activity reported by supported paired
players, including the player name, elapsed time, and cover art when available.
Xbox 360 players can report an eight-digit Title ID. The server matches it to
a scanned game for its name and cover, or displays the Title ID if it cannot
find a match. For matched games, the server saves the last play and time spent
playing. Repeated reports for the same session do not add the time twice.
This history helps Tater Core choose Play picks.

When a supported Retro app is open, **Overview → Player status** can show
**Tater Tube Retro is running**. Returning to Retro also clears a game that
still appears as playing. Xbox 360 sends this app heartbeat every thirty
seconds; the running status expires after ninety seconds without one.

## Game library scans

Use **Game library → Scanning & covers** to set the scan intervals.

| Scan | Default | What it checks |
| --- | --- | --- |
| Folder check | Every 5 minutes | Changed folders and new subfolders |
| Full scan | Every 6 hours | All ROM and BIOS folders, including files edited in place |

Choose **Scan now** to run a full scan manually, or **Save and scan** after
editing settings. Timers start when the previous scan finishes, and a full
scan resets both. Only one scan runs at a time. Playback can delay scheduled
scans.

The server saves the catalog after its first successful scan. On restart or
update, it opens that catalog while checking the ROM folders again. Keep the
same data directory and ROM paths. You can browse the last catalog if a
share is offline. Launching a game requires access to its files.

You can edit Game Library and TaterPak during scans. Saving settings or
starting a TaterPak job takes priority over a scheduled scan. Wait for a
settings save to finish before submitting another save or starting a job.

## Covers, metadata and discs

The scanner reads titles, descriptions, genres, release years and image
paths from EmulationStation `gamelist.xml`. It also recognizes images with
the ROM's base name beside the game or in `images`, `covers`, `boxart` or
`media/box2dfront`. PNG, JPEG and WebP work. Without a game list it uses
the filename. Online lookup uses the Xbox 360 package's Title ID to find
a cover in [x360db](https://github.com/xenia-manager/x360db/blob/main/docs/USAGE.md#artwork-urls).
It tries x360db's GitHub Pages endpoint first and raw GitHub if that fails.
[Libretro box art lookup](https://docs.libretro.com/guides/roms-playlists-thumbnails/)
uses the system and filename stem for other supported platforms.

In **Game library → Scanning & covers**, turn on **Look up missing box art online** and
**Download missing covers and save them with your ROMs**, then select
**Save and scan**. Once the catalog is ready, the server checks all eligible
games without covers and saves matches in the background, including during
playback. Automatic scans pick up newly added games. Check **Game art** for
progress, saves, misses and errors. With saving off, covers load as needed.

Each system gets its own cover folder. Subfolders and filenames match your
ROMs, even if you change a game’s display title.

```text
NES/Game.nes                → NES/Tater Tube/covers/Game.png
SNES/Game.sfc               → SNES/Tater Tube/covers/Game.png
SNES/RPG/Adventure.sfc      → SNES/Tater Tube/covers/RPG/Adventure.png
```

Existing artwork takes priority. Tater Tube leaves it in place and never
overwrites a cover. Turning off either option stops new copies and keeps saved
covers available offline. If a save fails, check the folder shown in **Game library**,
restore write access and select **Save and scan**.
For Docker, allow writes on the ROM mount (`/path/to/roms:/media/roms:rw`)
if you want these copies. The BIOS mount can stay read-only.

Keep all tracks referenced by a CUE, GDI or M3U in the same folder or its
subfolders, with matching capitalization. Broken or unsafe references are
skipped. Put your own firmware in a separate BIOS directory. For example,
`/media/bios/PSX/scph5501.bin` is sent for PlayStation. Files directly in
the BIOS directory are shared. Use system subfolders to avoid unnecessary
downloads. Keep original BIOS filenames.

The server recognizes 3DO, PC Engine CD, PC-FX, Neo Geo CD, Dreamcast,
Saturn, PSP, Nintendo DS, Atari Jaguar, Atari 8-bit, Atari ST, Amiga,
Amstrad CPC, Commodore 64 and ZX Spectrum folders. Use a system name for
folders with common file types such as CHD, ISO and ZIP. If the match is
unclear, choose the system once under **Systems** and scan again.

For example, pair `3DO/Adventure/Game.cue` and its tracks in the ROM folder
with `3DO/panafz1.bin` in the BIOS folder. Dreamcast and Neo Geo CD firmware
can stay in `dc/` and `neocd/`. Game Center uses the emulator cores installed
on each player. See the [Retro setup guide](https://github.com/TaterTotterson/Tater-Tube-Retro/blob/main/INSTALL.md#system-folders-and-firmware)
for formats and additional firmware examples.

## Saves and privacy

All paired players on this server share one household's game saves,
favorites, recents and playtime. The player checks saves before launch and
syncs after exit. Save states are separate for each exact core build.
Games reported by paired players also appear in **Queue → Playback activity**
and **Overview → Recent activity**, with time played instead of video progress.
Controller backups belong to the paired player. Keep the dashboard on your
trusted network and enable dashboard authentication. Revoke players you no
longer use. Only share game and BIOS folders you intend these players to read.

Back up the `game-library` folder beside `config.yaml` (`/config/game-library` in Docker).
It contains the ROM and BIOS folder settings, system mappings, history,
controller profiles and game saves. On upgrade, the server copies any existing
`.tater-tube/games` folder from the configured metadata root into this location
when the new folder is absent.

The game ID includes the root, system and relative path. Renaming or moving a
ROM creates a new entry. The previous saves are retained. Clearing the ROM
folder setting disables sharing without deleting the files.

## TaterPak

Open **Settings → Background jobs → TaterPak** to pack a game, a system or all
systems. Jobs start after you confirm them. Packed games can be downloaded,
restored in place or delivered as playable files to supported clients.
The **Backups** tab shows where originals are stored and how much space
they use. See the [TaterPak guide](../TATERPAK.md) for packing, restore and cache settings.

## Console setup

### Switch

The Tater Tube Retro Switch preview pairs through **Players** and browses the
regular Game Library, like the Xbox apps. Its NSP reader uses the authenticated
`/api/v1/player/games/switch/files/:id` endpoint for byte-range requests, so
large packages do not need to be staged whole on the Switch SD card. This is
separate from Tater Foil below.

For Retro's Game Center, map your Switch folder as **Switch** in **Game library
→ ROM & BIOS folders**, then put NSP files in `base`, `updates`, and `dlc`
folders. Both of these layouts work:

```text
Switch/
  base/
  updates/
  dlc/
```

Or:

```text
Switch/
  nsp/
    base/
    updates/
    dlc/
```

Subfolders beneath each of the three package folders are fine. Keep the
`[16-digit title ID][vVersion].nsp` suffix on each filename, then select
**Save and scan**. The folder identifies the package type. The title ID links
an update or DLC to its base game, and the version lets the server choose the
newest matching update. A flat `nsp` folder with mixed package types will not
group them correctly. Retro shows base games and, when you choose one, the
server supplies its newest matching update and all matching DLC. Installed
games show **Play** with missing update and DLC counts;
press **X** to install missing content. The console verifies each package's
internal title and parent application ID before installing it. NSPs packed as
TaterPaks use the same matching and byte-range path. This feature is in hardware testing.

**Game library → Switch** opens Tater Foil, a read-only Tinfoil catalog
based on PhooeyFoil. It works on macOS and in the Server Docker image.
It uses the dashboard's HTTP port and the same ROM folders as Game Library.
Sharing starts off. No SMB configuration, TaterMount or console keys are needed.

1. Choose your ROM root in **Game library → ROM & BIOS folders**. Run
   **Save and scan**. The scanner recognizes `nintendo/switch`, `Nintendo Switch`
   and folders containing only Switch package formats. Nested folders such as
   `nsp/base`, `nsp/updates` and `nsp/dlc` are included. Packages keep their
   original filenames, including title IDs and versions.
2. Check the counts under **Switch**. If a Switch folder is set to Ignore,
   **Set to Auto and scan** changes that folder only. This also adds its games
   to the regular library available to paired players.
3. Turn on **Share games with Switch**, choose a dedicated username and
   password, and decide whether to include compatible RetroArch ROMs. Edit
   **Welcome message** to change the greeting in Tinfoil. Clear it to use the default.
   Select **Save settings**. Keep the service on a trusted LAN. HTTP Basic
   authentication sends credentials in clear text over plain HTTP.
4. In Tinfoil, select **File Browser → New**. Copy the protocol, host, port
   and username from **Connect Tinfoil**. Use the server's LAN address, the
   path `/api/tater-foil/sh.tfl`, the saved password and the title **Tater Foil**.
   Save and reopen the shop. For retro games, set up RetroArch on the Switch.

Every catalog request reads the latest completed library scan. Reopen the shop
after a scan or a packing job. The same login also works with the JSON catalog
at `/api/tater-foil/sh.json`. Treat catalog links as private. Each link grants
access to one file version, including byte-range requests for large downloads.
Stopping sharing, changing the login or changing the RetroArch setting invalidates
previous links for new requests.

Tater Foil serves NSP, XCI, NSZ and XCZ files. Packed games are streamed in
their playable format. If you kept a backup when packing, **Restore originals**
puts the exact original package back. See [Switch TaterPak setup](../TATERPAK.md#nintendo-switch).

RetroArch mappings follow PhooeyFoil's formats
for N64 (Z64), Dreamcast (CHD), PSP (CSO), Game Boy (GB, GBC, GBA), NES (NES),
SNES (SFC), 32X (32X), Game Gear (GG), Master System (SMS) and Genesis (MD).
For eligible single-file TaterPak games, the server delivers the original ROM.
Saves, themes, BIOS files, backups, ZIPs and multi-file games are excluded.

### SMB shares and folder matching

For SMB shares from your scanned library, give the Docker container
`--device=/dev/fuse --cap-add=SYS_ADMIN` to enable TaterMount, then make
TCP 445 reachable on your LAN. [Enable TaterMount](../docker/README.md#enable-tatermount) ·
[SMB networking and port 445](../docker/README.md#smb-networking-and-port-445)

ROM Share uses the folder tree from **ROM & BIOS folders**. MiSTer groups
games by supported core. Both shares use SMB2 or newer and pick up completed
scans and packing jobs.

### MiSTer FPGA

Load ROMs from Tater Tube Server using the [MiSTer CIFS script](https://mister-devel.github.io/MkDocs_MiSTer/advanced/network/).
MiSTer uses its own menu and cores. Each SMB share has its own switch and login.

1. Scan your library and review system matches. The share groups supported
   games under [MiSTer’s core folder names](https://mister-devel.github.io/MkDocs_MiSTer/cores/paths/),
   such as `games/SNES`. Keep saves and writable disk images on MiSTer.
   A dedicated `/mister/games` mount can still serve a custom core layout.
2. Set up [SMB networking](../docker/README.md#smb-networking-and-port-445)
   for the server. The SMB shares can use the same server IP and port.
3. Open **Game library → MiSTer**, turn on **Share MiSTer games over SMB**
   and set a dedicated password. Save and check for **Running**.
   The default share is **TaterMiSTer** and the username is **mister**.
4. Check Tater’s LAN IP without the web port. Choose whether to connect at
   startup and download **cifs_mount.ini**. This file contains your MiSTer
   password in plain text. Keep it private. To download it later, enter your
   saved password again in the setup section.
5. Copy the INI and the official [cifs_mount.sh](https://github.com/MiSTer-devel/Scripts_MiSTer/blob/master/cifs_mount.sh)
   to `/media/fat/Scripts` on MiSTer. Back up any previous INI first.
   Run **Scripts → cifs_mount** once. Load a game from a core. For SNES, the
   network folder is `/media/fat/cifs/games/SNES`.

### Xbox and Xbox 360 in Game Library

Game Library recognizes ISO, XISO, Stellar v2 CSO and Repackinator CCI images
under Xbox folders such as `microsoft/xbox/iso`. Keep numbered CCI parts such
as `Game.1.cci` and `Game.2.cci` together in the same folder. Game Library
lists the set as one game. PSP also uses CSO. If the folder name doesn't
identify the system, choose **Xbox** or **PSP** under **Systems**.

Managed TaterPak packing expands supported Xbox CSOs and CCIs to ISO before
compression. With backups enabled, **Restore originals** puts back the exact
CSO or all original CCI parts. Without a backup, restore produces the ISO.
PSP CSOs are kept in their original format.

Xbox 360 has its own system entry. The scanner recognizes ISO images and
extensionless LIVE packages in `000D0000` (Arcade) and `00007000` (Games on
Demand) folders. For a split game it checks the number and combined size of
the files in the matching `.data` folder. Each package appears once, so a
multi-disc title can have several entries. A ZIP download keeps the package
and its data files together. Managed packing skips these native packages.
Add-ons, saves and title updates are excluded from package detection.

### Moving from older Xbox shares

Server 3.1.0 replaced the dedicated Xbox NetISO and Xbox 360 ConnectX shares
with Game Library downloads. If an older Docker setup mounted game folders at
`/xbox` or `/xbox360/games`, add those backing folders under **Game library →
ROM & BIOS folders** before removing the old mount mappings. Choose the right
system under **Systems** if a folder needs review, then select **Save and scan**.
Pair an updated Retro app with the server to browse and install the games.

### Xbox Download & Play

1. Scan your ROM library and match original Xbox disc folders to **Xbox**.
2. Pair the original Xbox version of Retro with Tater Tube Server.
3. Open **Game Center → Xbox Games** and choose a game marked **Download & Play**.
   Retro installs the game on the Xbox hard drive and launches it when ready.
   Select the game again to resume an interrupted install or play a finished one.

This works with compatible ISO, XISO, Stellar v2 CSO and Repackinator CCI
images, including Xbox images inside TPAKs. Each extracted file must fit
FATX’s per-file limit.
If the Xbox needs more space for a game, Retro removes its least recently
played installs until the game fits.

### Xbox 360 Downloads

Place complete Games on Demand sets in an Xbox 360 library folder. For each
title, keep the original package header in `00007000` and its `Data0000`,
`Data0001`, and subsequent parts in the matching `<ContentID>.data` folder.
Retro reads the package's title ID for the install path, so the library's
outer folder can use a readable game name.

The TaterPak dashboard packs a complete, unpacked GoD set as one game. It
writes one `.tpak` per header or data part in its original directory.
Restore works on the complete set, and the dashboard exports its archives as
a ZIP that preserves the folder layout. Scans also accept existing sets that
mix loose and individually packed members. Xbox 360 ISOs are eligible for
managed packing when the bundled `tater-iso2god` converter is available. The
server stages the ISO, trims unused XDVDFS space, converts it to a GoD
header and data set, verifies each TPAK, then publishes the archives under
a game folder. The Xbox 360 player catalog lists complete GoD sets,
including packed sets, and does not list the ISO. With **Delete originals**
off, the ISO stays in the library and the dashboard marks it **GoD ready**.
With that option on, the ISO is removed after the archives and management
record are saved.

After scanning, pair Retro for Xbox 360 and choose a title in **Xbox 360 Games**.
Retro downloads it to the internal drive or an available USB drive and
resumes interrupted transfers. Installs use their normal
`Content/0000000000000000/<TitleID>/00007000` layout.

**Xbox Live Arcade** lists complete `LIVE` packages scanned from `000D0000`,
including packages inside TPAKs. Retro verifies each download block and
installs the package under
`Content/0000000000000000/<TitleID>/000D0000`. An Arcade package already on
the console appears once with **Play**. **Indie Games** lists installed XNA
packages from the console's `00000002` content folder; the server does not
offer Indie downloads.

### Super Famicom MSU-1

The server groups `nintendo/superfamicom/msu1` under **Super Famicom MSU-1**.
You can keep one subfolder per game. Regular games stay under **SNES**.

```text
nintendo/superfamicom/
  Standard.sfc
  msu1/
    Adventure/
      Adventure.sfc
      Adventure.msu
      Adventure-1.pcm
      Adventure-2.pcm
```

Use an uncompressed, MSU-1-ready ROM and keep the
[Snes9x filenames](https://docs.libretro.com/library/snes9x/#msu-1-support)
together as shown. Keep the `.msu` file even if it's empty. Retro downloads
the matching data and audio tracks with the game. These can be large.

After updating Server and Retro, choose **Game library → ROM & BIOS folders →
Save and scan** on the server, then **Refresh games** in Game Center.

## Tater's Picks on Retro

Tater's Picks appears in Retro while Tater Core is linked to the server.
Without that link, the server does not send Picks. Core chooses **Watch** and
**Play** in the same refresh. The movie and TV list keeps all its slots. For
games, Core uses the household's shared Game Center history, including
favorites, recent games and time spent playing. Playing a port counts toward
the same ROM. Each Retro player shows games it can run from Core's ranked
list. Xbox 360 picks include install details only for complete GoD or Arcade
packages. ROM picks use the emulator configured for that system in Retro.

Update the server, Retro and Tater Tube Core together. Choose **Make Fresh
Picks** in Core to refresh both lists now. Enable **Picks welcome** on Retro
for spoken suggestions. Press **X** to hear the current pair again.

For illustrated Picks, select a **Generate** model in **Tater → Images**.
Core draws the scenes when it publishes new recommendations. You can turn
illustrations off in **Tater Tube Core → Settings → Art & voice → Pixel art
for Tater’s Picks**.

New picks replace outdated artwork requests. A card already rendering can
finish, and waiting cards have up to four hours to start. The server caches
up to 512 thumbnails in `.tater-tube/local-media/retro-pick-art`.

Retro uses the regular posters and game covers in your library. Existing
**Tater Pixel** folders are ignored and left in place. Downloaded movie, TV
and album artwork needs write access to its library. The scan shows any
write error and keeps successful matches.
