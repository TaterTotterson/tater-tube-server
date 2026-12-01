# Tater Tube Server

<p align="center">
  <img src="./frontend/public/tater-tube-logo-leaning-transparent.png" alt="Tater Tube" width="520" />
</p>

<p align="center">
  <a href="https://tatertube.tv">
    <img alt="Visit Tater Tube" src="https://img.shields.io/badge/Tater%20Tube-Visit%20Website-F28C28?style=for-the-badge&logo=googlechrome&logoColor=white" />
  </a>
  <a href="https://github.com/TaterTotterson/Tater-Tube-Player">
    <img alt="Tater Tube Player" src="https://img.shields.io/badge/Tater%20Tube-Player-2D333B?style=for-the-badge&logo=github&logoColor=white" />
  </a>
</p>

Tater Tube Server is the self-hosted backend for Tater Tube players. It brings
your local libraries and configured streaming sources together, serves paired
players, builds Tube TV channels, and provides automatic video transcoding for
playback compatibility.

## Features

- Local movies, series, music, and folder-based libraries.
- Newznab-powered discovery using your configured NNTP providers.
- Shared Tube TV channels with schedules, commercials, bumpers, and logos.
- Player pairing, playback activity, and watch-progress tracking.
- Direct play plus software, NVIDIA, AMD, Intel, and Apple transcoding options.
- Optional HEVC/AV1 library optimization with safe replacement and track cleanup.
- Browser-based setup, stream monitoring, queues, logs, and updates.

## Quick Start

Choose the installation that matches the server computer.

### macOS App

