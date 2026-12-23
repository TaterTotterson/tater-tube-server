# TaterPak in Tater Tube Server

Tater Tube Server reads TPKX revisions 5 and 6. New 3DO, Switch and Switch 2 packs use Fast load with 32 MiB blocks in revision 6. Other systems use the configured compression mode with 512 KiB blocks in revision 5. In **Settings → Background jobs → TaterPak**, open **Systems** to manage your ROM library. A read-only library supports playback and downloads. Packing, restoring and deleting backups require write access. Each game gets its own archive. Start with one system and test your players before removing any originals.

Packing starts when you confirm a job. The **TaterPak** shortcut in Game Library opens the same settings page.

| Section | What you can do |
| --- | --- |
| Systems | Compare storage, pack or download games and restore packed games. |
| Backups | See backup counts and storage by system. Restore or delete individual backups or all backups for a system. |
| Compression | Choose a compression mode and what happens to originals after verification. |
| Playback & cache | Enable TaterPak, serve packed games and set memory and disk cache limits. |

Switching sections keeps unsaved edits. **Save settings** applies changes across all sections and rescans the library. **Reset changes** discards those edits.

During a background scan, Systems and Backups show the last completed catalog. You can start a job against that catalog. The server stops the background scan and checks your selection before changing files. If the catalog has changed since you opened the confirmation, review the updated list and confirm again. You can keep editing during a settings save. Another save or job must wait until it finishes.

