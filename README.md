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

Tater Tube Server brings your movies, shows, music and games to your paired
players. Set up your libraries from a browser and see what your devices are
playing. Run the server on a Mac, with Docker, or on Unraid.

## What you can do

- **Stream your library.** Browse movies, shows and music, or make shared
  live-style channels with **Tube TV**.
- **Share your games.** Scan ROMs, add cover art and play on paired Retro
  devices. **TaterPak** compresses games and lets you manage and restore
  backups. **ROM Share** lets you copy playable files from packed games over SMB.
- **See what's playing.** The dashboard shows live media and Game Center
  sessions from updated Retro players, with artwork and elapsed game time.
- **Prepare your media.** Set up hardware video conversion, upscaling,
  commercial and credits detection, seek thumbnails and library optimization.
- **Add optional sources.** Share YouTube playlists with Retro players or
  connect your Usenet providers and indexers for Discovery.

## Quick Start

### macOS

On Apple Silicon with macOS 14 or later, download the DMG from
[Releases](https://github.com/TaterTotterson/tater-tube-server/releases/latest).
Drag **Tater Tube Server** to Applications and open it. The dashboard opens
on first launch. Use the menu bar icon to reopen it or check for updates.
[macOS app guide](macos/TaterTubeServer/README.md)

### Docker Compose

Save this as `compose.yml` and replace the example media paths with your own.
Keep the `/config` volume when updating to preserve settings and data.

```yaml
services:
  tater-tube-server:
    image: ghcr.io/tatertotterson/tater-tube-server:latest
    ports:
      - "8080:8080"
    volumes:
      - ./config:/config
      - /path/to/movies:/media/movies:ro
      - /path/to/tv:/media/tv:ro
    restart: unless-stopped
```

Run `docker compose up -d` and open `http://SERVER-IP:8080`. On the same machine,
use `http://localhost:8080`. The example gives the server read-only access to
your media. See the [Docker guide](docker/README.md) for more options.

### Unraid

Use the same image from your Unraid Docker tab. The [Unraid setup guide](docker/README.md#unraid)
shows the template fields, media mounts and web port.

### Add a library and pair a player

1. For movies, TV or music, open **Media libraries**, turn on **Share media
   with players**, add a folder and scan it. On Docker, choose the path
   inside the container, such as `/media/movies`.
2. For games, open **Game library → ROM & BIOS folders**, choose your ROM
   folder and select **Save and scan**. See the [Game Library guide](docs/GAME-LIBRARY.md)
   for system matching, covers and console setup.
3. In **Players → Pair player**, create a code. Enter the Server URL and code
   in [Tater Tube Player](https://github.com/TaterTotterson/Tater-Tube-Player)
   or [Tater Tube Retro](https://github.com/TaterTotterson/Tater-Tube-Retro).

If your player needs video conversion, run **Auto Detect** under
**Settings → Video conversion**. Use **Settings → Dashboard access** to
[require a login](docs/SERVER-GUIDE.md#dashboard-access).

<a name="super-famicom-msu-1"></a>

## Guides

| Guide | What it covers |
| --- | --- |
| [Server guide](docs/SERVER-GUIDE.md) | Media, Tube TV, YouTube, Discovery, video conversion and background jobs |
| [Game Library and console setup](docs/GAME-LIBRARY.md) | ROM and BIOS folders, cover art, saves and console-specific setup |
| [TaterPak and ROM Share](TATERPAK.md) | Compression, backups, restoring games and copying playable files over SMB |
| [Docker and Unraid](docker/README.md) | Container setup, GPU access and [SMB port 445](docker/README.md#smb-networking-and-port-445) |
| [Standalone Processor](docs/SERVER-GUIDE.md#standalone-processor) | Run media processing jobs on another machine with the same Docker image |
| [Development](docs/SERVER-GUIDE.md#development) | Build and run the server from source |

## Updating

- **Docker Compose** — Run `docker compose pull`, then `docker compose up -d`.
- **Unraid** — Check for container updates and choose **Apply Update**.
- **macOS** — Choose **Check for Updates** from the menu bar icon.

Keep your existing `/config` mount when recreating a container. Processor
containers also keep `TATER_TUBE_MODE=processor`.

## Credits and License

Tater Tube Server is based on [javi11/altmount](https://github.com/javi11/altmount).
Tube TV logo browsing uses [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos).

The Server is licensed under the [GNU AGPL v3](LICENSE). Portions derived from
AltMount retain the upstream MIT notice in [NOTICE](NOTICE).

## Trademarks

Use of the Tater name and logo is covered by the [Tater Trademark Policy](TRADEMARKS.md).
