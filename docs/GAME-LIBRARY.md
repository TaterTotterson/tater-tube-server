# Game Library

Share your ROM library with paired [Tater Tube Retro players](https://github.com/TaterTotterson/Tater-Tube-Retro),
serve games to consoles, or copy playable files over the network. The server
indexes and delivers the files. Games run on the player.

| Task | Guide |
| --- | --- |
| Add or scan a game library | [Set up Game Library](#set-up-game-library) · [Library scans](#game-library-scans) |
| Add cover art or organize discs and firmware | [Covers, metadata and discs](#covers-metadata-and-discs) |
| Compress games, manage backups or enable ROM Share | [TaterPak](../TATERPAK.md) · [ROM Share](../TATERPAK.md#rom-share) |
| Connect a console | [Switch](#switch) · [MiSTer](#mister-fpga) · [Xbox NetISO](#xbox-netiso) · [Xbox 360 ConnectX](#xbox-360-aurora-connectx) |
| Set up MSU-1 games | [Super Famicom MSU-1](#super-famicom-msu-1) |
| Get game recommendations | [Tater's Picks on Retro](#taters-picks-on-retro) |

See the [Server quick start](../README.md#quick-start) if you still need to install Tater Tube Server.

## Set up Game Library

1. Give the server read access to your collection. Docker users can add
   `/path/to/roms:/media/roms:ro` and optionally `/path/to/bios:/media/bios:ro`
   to the volumes in your [Compose file](../docker-compose.yml).
2. In **ROM & BIOS folders**, choose a ROM folder and select **Save and scan**. A folder can be
   named for a system, such as `SNES`, or nested, such as `Nintendo/N64`.
   Match the system folder once. For example, `3do/Game A/Game A.cue` and
   `3do/Game B/Game B.chd` share a single **3DO** entry under **Systems**.
   The games and their disc tracks can stay in their own folders.
3. Under **Systems**, check **Needs review only** for unidentified folders.
   Leave a parent folder such as `microsoft` on **Auto** so the scanner can
   find the systems inside it. **Ignore** excludes the whole folder tree.
   To re-enable it, turn off **Needs review only**, select **Auto**, then
   choose **Save and scan**. You can assign multiple folders to one system.
   Manual choices survive rescans of the same root. Use **Scanning & covers**
   to set up automatic scans and box art.
4. In Retro, open **Settings → Tater Tube Server** and pair with the code from
   **Players → Pair player → Create code**. Already paired? Just open
   **Game Center**. The player filters out missing emulator cores and
   incompatible ports.

Games launched from Game Center on an updated Retro app appear in the
dashboard's **Now Playing** with the player name, elapsed time and cover
art when available. The standalone Xbox app appears in the paired players
list and requires separate support for live gameplay activity.

## Game library scans

Under **Game Library → Scanning & covers**, choose the intervals for both
scheduled tasks. The defaults are a full ROM and BIOS scan every **6 hours**
and a ROM folder check every **5 minutes**. Each interval starts when the
corresponding task finishes. A full scan resets both timers. Scans never
overlap, and playback can delay background work.

Folder checks compare directory timestamps, then read changed folders and
new subfolders. Changes that leave directory timestamps intact,
such as editing a file in place, may need a full scan. Select **Scan now**
to run one manually, or **Save and scan** after editing settings.

After the first successful scan, the server saves the catalog in its data
directory. On restart or update, it opens that catalog while it checks the
ROM folders again. Keep the same server data directory and ROM paths.
The first launch after upgrading from a version without a saved catalog
needs one complete scan. If a share is offline, you can still browse the
last catalog. Playing a game requires access to its files.

You can edit Game Library and TaterPak during scans. Saving settings or
starting a TaterPak job takes priority over a scheduled scan. Wait for a
settings save to finish before submitting another save or starting a job.

## Covers, metadata and discs

The scanner reads titles, descriptions, genres, release years and image
paths from EmulationStation `gamelist.xml`. It also recognizes images with
the ROM's base name beside the game or in `images`, `covers`, `boxart` or
`media/box2dfront`. PNG, JPEG and WebP work. Without a game list it uses
the filename. The optional [Libretro box art lookup](https://docs.libretro.com/guides/roms-playlists-thumbnails/)
uses the system and filename stem to check GitHub for a matching cover.

In **Game library → Scanning & covers**, turn on Libretro lookup and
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

[Configure TaterMount and SMB networking](../docker/README.md#rom-share-and-console-sharing)
in Server Docker. ROM Share uses the ROM folder selected in **ROM & BIOS
folders**. Xbox NetISO and Xbox 360 follow matching under **Systems**. MiSTer
groups games from the systems it supports into core folders. The share picks
up completed scans and packing jobs. Existing dedicated console mounts
retain their own layouts.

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

Game Library recognizes ISO, XISO and CSO files under Xbox folders such as
`microsoft/xbox/iso/stellar-netiso`. PSP also uses CSO. If the folder name
doesn't identify the system, choose **Xbox** or **PSP** under **Systems**.
The server lists existing CSOs and offers them for download. Managed TaterPak
packing accepts single-part Stellar v2 Xbox CSOs, expands them to ISO for
compression and serves the ISO from the TPAK. With backups enabled, the exact
CSO is kept and **Restore originals** puts it back. Without a backup, restore
produces the ISO. Unsupported Xbox CSOs and PSP CSOs remain unchanged.

Xbox 360 has its own system entry. The scanner recognizes ISO images and
extensionless LIVE packages in `000D0000` (Arcade) and `00007000` (Games on
Demand) folders. For a split game it checks the number and combined size of
the files in the matching `.data` folder. Each package appears once, so a
multi-disc title can have several entries. A ZIP download keeps the package
and its data files together. Managed packing skips these native packages.
Add-ons, saves and title updates are excluded from package detection.

### Xbox NetISO

With Project Stellar, an original Xbox can play your own disc images directly
from Tater Tube Server. This optional feature is off by default and runs in
the Server Docker container.

1. Scan the ROM library and match your original Xbox folders to **Xbox**.
   The share keeps the library-relative paths of ISO, XISO and CSO games.
   A dedicated `/xbox` mount still serves its existing layout.
2. Set up [SMB networking](../docker/README.md#smb-networking-and-port-445).
   Use the server's LAN address for the console. The dashboard uses that
   same address with its web port (default `8080`).
3. In **Game library → Xbox NetISO**, turn on **Share Xbox games over SMB**.
   Keep the default share name **TaterXbox** and username **xbox**, choose
   a dedicated Xbox password and save. Check for **Running**.
4. In [StellarOS](https://support.makemhz.com/project-stellar/user-guide/netiso/configuration),
   enable **SMB Filesystem Driver – NetISO** under **Enhancements**. Save and
   restart. In **File Explorer**, set **net0** to Tater’s IP and share name.
   Enter the Xbox username and password you set in Tater.
5. Pair Tater Tube Retro with this server. Open **Game Center → Xbox Games**.
   **Tater NetISO** marks streamed games and **HDD XBE** marks local shortcuts.
   Press **X** to refresh after adding games.

The Xbox app needs the Stellar attach helper. StellarOS stores the SMB login.
Turning off Xbox NetISO leaves the other shares and game files in place.

### Xbox 360 Aurora ConnectX

The Linux Docker **Server** includes an optional read-only share for
[Aurora ConnectX](https://github.com/retronas/retronas/wiki/XBox360).
The macOS app can catalog these games. The Docker container runs Samba.
The Game Library source requires TaterMount. Aurora connects with its share
login.

1. Give the server and Xbox 360 separate, reserved LAN addresses. Use a private,
   isolated network. Keep TCP 445 off the internet. ConnectX requires
   [legacy SMB1](https://learn.microsoft.com/en-us/windows-server/storage/file-server/troubleshoot/detect-enable-and-disable-smbv1-v2-v3).
   Tater enables it only for one console address. Use a network that preserves
   the console's IP. Never enter a router or shared proxy address.
2. Scan your ROM library and match your Xbox 360 folders under **Systems**.
   Keep each native package and its data together, or put each extracted
   game in its own folder with `default.xex`. The share preserves these
   paths beneath the ROM library. An existing `/xbox360/games` mount still
   serves its own folder.
3. In **Game library → Xbox 360**, enable sharing and enter the **console**
   IP. The default share and username are both `xbox360`. Set a unique
   password, save and check for **Running**.
4. With ConnectX installed in Aurora, open **Settings → Modules → ConnectX**.
   Enable loading at boot. Enter the **server** IP as Computer Name, then
   the share name and login from step 3. Restart the console.
5. Under **Content → Manage Paths**, select the Xbox 360 folder inside the
   ConnectX share and scan. For a RetroNAS layout, select
   `microsoft/xbox360/games` and try depth 4 for
   `retail/Game/00007000` and `arcade/Game/000D0000`.

RetroNAS documents extracted games with `default.xex`. The share also serves
unmodified GoD and Arcade packages. Verify launch on your Aurora setup.
ConnectX does not mount raw Xbox 360 ISOs. The original Xbox uses
[Project Stellar SMB2](https://makemhz.com/blogs/news/project-stellar-firmware-update-1-6-0)
instead. Other client addresses retain SMB2 or newer, including
[MiSTer](https://github.com/retronas/retronas/wiki/MiSTer-FPGA).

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

Tater Tube Core chooses **Watch** and **Play** in the same refresh. The
movie and TV list keeps all its slots. For games, Core uses the household’s
shared Game Center history, including favorites, recent games and time spent
playing. Playing a port counts toward the same ROM. Each Retro player shows
up to three games it can run from Core's ranked list of six.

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
