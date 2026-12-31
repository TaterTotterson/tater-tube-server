# Server guide

Start at the dashboard. Add the folders you want to share, pair a player,
then set up any channels, video options, or background jobs you need.
[Install and pair](../README.md#quick-start) · [Game Library and console setup](GAME-LIBRARY.md)

| Task | Guide |
| --- | --- |
| Share movies, TV, or music | [Local media](#local-media) |
| Build channels or share playlists | [Tube TV](#tube-tv) · [YouTube](#youtube) |
| Set up optional Usenet browsing | [Discovery](#discovery) |
| Configure video conversion | [Hardware transcoding](#hardware-transcoding) · [Console HDR playback](#console-hdr-playback) · [Upscaling](#upscaling) · [HDR enhancement](#hdr-enhancement) |
| Run background tasks | [Background processing](#background-processing) · [Standalone Processor](#standalone-processor) |
| Connect Sonarr or Radarr | [Media managers](#media-managers) |

## Dashboard

| To see | Open |
| --- | --- |
| What's playing, with artwork and elapsed time for games | **Overview → At a glance** |
| Stream details or the last time a player checked in | **Overview → Playback** or **Player status** |
| Provider and system information | **Overview → Server health** |
| Recent videos and games, with watch or play time | **Queue → Playback activity** |
| Background jobs and NZB processing | **Queue → Background work** |

Use **Setup guide** in the top bar to reopen the setup steps. The sun or moon
changes the theme for the current browser. The account menu shows the
server version and sign-out controls.

### Dashboard access

A new server opens its dashboard without a login by default. To require
credentials, open **Settings → Dashboard access**. Use **Players** to manage
paired devices and revoke access for players you no longer use.

## Local media

1. In **Media libraries → Libraries**, turn on **Share media with players**.
2. Add each folder and choose its library type. On Docker, use the path
   inside the container.
3. Save your changes before choosing **Scan libraries**. Changes stay in
   the form as you switch tabs.

| Library type | Example container path | How it appears in the player |
| --- | --- | --- |
| Movies | `/media/movies` | Movie titles |
| TV Shows | `/media/tv` | Shows, seasons, and episodes |
| Music | `/media/music` | Artists, albums, and tracks |
| Folders | `/media/home-videos` | Original folder structure |

Updated Xbox and Xbox 360 Retro apps send a viewing event when a movie or
episode stops or completes. The server saves it alongside the resume position.
After Tater Core syncs activity, these events can inform Watch picks.

In **Automatic scans**, turn on **Real-Time Monitoring** to pick up folder
changes and **Scheduled Safety Scan** to catch changes a network share may
miss. **Statistics** shows the index totals. **Library IDs** shows identifiers
for the configured libraries.

Set up poster downloads and NFO metadata in **Artwork & metadata**. Automatic
scans now check new movies, shows, and albums for missing artwork, and work
through older gaps in small batches. Unmatched items are retried daily. Movie
and TV lookups need a saved TMDB API key. Saving artwork or metadata beside
the media requires write access to that folder.

### Sync Offline on Retro

On a compatible Tater Tube Retro player, open **Settings → Sync Offline** to
choose local movies or individual TV episodes. The server converts each
selection into a complete file for that device, then the player downloads it.
Retro shows conversion and download progress separately. The server makes MP4
files for Switch and Linux-based players and Xvid AVI files for Xbox and Xbox
360. Games continue to use the Game Center download and install paths.

The prepared video copies are cached in the server's data folder under
`offline-media`. Keep enough free space there and on each player for the
selected titles. Clearing offline data on a player removes its downloaded
videos and selections; it does not remove the server's prepared copies.

## Tube TV

Open **Tube TV → Schedule** to make channels from your own library. Enable
automatic channels for a lineup based on your library, or choose the media
yourself in **Custom channels**. Each channel can have a schedule, commercial
and bumper groups, and a logo. Check **TV guide** for the lineup.

## Over The Air

1. Sign in to Tater Tube Server as an admin and choose **Over The Air** in the sidebar.
2. Leave the address blank to discover your HDHomeRun automatically, or enter the
   tuner's private IPv4 address. If discovery fails, enter the address manually.
3. Open **Over The Air** in a paired version of Tater Tube Retro that supports
   server-provided channels.

Players watching the same channel use one tuner. Watching a different channel
uses another available tuner. Compatible Switch Retro builds request an
H.264/AAC stream from the server; the Xbox and Xbox 360 request their own
console formats. Each console output is converted from the shared tuner feed.

## YouTube

Open **Library → YouTube** and choose how to add a playlist.

- In **Playlist Shop**, preview **Public Access Starter** and choose
  **Add to playlists**.
- In **My playlists**, paste a public or unlisted YouTube playlist link or ID,
  give it a name, and choose **Add playlist**.

Use the arrows to set the order shown on every paired Retro player. Playlists
you add or remove here affect what Retro sees. The original stays on YouTube.

On Retro, open **Public Access**. Pick a video, shuffle a list, or use
**TV Mode** for channels. Keep the server online for playback. For playlists
saved on an older Retro installation, add them to the server once.

The server looks up the first 500 entries of each playlist on demand and
keeps results for 15 minutes. It relays a seekable H.264/AAC MP4 within
the selected quality limit. Actual resolution depends on the formats YouTube
offers. Private, restricted or incompatible videos may be unavailable.
Docker and macOS builds include yt-dlp and Deno. For a standalone CLI install,
put both tools on the server's PATH. The server does not store video files.

## Discovery

Use **Settings → Usenet providers** to connect your NNTP providers. Add your
Newznab indexers under **Settings → Stream catalog**. Paired players can
then browse Discovery. You can use your local libraries on their own.

## Hardware transcoding

Direct play sends the original media to a compatible player. When the server
needs to convert a video, the GPU can help. Apple VideoToolbox is available
in the native macOS app. For Docker, give each container that will use a GPU
access to it.

| Hardware | Docker Compose service settings | Unraid template |
| --- | --- | --- |
| **NVIDIA NVENC** | `gpus: all` and `NVIDIA_DRIVER_CAPABILITIES: all` under `environment` | Add `--gpus all` in **Extra Parameters** and set the variable `NVIDIA_DRIVER_CAPABILITIES` to `all`. |
| **AMD VAAPI** or **Intel Quick Sync / VAAPI** | Add `/dev/dri:/dev/dri` under `devices`. | Add a **Device** with `/dev/dri` as both host and container path. |

NVIDIA requires a working host driver and NVIDIA Container Toolkit, or the
NVIDIA Driver plugin on Unraid. Add `--runtime=nvidia` if your host uses the
NVIDIA runtime explicitly.

After changing device access, recreate the container. Run **Auto Detect** in
**Settings → Video conversion** on the Server or
**Settings → Processing** on the Processor, then save the result.

If hardware detection fails, check `nvidia-smi` inside the NVIDIA container
or look for a `/dev/dri/renderD*` device on AMD and Intel. Leave **Hardware
Device** blank unless you need a specific render node. Test with a title
that requires transcoding and check the logs for any encoder errors.

## Console HDR playback

Original Xbox and Xbox 360 video output is SDR. For a movie, episode, or Tube
TV segment sent to these players, the server checks the source. When it
detects HDR, FFmpeg converts the color to SDR so the picture does not look
washed out. If the configured FFmpeg cannot perform that conversion, the
server reports a playback error instead of sending incorrect colors.

This is separate from **HDR enhancement**, which adds an HDR10 presentation
to SDR video for compatible players. Keep FFmpeg available to the server
handling console playback. [Video conversion setup](#hardware-transcoding)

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

## HDR enhancement

**Settings → HDR enhancement** offers Conservative, Balanced, and Vivid
strengths. It gives SDR video an HDR10 presentation during transcoding on a
compatible player and can run alongside upscaling. Native HDR and direct play
keep their existing playback behavior. Console HDR-to-SDR playback has its own
conversion path. Use **Auto Detect** to check HDR enhancement support before
enabling it.

## Background processing

Open **Settings → Background jobs** on the Server or **Jobs** on the
Processor. Use a writable library folder for any job that saves files beside
your media.

| Job | When to use it |
| --- | --- |
| [Library optimization](#library-optimization) | Convert eligible video files or remove tracks you don't need |
| [Breaks & credits](#breaks--credits-and-seek-previews) | Find commercial transitions and ending credits |
| [Seek previews](#breaks--credits-and-seek-previews) | Show thumbnails when seeking during playback |
| [TaterPak](../TATERPAK.md) | Compress games and manage original backups |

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

After one failed attempt, the optimizer moves on. It tries that file again
once the file or conversion settings change. Review the error in **Cleanup**
or the optimizer's **History**. Dismissing the notice keeps the file.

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

To request a replacement, connect Radarr or Sonarr and use matching library
paths. After you confirm the match, Tater Tube moves the file to quarantine
and asks the manager to rescan and search. [Media managers](#media-managers)

## Media managers

1. Open **Settings → Media managers → Core** and enable **Service Engine**.
2. In **Instances**, add Radarr for movies or Sonarr for shows. Enter a
   **Friendly Name**, its reachable **Server URL**, and the **API Key**.
   Select **Add Server** and save your changes.
3. To receive upgrade or rename notifications, go back to **Core**. Enter
   Tater's address as seen by the media manager in **Tater Tube Server
   Callback URL**, then choose **Setup Webhooks**.

If the log shows `no route to host` and Tater is on Unraid **Custom: br0**,
check Docker's host access setting. [Sonarr and Radarr troubleshooting](../docker/README.md#sonarr-or-radarr-cant-reach-the-host)

## Standalone Processor

Use the Processor for background jobs on a separate machine, or run it next to
the Server as an independent instance. The same Docker image runs in Server
mode by default. Set `TATER_TUBE_MODE=processor` for a Processor container,
and give it its own `/config` folder. Linking it to the playback Server is
optional.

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

## Development

Use Go 1.26 and Node.js 24. Run these commands from the repository root.

```bash
make build-frontend
go run ./cmd/tater-tube-server serve --config ./config.yaml
```

For live dashboard edits, use the Vite development server alongside the Go
backend. [Dashboard development](../frontend/README.md)