On an Apple Silicon Mac running macOS 14 or newer, download the latest
`Tater-Tube-Server-vX.Y.Z.dmg` from
[GitHub Releases](https://github.com/TaterTotterson/tater-tube-server/releases),
drag **Tater Tube Server** to Applications, and open it. The server starts from
its own menu bar icon and opens the dashboard automatically the first time.

The app includes FFmpeg with Apple VideoToolbox support. Use the menu bar icon
to open the dashboard, restart the server, view logs, open its data folder,
enable **Start at Login**, or check for updates. Configuration, libraries,
metadata, logs, and playback data remain in:

```text
~/Library/Application Support/Tater Tube Server
```

### Docker or Unraid

Docker Compose is the recommended installation for Linux servers and NAS
systems:

```yaml
services:
  tater-tube-server:
    image: ghcr.io/tatertotterson/tater-tube-server:latest
    container_name: tater-tube-server
    ports:
      - "8080:8080"
    volumes:
      - /path/to/tater-tube-server/config:/config
      # Add any local libraries you want Tater Tube to serve:
      - /path/to/movies:/media/movies:ro
      - /path/to/tv:/media/tv:ro
      # Use :rw instead of :ro if you want Library Optimization.
    restart: unless-stopped
```

Before starting the container, add the appropriate GPU access from
[Hardware Transcoding](#hardware-transcoding). This is strongly recommended for
Tube TV and for players that cannot direct-play a source format or resolution.

```bash
docker compose up -d
```

After the macOS app or container is running:

1. Open `http://SERVER-IP:8080`.
2. Open `Configuration -> Hardware Transcoding`, run **Auto Detect**, confirm the
   encoder says **Ready**, and select **Save**.
3. For a local library, open `Configuration -> Local Media`, select the library
   type, add its container path (such as `/media/movies`), select **Save Local
   Media**, and then select **Scan Libraries**.
4. Optionally configure an NNTP provider and Newznab service to add the Stream
   discovery catalog. These are not required for local-library playback.
5. Open `Configuration -> Tater Tube Players` and create a pairing code.
6. Enter the server address and pairing code in the Tater Tube Player.

The Docker `/config` volume, or the macOS Application Support folder, stores the
configuration, database, logs, metadata, pairing information, and segment
cache. Login is disabled by default; enable authentication before exposing the
dashboard outside your trusted network.

## Standalone Processor

Run Tater Tube Processor on a second machine to handle **Library Optimization**,
**Breaks & Credits**, and **Seek Previews**. It uses the same image as the Server
and can run on its own or report its progress to a paired Server.

```bash
docker run -d --name tater-tube-processor --restart unless-stopped \
  -e TATER_TUBE_MODE=processor \
  -p 8090:8080 \
  -v /path/to/processor-config:/config \
  -v /path/to/shared-media:/media \
  ghcr.io/tatertotterson/tater-tube-server:latest
```

1. Open `http://PROCESSOR-IP:8090`. Keep the Processor's `/config` volume
   separate from the Server's.
2. In **Libraries**, add the mounted media folders and choose which jobs
   each library should run. Give the Processor write access for optimization
   and sidecars. Scheduled safety scans catch changes missed by network shares.
3. In **Jobs**, enable the tasks you want. For unattended conversion, enable
   **Automatic optimization** and select Library Optimization on the libraries
   you want it to process.
4. To link the dashboards, add a node in **Server → Configuration → Processing Nodes**.
   Paste its token and the Server dashboard URL into **Processor → Settings →
   Server link**. The node reports job status and can use the Server's playback
   activity to pause processing.

When offloading a library, disable the corresponding generation jobs on the
playback Server so only one instance processes that library. Both machines
mount the same files. The Server reads the markers and portable seek preview
archives that the Processor writes alongside the media.

Each instance has a **Library Cleanup** page for files flagged by its jobs.
Review the diagnostic evidence before dismissing, quarantining, or deleting a
file. For replacement searches, configure Radarr or Sonarr in **Media Managers**
and use matching library paths. The file goes to quarantine before the manager
rescans and searches for the matched title or episodes.

For a native command-line install, run
`tater-tube-server processor --config=/path/to/processor/config.yaml`. A new
native Processor listens on port 8090. Both modes accept a `PORT` override.

## Hardware Transcoding

Configure hardware transcoding during the initial installation. Direct-play
titles do not use it, but Tube TV and incompatible media need a working
transcoder. Without GPU acceleration, the server falls back to CPU encoding,
which may not keep up with higher resolutions.

| Hardware | Mode | Container access |
| --- | --- | --- |
| NVIDIA | NVENC | GPU access plus NVIDIA video capabilities |
| AMD on Linux | VAAPI | Map `/dev/dri` |
| Intel on Linux | Quick Sync or VAAPI | Map `/dev/dri` |
| Apple native | VideoToolbox | No Docker device mapping |

After changing container settings, recreate the container. Open
`Configuration -> Hardware Transcoding`, select **Auto Detect**, confirm the
encoder says **Ready**, and select **Save**. Auto Detect uses a lightweight
capability check; playback validates the actual requested resolution before it
uses the encoder. New installations default to **Auto**; existing installations
keep their saved selection.

### NVIDIA / NVENC

Install the NVIDIA driver and Container Toolkit, or the NVIDIA Driver plugin on
Unraid. Docker Compose needs:

```yaml
services:
  tater-tube-server:
    gpus: all
    environment:
      NVIDIA_DRIVER_CAPABILITIES: all
```

On Unraid, add:

- **Extra Parameters:** `--gpus all`
- **Variable:** `NVIDIA_DRIVER_CAPABILITIES=all`

Confirm the GPU is visible with:

```bash
docker exec tater-tube-server nvidia-smi
```

If the probe reports an allocation failure, check `nvidia-smi` for other
processes consuming GPU memory. Auto Detect itself does not run a 4K workload.
For AI upscaling in headless NVIDIA containers, the image automatically uses
NVIDIA's EGL Vulkan ICD when the runtime-provided GLX ICD is not suitable.

### AMD / VAAPI

AMD GPUs use VAAPI on Linux. Add the device mapping below, then run Auto Detect
and select **VAAPI**. The GPU must include a hardware video encoder.

```yaml
devices:
  - /dev/dri:/dev/dri
```

On Unraid, add a **Device** with `/dev/dri` as both the host and container path.
Leave **Hardware Device** blank unless you need a particular render node, such
as `/dev/dri/renderD129`. At startup, the image adds its service user to the
numeric groups assigned to the mapped DRM devices.

### Intel / Quick Sync

Intel integrated graphics uses the same `/dev/dri` mapping. Auto Detect may
recommend **Intel Quick Sync** or **VAAPI**, depending on the GPU and driver.

### If It Still Shows Software

- Confirm the expected encoder says **Ready**, then select **Save**.
- NVIDIA needs `NVIDIA_DRIVER_CAPABILITIES=all`, not only `--gpus all`.
- AMD and Intel need a visible `/dev/dri/renderD*` device.
- Direct play does not use the GPU; test with a stream that requires transcoding.
- Check the server logs for the encoder-probe failure reason.

The x86_64 image includes NVENC, VAAPI, zscale, libplacebo, and the bundled
Intel/AMD VAAPI and Vulkan drivers used by the supported processing modes.

## Upscaling

Open `Configuration -> Upscaling` to choose how the server enlarges video for
Tater Tube TV players. Upscaling only runs when the connected TV resolution is
higher than the media resolution; other playback is left unchanged.

Use **Auto Detect** in this section to run lightweight checks against the
server's real FFmpeg, Standard scaler, Vulkan path, and bundled AI shaders. It
shows compatibility for every model and selects a safe recommendation in the
form; choose **Save Changes** to apply it.

- **Auto AI** uses the selected AI model when the server passes its
  compatibility check and automatically steps down through lighter models.
- **AI Upscaling** prioritizes the selected experimental neural model with the
  same safe fallback behavior.
- **Standard** uses Spline36 and remains the default for broad compatibility.
- **Off** sends the original resolution and leaves enlargement to the player or
  display.

AI model choices:

- **FSRCNNX Fast** is the default 8-feature model for responsive general video.
- **FSRCNNX Quality** uses the larger 16-feature model for finer general-video
  detail.
- **Anime4K Balanced** uses the lightweight CNN M model for responsive anime
  and animated-video playback.
- **Anime4K Quality** uses the larger CNN L model for higher-quality animation
  on faster GPUs.
- **ArtCNN Balanced** uses C4F16 for animation, line art, and CG.
- **ArtCNN Restore** uses C4F16 DS to denoise compression artifacts and sharpen
  animated lines without moving to the heavier C4F32 tier.
- **ArtCNN Quality** uses the heavier C4F32 animation model on faster GPUs.

AI gives compatible SDR media one native 2× pass. When a smaller source needs
more enlargement to reach a target up to 4K, Tater Tube keeps that AI result and
uses Standard Spline scaling for the remaining distance. For example, 720p is
enhanced to 1440p by the AI model before being finished at 4K. It needs an
FFmpeg build with libplacebo plus a working Vulkan device. Docker images include
the pinned AI shaders; the macOS app also includes MoltenVK so Apple Silicon can
run the same models through Metal. If a selected model cannot initialize, Tater
Tube tries its compatible AI fallback chain before continuing with Standard
upscaling.

On compatible FFmpeg builds, Tater Tube keeps libplacebo's compiled shaders in
a persistent cache and **Auto Detect** warms that same cache while it checks the
models. This makes later playback starts faster, although the first use of a
model, resolution, or updated graphics driver may still take longer. Docker
stores the cache under `/config/cache/libplacebo`; the macOS app stores it in
Application Support. Old cache entries are cleaned automatically.

## HDR Enhancement

Open `Configuration -> HDR Enhancement` to optionally give SDR video an HDR10
presentation on compatible Tater Tube TV players. The feature is off by default
and offers **Conservative**, **Balanced**, and **Vivid** strengths. Use **Auto
Detect** to verify the configured FFmpeg and libplacebo path before enabling it.

HDR Enhancement only runs when an explicitly identified SDR source is being
transcoded for a player that reports HDR10 support. Native HDR media, SDR-only
displays, direct play, and Tube TV channels are left unchanged. It can run
alongside Standard or AI upscaling, uses HEVC Main 10 with BT.2020/PQ output,
and safely returns to ordinary SDR transcoding if the enhancement path is not
available. The Activity and Dashboard views identify enhanced streams and the
selected strength while they are playing.

## Library Optimization

Open `Configuration -> Library Optimization` to safely reduce the space used
by local movies and series. The capability panel checks the server's actual
FFmpeg, HEVC and AV1 encoders, audio support, and library write access before
you enable the feature. Library Optimization is off by default.

- **HEVC** is the recommended target for broad compatibility and responsive
  encoding. **AV1** can save more space when the server and players support it.
- Existing video that already meets the selected codec policy is copied without
  re-encoding while the chosen audio and subtitle policy is applied. Selecting
  AV1 automatically converts HEVC sources to AV1; AV1 is never converted back
  to HEVC.
- **Best English main track** favors the highest-quality English audio while
  excluding commentary and descriptive tracks. Audio may be copied at original
  quality or converted to E-AC-3/AAC.
- Subtitle choices include forced English only, all English, all subtitles, or
  removal.
- HDR is always retained as 10-bit output with its source color signaling.
  Dolby Vision sources are protected and skipped by default. Turning that
  protection off permits optimization without degrading efficient media:
  existing Dolby Vision video is preserved when its codec already meets the
  selected policy, including track-cleanup-only jobs. Only a file that already
  requires a video codec conversion uses FFmpeg libplacebo to apply its Dolby
  Vision RPU and create verified BT.2020/PQ HDR10 in the selected HEVC or AV1
  target. That conversion requires a working libplacebo/Vulkan path.
- Jobs can wait while playback is active and remember completed files across
  server and container updates. Starting Library Optimization also lets active
  Breaks & Credits files finish, then holds that background queue until the
  optimizer is done so both jobs do not compete for FFmpeg, the GPU, or storage.

Use **Analyze** to preview the eligible file count and size before starting.
Each output must pass video, audio, duration, size, and minimum-savings checks
before it replaces the source. Temporary output and hidden quarantine copies
are stored beside the original media, while `/config` stores only compact job
history. The library volume therefore needs enough free space for one output
plus any originals retained during the configured safety window.
Space reported as saved is fully reclaimed when that safety window expires;
set it to `0` only when you do not want a recovery copy after validation.
The Activity page keeps current-run counts separate from an all-time total of
successfully optimized files and space saved. The all-time total is stored with
optimizer history under `/config` and persists across runs, restarts, container
recreation, and server updates.

Docker and Unraid library mappings must be writable for optimization:

```yaml
volumes:
  - /mnt/user/media/movies:/media/movies:rw
  - /mnt/user/media/tv:/media/tv:rw
```

No additional data-directory mapping is required.

## Unraid

| Setting | Value |
| --- | --- |
| Repository | `ghcr.io/tatertotterson/tater-tube-server:latest` |
| Web UI port | `8080` |
| Config path | Your appdata folder mapped to `/config` |
| Local libraries | Host media folders mapped beneath `/media` |

Template icon:

```text
https://raw.githubusercontent.com/TaterTotterson/tater-tube-server/main/frontend/public/unraid-icon.png
```

GPU-specific Unraid settings are listed in
[Hardware Transcoding](#hardware-transcoding).

## Local Media

Add media folders to the Compose `volumes` list or as Unraid path mappings:

```yaml
volumes:
  - /mnt/user/media/movies:/media/movies:ro
  - /mnt/user/media/tv:/media/tv:ro
  - /mnt/user/media/music:/media/music:ro
  - /mnt/user/media/home-videos:/media/home-videos:ro
```

Use the **container path** in the server dashboard:

| Library type | Example path | Player layout |
| --- | --- | --- |
| Movies | `/media/movies` | Movie titles |
| TV Shows | `/media/tv` | Show, season, and episode |
| Music | `/media/music` | Artist, album, and track |
| Folders | `/media/home-videos` | Original folder structure |

Finish the library setup in the dashboard:

1. Open `Configuration -> Local Media`.
2. Choose **Movies**, **TV Shows**, **Music**, or **Folders**, then select
   **Add Library** for that type.
3. Select **Add Folder** and choose its mapped container path.
4. Select **Save Local Media**, then **Scan Libraries**.

The scanned library will appear on every paired Tater Tube Player.

Read-only (`:ro`) mounts support ordinary library scanning and playback. Use a
writable mount if you want the server to save artwork, NFO metadata, or detected
break and ending-credit markers beside the media, or to use Library
Optimization. Optional TMDB matching uses the API key you provide.

Configure marker detection under `Configuration -> Breaks & Credits` in the
**Processing** group. When automatic scanning is enabled, the initial pass fills
in missing markers and normal library monitoring queues only new or changed
videos afterward. The page shows completed and queued videos, created and reused
sidecars, failures, commercial transitions, and credits markers. **Scan missing
now** is available for an on-demand check.

Marker analysis checks the end of the video for credits and uses silence to
narrow down where it looks for commercial breaks. Video passes use the configured
hardware decoder when available, with software fallback. Audio analysis runs
on the CPU. While no player is active, two videos can be analyzed at once. If
FFmpeg cannot decode a file, the scanner records it and moves on. Like Library
Optimization, files already in progress finish before the queue pauses during
playback.
This behavior is enabled by default and can be toggled independently for both
Breaks & Credits and Library Optimization. A paused queue resumes automatically
after playback stops.

Tater Tube saves a portable `.tater-markers.json` sidecar beside each video and
reuses valid sidecars after server updates or when media moves with its sidecar.
Before analyzing a video, the server verifies that its folder can accept the
sidecar. If the folder is read-only, that video is skipped with a **no write
access** error; marker data never falls back to `/config`.

## Tube TV

Tube TV turns server libraries into shared live-style channels. Paired players
receive the same schedule, channel numbers, commercial breaks, bumpers, and
optional logos. Configure it under `Configuration -> Tube TV`, then view the
result on the **TV Guide** page.

## Updating

```bash
docker compose pull
docker compose up -d
```

On Unraid, check for and apply the container update. Pulling an image and only
restarting the old container does not install the new image. Your data remains
in `/config` when the container is recreated.

## Development

The current toolchain uses Go 1.26 and Node.js 24.

```bash
make build-frontend
go run ./cmd/tater-tube-server serve --config ./config.yaml
```

Run the frontend development server with `cd frontend && npm ci && npm run dev`.

## Credits and License

Tater Tube Server is based on
[javi11/altmount](https://github.com/javi11/altmount), and Tube TV logo browsing
uses [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos).

The server is licensed under the [GNU AGPL v3](LICENSE). Portions derived from
AltMount retain the upstream MIT notice in [NOTICE](NOTICE).

## Trademarks

The Tater name and logo are governed by the [Tater Trademark Policy](TRADEMARKS.md).
