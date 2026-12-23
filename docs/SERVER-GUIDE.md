# Server guide

Use this guide to configure media libraries, playback, and processing after
installing Tater Tube Server. [Quick start](../README.md#quick-start) ·
[Game Library and console setup](GAME-LIBRARY.md)

| Task | Guide |
| --- | --- |
| Share movies, TV or music | [Local Media](#local-media) |
| Build channels or share playlists | [Tube TV](#tube-tv) · [YouTube](#youtube) |
| Set up optional Usenet browsing | [Discovery](#discovery) |
| Configure video conversion | [Hardware Transcoding](#hardware-transcoding) · [Upscaling](#upscaling) · [HDR Enhancement](#hdr-enhancement) |
| Run background tasks | [Background processing](#background-processing) · [Standalone Processor](#standalone-processor) |

## Dashboard

**Overview → At a glance** shows active media streams and games. Game cards
show elapsed time and cover art when available. Choose **Playback** for more
detail, **Player status** to check devices, or **Server health** for provider
and system information. **Queue** shows recent streams and has a
**Background work** tab for jobs and NZB processing.

In **Media libraries**, switch between **Libraries**, **Automatic scans**,
**Artwork & metadata**, **Statistics**, and **Library IDs**. Changes stay
in the form while you switch tabs. Save before leaving the page.

**Setup guide** in the top bar links directly to each setup step. The sun
or moon switches the dashboard theme on this browser. Open the account
menu for the version and sign-out controls.

### Dashboard access

A new server opens its dashboard without a login by default. To require
credentials, open **Settings → Dashboard access**. Use **Players** to manage
paired devices and revoke access for players you no longer use.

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

## Discovery

Use **Settings → Usenet providers** to connect your NNTP providers. Add your
Newznab indexers under **Settings → Stream catalog**. Paired players can
then browse Discovery. You can use your local libraries on their own.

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

For frontend development, run `npm ci` and `npm run dev` in `frontend`.
