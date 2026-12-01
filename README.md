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

Tater Tube brings your movies, shows, and music to your own players. Set up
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

### Add media and pair a player

1. Open the dashboard at `http://SERVER-IP:8080` or the port you chose.
2. Open **Configuration → Hardware Transcoding**, run **Auto Detect**, and
   save the working encoder. GPU acceleration is especially useful for
   Tube TV and formats a player needs the Server to convert.
3. Open **Configuration → Local Media**, add a library and its folder, then
   choose **Save Local Media** and **Scan Libraries**. In Docker, use the
   container path such as `/media/movies`. On macOS, choose the actual folder.
4. Under **Configuration → Tater Tube Players**, create a pairing code.
   Enter the Server URL and code in your player.

For optional Discovery, set up **Configuration → NNTP Providers** and
**Configuration → Newznab Stream**. Local libraries work on their own.

The dashboard starts with login disabled. You can enable it under
**Configuration → Authentication** before exposing the dashboard outside
your trusted network.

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
**Configuration → Hardware Transcoding** on the Server or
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
4. To link them, create a token in **Server → Configuration → Processing Nodes**.
   Paste the token and the Server dashboard URL into **Processor → Settings →
   Server link**. The Server dashboard shows node and job status. The Processor
   can use the linked Server’s playback activity for job pauses.

Use **Overview** to see indexed files, queued jobs, flagged files, and lifetime
optimization savings. **Pause queue** holds new jobs while the current file
finishes.

## Local Media

Use **Configuration → Local Media** to manage the folders that paired players
can browse.

| Library type | Example container path | How it appears in the player |
| --- | --- | --- |
| Movies | `/media/movies` | Movie titles |
| TV Shows | `/media/tv` | Shows, seasons, and episodes |
| Music | `/media/music` | Artists, albums, and tracks |
| Folders | `/media/home-videos` | Original folder structure |

Use **Real-Time Monitoring** to pick up folder changes and **Scheduled Safety
Scan** to catch changes a network share may miss. Artwork and NFO metadata can
be written beside the media on writable mounts. For optional TMDB matching,
enter your API key in Local Media.

## Tube TV

Create shared live-style channels from your library under **Configuration →
Tube TV**. Enable automatic channels or make custom channels from selected
media. Each channel can have a schedule, commercial and bumper groups, and a
logo. See the current lineup in **TV Guide**.

## Upscaling

Use **Configuration → Upscaling** to choose **Standard (Spline36)**, **Auto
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

**Configuration → HDR Enhancement** offers Conservative, Balanced, and Vivid
strengths. It gives SDR video an HDR10 presentation during transcoding on a
compatible player and can run alongside upscaling. Native HDR, direct play,
and Tube TV keep their existing playback behavior. Use **Auto Detect** to
check support before enabling it.

## Background processing

Choose **Configuration** on the Server or **Jobs** on the Processor. Each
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

### Breaks & Credits and Seek Previews

**Breaks & Credits** finds likely commercial transitions and ending credits.
**Seek Previews** adds thumbnails while scrubbing through a video. The jobs
automatically pick up new and changed media when enabled. They reuse valid
sidecars and save them beside the video as `.tater-markers.json` and
`.tater-preview.bif`. Creating a sidecar in a read-only folder reports a
write-access error.

### Library Cleanup

Both dashboards list files flagged by their processing jobs. Review the
diagnostic evidence, then dismiss a finding, quarantine the file, or confirm
permanent deletion.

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