The server saves the [game library catalog](docs/GAME-LIBRARY.md#game-library-scans) after successful scans, including the refresh after a managed job. TaterPak history is stored separately.

## Choose the playback route

| Player | What the player sees | Server requirements |
| --- | --- | --- |
| Paired Retro and Linux players | The original filenames, sizes and game bytes | TaterPak worker and an ordinary scanned ROM library |
| MiSTer | Core folders with ordinary files such as games/NES/Example.nes | Linux Docker, TaterMount and the MiSTer SMB share |
| Xbox with Project Stellar | An ISO, XISO or CSO at the NetISO share path | Linux Docker, TaterMount and Xbox sharing |
| Xbox 360 with Aurora | Native GoD and Arcade packages with their original filenames | Linux Docker and [ConnectX sharing](docs/GAME-LIBRARY.md#xbox-360-aurora-connectx) |
| ROM Share | The library folder tree, with ordinary files and playable files from TPAKs | Linux Docker, TaterMount and the ROM Share SMB login |

Use a server build containing this change. Both Dockerfiles build the worker. For a native macOS or Linux build, see [Build and test](#build-and-test). The clients keep their normal emulator, file format and network requirements.

## Move games to a fresh installation

Copy the `.tpak` files to the new ROM root, enable TaterPak and scan the library. For revision 6 archives, use a server or standalone build that supports larger blocks. If you have an archive from development with revision 3 or 4, restore it with the build that created it and pack the result with the current server. No separate metadata folder, settings file, original ROM or previous server database is needed to play, download or restore a supported game. A manual system mapping has priority. The scanner then uses the embedded system when it supports the restored file type, followed by normal folder and extension matching.

The archive carries the title, system ID and name when known, region when detected, member names, extensions, timestamps, sizes, hashes, writer version and packing date. Available game list fields include year, genre, developer, publisher and description. The content ID stays the same when you move or rename an archive. Save and activity records remain local to the installation. Existing game list text takes priority. Anyone with the archive can read its metadata.

Game Library manages cover art separately. Packing and restoring leave your images in place. Copy the images alongside your games when moving a library if you want to keep your existing artwork.

To bring backups along, preserve their relative paths under `.TaterPak-Backups`. New and changed backup candidates must match the recorded source files' sizes and SHA-256 hashes. A partial or unrelated set is left alone. When no matching backup is available, the server can restore from the archive alone. It never needs a hidden folder to scan or play archives.

## Browse and download

Select an entire system row to open its games. **Back to systems** returns to the previous search, filter and scroll position. The system overview uses page scrolling. The detail view pages through 20 games at a time. Filter by packed games, unpacked files or available backups. A search changes the list. **Restore all** and **Pack remaining** always apply to the selected system, including games outside the search results.

- **.tpak** downloads the stored archive.
- **ROM** downloads the game in its playable format. A multi-file game has a **ZIP** button instead, so a BIN/CUE pair arrives together with its relative names intact.
- **Restore** changes the server library. After confirmation, the server verifies the restored files before removing the corresponding archive. Existing destinations block restoration. With a managed backup, an expanded Stellar CSO restores as the exact original CSO. Without a backup, it restores as ISO.

Downloads leave the ROM library, backups and management history unchanged. The server streams them through the dashboard's normal access controls. A multi-file download uses ZIP storage without a second compression pass.

Game Library lists Xbox CSOs and Xbox 360 LIVE packages separately. Xbox CSOs are candidates for managed packing; only supported Stellar v2 images convert to ISO, and unsupported ones are skipped. PSP CSOs and Xbox 360 LIVE packages are excluded. For a split Xbox 360 package, the ZIP includes its header and matching data parts. See [Xbox and Xbox 360 in Game Library](docs/GAME-LIBRARY.md#xbox-and-xbox-360-in-game-library) for the folder layout.

### Nintendo Switch

Packing NSP, XCI, NSZ, and XCZ requires
[NSZ](https://github.com/nicoboss/nsz) and a readable, nonempty `prod.keys`
file. In **Settings → Background jobs → TaterPak → Systems → Switch**, choose
**Upload prod.keys**. The server stores the uploaded file in its data directory
with owner-only permissions. The next packing job can use it immediately.

- Docker saves it at `/config/game-library/taterpak/.switch/prod.keys` on the persistent `/config` volume.
- The macOS app saves it at `~/Library/Application Support/Tater Tube Server/game-library/taterpak/.switch/prod.keys` by default. A custom server data directory uses the same relative path.

The uploaded file takes priority. For an environment-based deployment, set
`TATERPAK_SWITCH_KEYS` to the absolute path of the keys file. If keys are
unavailable, packing shows an error before starting.
Serving original packages and existing TPAKs works independently of this setting.

The worker expands NSZ/XCZ to NSP/XCI, decrypts NCA sections for TaterPak's
block codecs, and checks that reconstruction reproduces the original NSP/XCI
bytes before publishing. Archives carry the section keys needed for playback,
so restrict archive downloads to people you trust. The archive serves the
expanded NSP/XCI. When backups are enabled, `.TaterPak-Backups` keeps the exact
original NSZ/XCZ and **Restore
originals** restores it. With backups deleted or discarded, restore produces
NSP/XCI from the TPAK.

Allow temporary space for the local source, decrypted copy, candidate archive
and verification while packing. Large Switch downloads use verified
block reads and re-encrypt requested NSP/XCI ranges without staging the full
restored package. The first request checks the complete compressed payload;
each requested record is checked again before decoding. Full restored-file
SHA-256 verification still happens while packing and during full restoration.

### Nintendo Switch 2

Game Library recognizes `.nup` files as Nintendo Switch 2. Packing uses Fast load with 32 MiB blocks and preserves the original NUP byte-for-byte. The server packs the supplied file directly and can download the restored NUP in ranges through Game Library.

### CHD discs

Packing uses `chdman` for standalone CHDs. For systems that launch CUE files, a supported CD-ROM expands to a matching BIN/CUE pair. For ISO-based systems such as PSP, a supported DVD CHD expands to ISO. The server compares archive size against the original CHD size. Playlists remain playable with their original disc files. GD-ROMs, parent-dependent CHDs and unsupported track layouts stay as supplied.

With backups enabled, **Restore originals** returns the exact CHD. Restoring from the TPAK alone returns the BIN/CUE or ISO. The server’s TaterPak history records the original CHD size and identifies its backup. Docker includes `chdman`. On macOS, install Homebrew’s `rom-tools` so `chdman` is on the app’s PATH. [CHD extraction guide](https://docs.mamedev.org/tools/chdman.html#extractcd)

## Manage games in place

1. Scan the ROM folder and review system assignments. The server needs write access to the games and the hidden backup directory on the same filesystem. On SMB shares without hard links, TaterPak creates each copy exclusively and reads it back to verify its SHA-256 digest. Allow extra temporary space for the current game and archive. A local cache reduces network traffic. In Docker, remove `:ro` only from the ROM library mount you want the server to manage. The server packs games in the scanned ROM folder. The MiSTer and Xbox shares can stay read-only for playback.
2. Check **Worker ready**, then open **Compression** to choose the mode and **After compression** setting. The default keeps each original under `.TaterPak-Backups` in the library root, preserving its relative path. Backups stay out of the catalog and the server's game shares. They never expire. The optional **Delete original after verification** setting applies to future packing jobs.
3. Save any changes. In **Systems**, open a system and choose **Pack remaining** or use **Pack** for one eligible game. Choose **Pack all systems** on the overview to include every eligible game in the scanned library. Review the count and confirm. You can cancel a job and keep the completed games.

Wait for file transfers to finish before starting a packing job. The [Game Library scan](docs/GAME-LIBRARY.md#game-library-scans) discovers new files. After packing or restoring, the server refreshes the affected folders.

Managed packing accepts supported raw games, NSZ/XCZ, Stellar Xbox CSOs, standalone CHDs, `.nkit.iso` and matching same-stem BIN/CUE pairs. It skips other existing archives, compressed containers such as ZIP and unsupported sets. NKit stays in its supplied form and restores byte for byte. The server reopens and decodes the archive, checks member names, sizes and SHA-256 hashes, and keeps the original if verification fails. For expanded containers, the server checks the original source separately from the archived files. A verified TPAK becomes the active library copy even if it uses as much space as the original or more. Leave room for staging files and the new archive even in delete mode.

In **Systems**, use **Restore** for one packed game or **Restore all** for every packed game in the selected system. The server verifies the restored files before removing the archive. When a backup is available, it restores the exact original. Otherwise, it reconstructs the files stored in the TPAK. Existing destinations block a restore.

In **Backups**, select a system to restore or delete an individual backup. **Restore backups** restores only games that have a retained original. **Delete system backups** removes the retained originals for that system. The server verifies the corresponding TPAKs before permanent deletion and keeps them in the library. Type `DELETE` to confirm.

The table compares the original and compressed bytes for currently packed games. Backups are shown separately and still take space. With all backups kept, the library grows by the size of the archives. The server reconstructs current savings from existing archives on a fresh scan. Lifetime savings also include each subsequent successful managed compression, including repeat conversions. Restores and backup deletion preserve that history. To preserve events involving removed or previously restored archives, also back up the server's game-library data directory. Its `taterpak` subdirectory holds per-game records keyed by library root. Keep the root path stable.

On startup, the server reclaims tracked scratch and work directories left by interrupted jobs. Older untracked directories still require manual review. Hidden `.hold-*` files can contain original data kept for recovery.

## Compression modes

Standard uses 32 predictor inputs. Maximum also tries 64 inputs. Fast load skips neural and CPU-specific block trials and is a good starting point for disc images. Format detection is automatic. Raw files take priority over conflicting archive members. A conflict on either file skips the whole pair. Keep BIOS files, saves, original game lists and any artwork you want to retain separately. TaterPak embeds selected catalog fields.

Each new pack uses up to 32 threads, based on the CPU capacity allocated to the server. This includes Docker CPU limits. Small inputs and larger block sizes can use fewer workers to bound memory.

## Configure Docker

Use the existing [Compose example](docker-compose.yml). The following settings go under the server service. Map only folders that should be visible to that share. Give the server write access to its configuration and cache directories. The ROM mount below is read-only for playback. Remove `:ro` from the ROM mount to manage games in place.

```yaml
volumes:
  - ./config:/config
  - /path/to/roms:/media/roms:ro
  - /path/to/mister-games:/mister/games:ro
  - /path/to/xbox-games:/xbox:ro
  - /path/to/roms/microsoft/xbox360/games:/xbox360/games:ro
  - /path/to/ssd-cache:/cache
environment:
  TATERMOUNT: "1"
devices:
  - /dev/fuse:/dev/fuse
cap_add:
  - SYS_ADMIN
```

For HTTP-only delivery, omit `TATERMOUNT`, `devices` and `cap_add`. The SMB projection is opt-in because it requires `/dev/fuse` in Docker's Linux environment and permission to mount inside the container. SYS_ADMIN grants broad Linux capabilities. Enable it only for a trusted deployment that needs these shares. No host mount propagation is needed. If the host policy blocks FUSE, check the server log. The requested virtual share fails closed when the mount is unavailable.

Set the cache folder to `/cache` on the dashboard. Point each read-only share at the directory containing its games. Recreate the container after changing volume mounts or environment variables. Follow the [MiSTer](docs/GAME-LIBRARY.md#mister-fpga) or [Xbox](docs/GAME-LIBRARY.md#xbox-netiso) steps to configure private LAN networking, logins and SMB clients. TaterMount does not enable these services by itself. Without TaterMount, Samba shares the original directory directly.

ConnectX reads the native Xbox 360 games folder directly even when TaterMount is enabled for MiSTer and the original Xbox. Keep the package files and their data directories together. The server leaves these packages out of managed compression.

### ROM Share

Mount your library at `/media/roms`. Publish the container’s TCP port 445 on your LAN and enable TaterMount with the FUSE settings above. Open **Game Library → ROM Share**, enable sharing and save a dedicated SMB username and password. Open the displayed SMB address in Finder or connect to `\\server\TaterROMs` in File Explorer. Configure a writable cache directory for archives that need full reconstruction.

If your computer already uses port 445, see [SMB networking and port 445](docker/README.md#smb-networking-and-port-445) for Mac and Windows settings and dedicated LAN IP options.

The share keeps the library’s folder layout. Copy ordinary files and playable files from TPAKs directly from the share. Existing library files are protected against edits, moves and deletion over SMB.

Give the ROM mount write access to copy ROMs, TPAKs and folders directly into system folders. The server verifies each uploaded TPAK and checks for filename conflicts before listing its playable files. Wait for transfers to finish before starting a packing job. On the macOS app, ROM Share is displayed as Docker-only.

## Playback and integrity

- The scanner validates the archive index and lists restored names and sizes. Automatic rescans reuse indexes for unchanged files. A manual scan rereads indexes. The SMB view refreshes directory entries after 30 seconds.
- Small downloads and formats needing full reconstruction check the restored sizes and SHA-256 hashes before sending files. Small games up to 64 MiB or the configured memory budget, whichever is lower, load into memory. Larger single-file Switch packages use the range reader when the cache can hold a read window and its index. It validates the compressed payload before the first byte and checks each encoded record before serving its range. New Switch archives decode one 32 MiB block at a time. Other large downloads and paired games above the memory threshold use a private disk cache.
- For a large single-member image with direct block offsets, SMB checks the complete compressed payload on first open and records each compressed block's SHA-256. It checks those hashes again on cache misses, decoding aligned groups of up to four 512 KiB blocks for revision 5, or one block for revision 6. This permits seeks without restoring a full ISO. The first pass can be slow over a NAS. The random-read path checks encoded records and lengths. Full decoded member SHA-256 verification happens during packing or a full restore.
- Cache defaults are 512 MiB of memory and 20 GiB of disk. These limits cover cached data and reservations. Active entries stay pinned. Idle entries are evicted least-recently-used first. A file exceeding the available disk budget cannot be staged. Allow additional room for worker processes, temporary input copies and reconstruction maps. Use a writable cache outside the library and shares. A crash can leave private temporary directories behind.
- The dashboard reports the most recent packing job for this server process. No archive filenames, host paths or packing controls are added to the paired-player protocol. The core still needs to support the restored format. Use trusted games and cue sheets.

## Build and test

On macOS or Linux, install CMake 3.18+, a C++17 compiler and development libraries for zlib, Zstandard, LZ4, FLAC and Ogg. Linux also uses OpenSSL Crypto. The worker uses POSIX file descriptors. The Windows server does not ship this worker.

```sh
make build-taterpak
make test-taterpak
```

Place `build/taterpak/taterpak-worker` beside the server executable, install it on PATH, or set `TATERPAK_WORKER` to its absolute path. For Switch packing, install NSZ 5.0.0 on PATH and upload your keys in the dashboard. The macOS app launcher includes the usual Homebrew directories in the server PATH. Use the matching frontend build. To build the Docker image from this source, use `docker build -f docker/Dockerfile -t tater-tube-server:dev .` and select that local image in Compose.

The native worker bundles TaterPak source with revision 6 support in `native/taterpak/vendor`. Use the worker built with this server. The worker uses the same range planner and block reader as the standalone SDK for directly stored members. Tater Tube opens the archive in the configured library, passes that descriptor to the worker, and caches decoded windows for its clients. [TaterPak](https://github.com/TaterTotterson/TaterPak)

The upstream TaterPak code is covered by the [MIT notice](native/taterpak/licenses/TaterPak.txt). The macOS app and Docker image include it with the worker’s dependency notices.

Integration tests use synthetic games. A read-only Linux ARM64 Samba test verified that ordinary and projected ROMs were readable together and that a 72,000,003-byte image matched the original. A writable ROM Share on Docker Desktop for Mac also served a regular ROM and a TPAK-backed ROM byte for byte and accepted a new ROM upload. Physical MiSTer and Project Stellar startup, timeouts and throughput still need hardware testing.
