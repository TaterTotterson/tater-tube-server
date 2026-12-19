# Tater Tube Server

<p align="center">
  <img src="./frontend/public/tater-tube-logo-leaning-transparent.png" alt="Tater Tube" width="420" />
</p>

<p align="center">
  <a href="https://tatertube.tv">
    <img src="https://img.shields.io/badge/Tater%20Tube-Website-F28C28?style=for-the-badge" alt="Visit the Tater Tube website" />
  </a>
  <a href="https://github.com/TaterTotterson/Tater-Tube-Player">
    <img src="https://img.shields.io/badge/Tater%20Tube%20Players-2D333B?style=for-the-badge&amp;logo=github&amp;logoColor=white" alt="Tater Tube Players on GitHub" />
  </a>
  <a href="https://github.com/TaterTotterson/tater-tube-server/releases">
    <img src="https://img.shields.io/badge/Downloads%20%26%20Releases-2D333B?style=for-the-badge" alt="Downloads and release notes" />
  </a>
</p>

Tater Tube brings your movies, shows, music and games to your own players. Set up
local libraries, turn them into shared live-style **Tube TV** channels, and
manage playback from a browser. Optional Discovery connects to your own
Newznab and NNTP services.

## Choose your mode

**Server and Processor use the same Docker image.** The setting on each
container decides which app starts.

| Mode | What it does | How to choose it |
| --- | --- | --- |
| **Server** | Pairs players, streams your library, runs Tube TV, and can run background jobs. | Leave `TATER_TUBE_MODE` unset. This is the default. |
| **Processor** | Runs Library Optimization, Breaks & Credits, and Seek Previews on mounted media. | Set the container variable `TATER_TUBE_MODE=processor`. |

For playback, start with [Server setup](#quick-start). To offload background
jobs, keep your Server running and create a second container for the
[Processor](#standalone-processor). Each container needs its own `/config`
folder. They can mount the same media.

## Quick Start

### Docker Compose

Add the library folders you want to serve to this Compose file.

```yaml
services:
  tater-tube-server:
    image: ghcr.io/tatertotterson/tater-tube-server:latest
    container_name: tater-tube-server
    ports:
      - "8080:8080"
    volumes:
      - ./server-config:/config
      - /path/to/movies:/media/movies:ro
      - /path/to/tv:/media/tv:ro
    restart: unless-stopped
```

Add [GPU access](#hardware-transcoding) for your hardware, then run
`docker compose up -d`. The example mounts the media read-only. Use `:rw`
for any library this instance should write to for artwork, sidecars, or
optimization.

### Unraid

Create a container with the settings below. Add the [GPU settings](#hardware-transcoding)
for your machine before starting it.

| Template setting | Example |
| --- | --- |
| Repository | `ghcr.io/tatertotterson/tater-tube-server:latest` |
| Network Type | Bridge |
| Web UI port | Host `8080` → container `8080` |
| Appdata path | `/mnt/user/appdata/tater-tube-server` → `/config` |
| Media paths | `/mnt/user/media/movies` → `/media/movies` and `/mnt/user/media/tv` → `/media/tv` |

The template can use the [Tater Tube Unraid icon](https://raw.githubusercontent.com/TaterTotterson/tater-tube-server/main/frontend/public/unraid-icon.png).

In bridge mode, change the **host** port if `8080` is taken. In host mode,
set the `PORT` variable to the port the app should listen on, and omit the
port mapping.

### macOS

On an Apple Silicon Mac with macOS 14 or newer, download the
`Tater-Tube-Server-vX.Y.Z.dmg`, drag **Tater Tube Server** into Applications,
and open it. The dashboard opens on first launch. The menu bar icon opens the
dashboard, controls the Server, shows logs, and checks for updates. FFmpeg and
VideoToolbox support are bundled. [Download the macOS app](https://github.com/TaterTotterson/tater-tube-server/releases/latest)

The macOS app stores its data in `~/Library/Application Support/Tater Tube Server`.
Docker and Unraid store it in the folder you map to `/config`.

### Find your way around

**Overview → At a glance** shows all active streams in player order, with
movie or series posters when available. Choose **Playback** for stream
details, **Player status** to check devices, or **Server health** for
providers and system information. **Queue** has playback history by source
and a **Background work** tab for jobs and NZB processing. In **Cleanup**,
choose a status tab to review flagged files.

In **Media libraries**, switch between **Libraries**, **Automatic scans**,
**Artwork & metadata**, **Statistics**, and **Library IDs**. Changes stay
in the form while you switch tabs. Save before leaving the page.

**Setup guide** in the top bar links directly to each setup step. The sun
or moon switches the dashboard theme on this browser. Open the account
menu for the version and sign-out controls.

### Add media and pair a player

1. Open the dashboard at `http://SERVER-IP:8080` or the port you chose.
2. Open **Settings → Video conversion**, run **Auto Detect**, and
   save the working encoder. GPU acceleration is especially useful for
   Tube TV and formats a player needs the Server to convert.
3. Open **Media libraries**, turn on **Share media with players**, add a
   library and its folder, then choose **Save & scan**. In Docker, use the
   container path such as `/media/movies`. On macOS, choose the actual folder.
4. Under **Players → Pair player**, create a pairing code.
   Enter the Server URL and code in your player.

For optional Discovery, set up **Settings → Usenet providers** and
**Settings → Stream catalog**. Local libraries work on their own.

The dashboard starts with login disabled. You can enable it under
**Settings → Dashboard access** before exposing the dashboard outside
your trusted network.

## YouTube

Open **Library → YouTube → Playlist Shop** to preview **Public Access Starter**
and select **Add to playlists**. It appears in **My playlists** and on your
paired players. You can also paste a public or unlisted YouTube playlist link
or ID in **My playlists**, give it a name and select **Add playlist**.
Use the arrows to change browsing order. Editing or removing a playlist here
changes the list for every paired Retro player. Your original stays on YouTube.

Open **Public Access** on Retro to see changes. Pick a video, shuffle a list,
or use **TV Mode** for shuffled channels. The server must stay online.
Playlists saved on older players need to be added to the server once.

The server looks up the first 500 entries of each playlist on demand and
keeps results for 15 minutes. It relays a seekable H.264/AAC MP4 within
the selected quality limit. Actual resolution depends on the formats YouTube
offers. Private, restricted or incompatible videos may be unavailable.
Docker and macOS builds include yt-dlp and Deno. For a standalone CLI install,
put both tools on the server's PATH. The server does not store video files.

## Game Library

Use **Game library** to share your own ROMs with paired
Tater Tube Retro and Linux/Steam players. Games run on the player. The server
only indexes and delivers files. Game Library runs in Server mode.

1. Give the server read access to your collection. Docker users can add
   `/path/to/roms:/media/roms:ro` and optionally `/path/to/bios:/media/bios:ro`
   to the volumes in the example above.
2. In **ROM & BIOS folders**, choose a ROM folder and select **Save and scan**. A folder can be
   named for a system, such as `SNES`, or nested, such as `Nintendo/N64`.
   Match the system folder once. For example, `3do/Game A/Game A.cue` and
   `3do/Game B/Game B.chd` share a single **3DO** entry under **Systems**.
   The games and their disc tracks can stay in their own folders.
3. Under **Systems**, check **Needs review only** for unidentified folders.
   Choose the correct system or **Ignore** in the dropdown. You can assign
   multiple folders to one system. Save and scan again. Manual choices
   survive rescans of the same root. Use **Scanning & covers** to set up
   automatic scans and box art.
4. In Retro, open **Settings → Tater Tube Server** and pair with the code from
   **Players → Pair player → Create code**. Already paired? Just open
   **Game Center**. The player filters out missing emulator cores and
   incompatible ports.

### Tater's Picks on Retro

Tater Tube Core chooses **Watch** and **Play** in the same refresh. The
movie and TV list keeps all its slots. For games, Core uses the household’s
shared Game Center history, including favorites, recent games and time spent
playing. Playing a port counts toward the same ROM. Each Retro player shows
up to three games it can run from Core's ranked list of six.

Update the server, Retro and Tater Tube Core together. Choose **Make Fresh
Picks** in Core to refresh both lists now. Enable **Picks welcome** on Retro
for spoken suggestions. Press **X** to hear the current pair again.

With a **Generate** model selected in **Tater → Images**, Tater Tube Core
prepares pixel scenes by default when the
picks are published. New picks replace outdated artwork requests. A card
already rendering can finish, and waiting cards have up to four hours to
start. The server caches up to 512 thumbnails in
`.tater-tube/local-media/retro-pick-art`. Regular players keep their original
posters and movie and TV selections. The cache never overwrites library files.

### Retro pixel covers

1. Install **Tater Tube Core** in Tater and keep Tater running.
2. Choose **Generate** and **Edit** models in **Tater → Images**.
3. Link **Tater Tube Server** to **Tater** using the server’s pairing PIN. Skip this step if you’re already paired.
4. In the server, turn on **Settings → Background jobs → Retro pixel art**.
   This queues the scanned movie, TV show and game libraries. Check progress
   under **Background work**.

If the server keeps waiting for Core, check **Tater Tube Core → Settings →
Art & voice → Pixel art for Retro**. This Core setting is on by default.
The server’s background job is off until you turn it on.

- **Edit** redraws existing artwork, including TMDB posters and Libretro
  box art. Until Edit is ready, those titles keep their existing artwork.
- **Generate** creates a Picks-style scene from library details when the
  title has no art. All seasons of a show share one series cover.
- Core processes one cover at a time, gives Picks priority and pauses the
  cover job during playback. Large libraries can take a long time.
- **Regenerate** redraws movies, TV shows, games or the entire library.
  Retro keeps the previous cover until the new one is ready. Reopen the
  library to see the latest covers.

Generated PNGs live in **Tater Pixel** beside your movies, inside each
show folder and under each matched game system. Give the server write access
to these folders. If a folder is unavailable or read-only, the server shows
the affected path and skips the render. Fix the folder and select **Retry
failed covers** or let Core retry automatically after 15 minutes.
Downloaded movie, TV and album artwork also needs write access to its
library. The scan shows any write error and keeps successful matches.
Regular players keep their original art. Switch off the job to restore
ordinary covers in Retro without deleting the copies.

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

### Covers, metadata and discs

The scanner reads titles, descriptions, genres, release years and image
paths from EmulationStation `gamelist.xml`. It also recognizes images with
the ROM's base name beside the game or in `images`, `covers`, `boxart` or
`media/box2dfront`. PNG, JPEG and WebP work. Without a game list it uses
the filename. The optional [Libretro box art lookup](https://docs.libretro.com/guides/roms-playlists-thumbnails/)
requests a matching cover from GitHub when Game Center or Tater's Picks
displays a game without local art. This sends the system and filename stem. It is off by default.

With saving off, online covers are previews only. To save covers with your
ROMs, open **Game library → Scanning & covers**, enable Libretro lookup and
**Save covers in each system’s Tater Tube folder**, then select **Save and scan**.
The scan can import matching covers cached by earlier versions. **Game art**
shows local artwork coverage, current lookups, saves, misses and errors.
Lookups happen as players or Core request art. The counters restart at each
scan, which picks up saved files as local art. Each system gets its own
folder when a cover is available. Subfolders and filenames match
your ROMs, even if you change a game's display title.

```text
NES/Game.nes                → NES/Tater Tube/covers/Game.png
SNES/Game.sfc               → SNES/Tater Tube/covers/Game.png
SNES/RPG/Adventure.sfc      → SNES/Tater Tube/covers/RPG/Adventure.png
```

Existing artwork takes priority. Tater Tube leaves it in place and never
overwrites a cover. Turning off either option stops new copies and keeps saved
covers available offline. If a save fails, check the folder shown in **Game library**
and open the game again after restoring write access.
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

### Saves and privacy

All paired players on this server share one household's game saves,
favorites, recents and playtime. The player checks saves before launch and
syncs after exit. Save states are separate for each exact core build.
Controller backups belong to the paired player. Keep the dashboard on your
trusted network and enable dashboard authentication. Revoke players you no
longer use. Only share game and BIOS folders you intend these players to read.

Back up `.tater-tube/games` under the server metadata root along with your
configuration. The game ID includes the root, system and relative path.
Renaming or moving a ROM creates a new entry. The previous saves are retained.
Clearing the ROM folder setting disables sharing without deleting the files.

## Hardware Transcoding

Pass the GPU through to each container that will use it. Direct play uses the
original media. Playback that needs transcoding can use the configured GPU or
the CPU.

| Hardware | Docker Compose service settings | Unraid template |
| --- | --- | --- |
| **NVIDIA NVENC** | `gpus: all` and `NVIDIA_DRIVER_CAPABILITIES: all` under `environment` | Add `--gpus all` in **Extra Parameters** and set the variable `NVIDIA_DRIVER_CAPABILITIES` to `all`. |
| **AMD VAAPI** or **Intel Quick Sync / VAAPI** | Add `/dev/dri:/dev/dri` under `devices`. | Add a **Device** with `/dev/dri` as both host and container path. |

NVIDIA requires a working host driver and NVIDIA Container Toolkit, or the
NVIDIA Driver plugin on Unraid. Add `--runtime=nvidia` if your host uses the
NVIDIA runtime explicitly. Apple VideoToolbox is available in the native macOS app.

After changing device access, recreate the container. Run **Auto Detect** in
**Settings → Video conversion** on the Server or
**Settings → Processing** on the Processor, then save the result.

If hardware is unavailable, check `nvidia-smi` inside the NVIDIA container or
look for a `/dev/dri/renderD*` device on AMD and Intel. Leave **Hardware Device**
blank unless you need a specific render node. Check the logs for encoder errors
and verify playback with a title that requires transcoding.

## Standalone Processor

Use the Processor for background jobs on a separate machine, or run it next to
the Server as an independent instance. A link to the Server is optional.

### Start the Processor container

On **Unraid**, create a separate container with the same repository image.
Add a **Variable** with **Key** `TATER_TUBE_MODE` and **Value** `processor`.
Map a separate appdata folder such as `/mnt/user/appdata/tater-tube-processor`
to `/config`, and map the shared media folders read/write. In bridge mode,
map a host port such as `8090` to container port `8080`.

With **Docker Compose**, add this service to your file, or save it in a Compose
file on the processing machine and run `docker compose up -d`.

```yaml
services:
  tater-tube-processor:
    image: ghcr.io/tatertotterson/tater-tube-server:latest
    container_name: tater-tube-processor
    environment:
      TATER_TUBE_MODE: processor
    ports:
      - "8090:8080"
    volumes:
      - ./processor-config:/config
      - /path/to/movies:/media/movies:rw
      - /path/to/tv:/media/tv:rw
    restart: unless-stopped
```

In this bridge-mode example, open `http://PROCESSOR-IP:8090`. In host mode,
omit the port mapping and set `PORT=8090`. Pick a free port when both
containers share the same IP. On separate machines, they can use the same
port.

With the native binary, run
`tater-tube-server processor --config=/path/to/processor/config.yaml`. A new
native Processor configuration defaults to port `8090`.

### Set up jobs and link the Server

1. In **Libraries**, add your mounted media folders, select the processing jobs
   for each library, and save.
2. In **Jobs**, enable the tasks you want. For unattended Library Optimization,
   turn on **Automatic optimization** and select Library Optimization on the
   libraries it should handle. Configure [GPU access](#hardware-transcoding) if
   you plan to use hardware acceleration.
3. Disable the corresponding processing jobs on the playback Server for
   libraries you offload. Keep the libraries configured on the Server for
   playback. It can read the markers and portable seek previews from the
   shared files.
4. To link them, create a token in **Server → Settings → Processing nodes**.
   Paste the token and the Server dashboard URL into **Processor → Settings →
   Server link**. The Server dashboard shows node and job status. The Processor
   can use the linked Server’s playback activity for job pauses.

Use **Overview** to see indexed files, queued jobs, flagged files, and lifetime
optimization savings. **Pause queue** holds new jobs while the current file
finishes.

### Keep playback smooth

In **Settings → Breaks & credits**, turn on **Pause for playback** to
pause scans while anyone is watching. This includes Tube TV and players
watching buffered video. Finished results stay saved. The interrupted video
is retried after the last player stops.

**Library optimization** has its own **Pause for playback** switch. On
Linux and macOS a conversion pauses in place. Other platforms finish
the current conversion step before waiting. The original file stays in
place until playback ends and the output passes validation.

Automatic media and game scans, seek previews, scheduled health checks,
library sync, metadata backups and queue cleanup share the same playback
signal. Scans and backups wait between files. Health checks finish the
current batch, and scheduled syncs finish the current run. Changes from
watched folders stay queued. Manual library scans remain available when
the scanner is free.

While anyone is watching, normal and low-priority NZB imports stay queued.
Running imports can finish. High-priority work, including a new play
request, can still start. The server leaves manual pauses in place.

Check **Queue → Background work** for the pause reason. A linked Processor
needs playback pausing enabled under **Settings → Server link** too.
It checks in every 10 seconds. If a player disappears without reporting
a stop, its last signal can keep the queue paused briefly.

## Local Media

Use **Media libraries** to manage the folders that paired players
can browse.

| Library type | Example container path | How it appears in the player |
| --- | --- | --- |
| Movies | `/media/movies` | Movie titles |
| TV Shows | `/media/tv` | Shows, seasons, and episodes |
| Music | `/media/music` | Artists, albums, and tracks |
| Folders | `/media/home-videos` | Original folder structure |

Open **Automatic scans & folder monitoring**. Use **Real-Time Monitoring** to pick up folder changes and **Scheduled Safety
Scan** to catch changes a network share may miss. Artwork and NFO metadata can
be written beside the media on writable mounts. For optional TMDB matching,
open **Media libraries → Artwork & metadata** and enter your API key.

## Tube TV

Create shared live-style channels from your library under **Tube TV →
Schedule**. Enable automatic channels or open **Custom channels** to choose the
media yourself. Each channel can have a schedule, commercial and bumper groups, and a
logo. See the current lineup in **TV guide**.

## Upscaling

Use **Settings → Upscaling** to choose **Standard (Spline36)**, **Auto
AI**, **AI Upscaling**, or **Off**. Upscaling applies when playback needs a
higher resolution. Compatible SDR video gets one AI 2× pass, with Spline36
finishing the resize when more scaling is needed. If an AI model can’t run,
the Server tries compatible fallback models and can continue with Standard
upscaling.

**Auto Detect** checks available models and warms the shader cache when
supported. The first use of a model or a driver update can still take longer.
AI uses FFmpeg libplacebo with Vulkan. The native macOS app includes
MoltenVK for Apple Silicon.

<details>
<summary>AI model choices</summary>

| Models | Best suited for |
| --- | --- |
| FSRCNNX Fast (8-feature) and Quality (16-feature) | General video |
| Anime4K Balanced (CNN M) and Quality (CNN L) | Anime and animation |
| ArtCNN Balanced (C4F16), Restore (C4F16 DS), and Quality (C4F32) | Animation, line art, and CG |

</details>

## HDR Enhancement

**Settings → HDR enhancement** offers Conservative, Balanced, and Vivid
strengths. It gives SDR video an HDR10 presentation during transcoding on a
compatible player and can run alongside upscaling. Native HDR, direct play,
and Tube TV keep their existing playback behavior. Use **Auto Detect** to
check support before enabling it.

## Background processing

Choose **Settings → Background jobs** on the Server or **Jobs** on the Processor. Each
task can run on a writable local library or mounted share.

### Library Optimization

Use **Analyze** to preview eligible files. Choose HEVC for broad compatibility
or AV1 when your equipment supports it. The AV1 preset converts eligible HEVC
files. The HEVC preset can apply track cleanup while keeping existing AV1 video.
You can keep the best English main audio track, copy or convert the audio, and
choose which subtitles to retain.

Dolby Vision is protected by default. If you turn protection off, track-only
cleanup can preserve the original Dolby Vision stream. A Dolby Vision file that
needs video re-encoding is converted to HDR10 using a working libplacebo path.

The optimizer validates the output and checks the size savings before replacing
a source. Working files and safety copies live beside the media, so keep free
space on that drive. The lifetime savings figure measures how much smaller the
optimized files are. Quarantined originals still take space until their safety
period ends.

After one failed attempt, the optimizer moves on to the next video. Scans,
restarts and ordinary manual runs skip the failed file until it or the
conversion settings change. Review the error in **Cleanup** or the optimizer’s
**History**. Dismissing a notice keeps the file and does not retry it.

### Breaks & Credits and Seek Previews

**Breaks & Credits** finds likely commercial transitions and ending credits.
**Seek Previews** adds thumbnails while scrubbing through a video. The jobs
automatically pick up new and changed media when enabled. They reuse valid
sidecars and save them beside the video as `.tater-markers.json` and
`.tater-preview.bif`. Creating a sidecar in a read-only folder reports a
write-access error.

On **Overview → Now playing**, each player shows the saved frame for its
current position. The picture changes in ten-second steps and follows seeks.
Videos without a usable preview keep their usual artwork. Opening the
dashboard never starts preview generation.

### Library Cleanup

Both dashboards list files flagged by their processing jobs. Review the
diagnostic evidence. An optimization error such as low disk space gives you
a notice you can dismiss. If a job also detects signs of damaged media,
you can quarantine the file or confirm permanent deletion.

To request a replacement, configure Radarr or Sonarr in **Media Managers**
and use matching library paths. After you confirm the match, Tater Tube moves
the file to quarantine and asks the manager to rescan and search.

## Updating

- **Docker Compose** — Run `docker compose pull`, then `docker compose up -d`.
- **Unraid** — Check for container updates and choose **Apply Update**.
- **macOS** — Use **Check for Updates** from the menu bar icon.

Keep your existing `/config` mount and, for Processor containers, the
`TATER_TUBE_MODE=processor` variable when recreating a container.

## Development

Use Go 1.26 and Node.js 24.

```bash
make build-frontend
go run ./cmd/tater-tube-server serve --config ./config.yaml
```

For frontend development, run `npm ci` and `npm run dev` in `frontend`.

## Credits and License

Tater Tube Server is based on [javi11/altmount](https://github.com/javi11/altmount).
Tube TV logo browsing uses [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos).

The Server is licensed under the [GNU AGPL v3](LICENSE). Portions derived from
AltMount retain the upstream MIT notice in [NOTICE](NOTICE).

## Trademarks

Use of the Tater name and logo is covered by the [Tater Trademark Policy](TRADEMARKS.md).
