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

Tater Tube Server streams your movies, TV shows, music, and games to paired
players. Run it on a Mac, in Docker, or on Unraid. Add your folders from the
browser dashboard and see what each device is playing.

## What you can do

- Browse your library, build **Tube TV** channels, and share YouTube playlists.
- Share an HDHomeRun with paired Retro players through **Over The Air**.
  Viewers watching the same channel share one tuner.
  [Set up Over The Air](docs/SERVER-GUIDE.md#over-the-air)
- Play games in **Game Center**, save covers with your ROMs, and compress games
  with **TaterPak**. Install original Xbox and Xbox 360 games over your home
  network with Tater Tube Retro.
- See what's playing on each device. Prepare media with video conversion,
  breaks and credits detection, seek thumbnails, and library optimization.
- Connect Usenet providers and indexers to browse **Discovery**.

## Quick Start

### macOS

On Apple Silicon with macOS 14 or later, download the latest DMG. Drag
**Tater Tube Server** into Applications and open it. The dashboard opens on
first launch. Use the menu bar icon to reopen it or check for updates.
[Download the DMG](https://github.com/TaterTotterson/tater-tube-server/releases/latest) ·
[macOS app guide](macos/TaterTubeServer/README.md)

### Docker Compose

Save as `compose.yml` and replace the example paths with your folders.
Keep the `/config` mount to preserve your settings and paired devices.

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
      # - /path/to/music:/media/music:ro
      # - /path/to/roms:/media/roms:ro
    restart: unless-stopped
```

Run `docker compose up -d`. Open `http://SERVER-IP:8080` from another
device or `http://localhost:8080` on the Docker machine. The example mounts
allow streaming and downloads with read-only access.

### Unraid

Use the same image from the **Docker** tab. Start with **Bridge** for web
playback and paired players. [Unraid setup guide](docker/README.md#unraid)

### SMB game shares in Docker

**ROM Share** and **MiSTer** use SMB2 or newer. For shares that use the scanned
Game Library, give the container FUSE access so TaterMount can serve the files.

- **Unraid or `docker run`** — Add `--device=/dev/fuse --cap-add=SYS_ADMIN`.
  In Unraid, put it in **Docker → Edit container → Advanced View → Extra Parameters**.
- **Docker Compose** — Add both settings under the `tater-tube-server` service
  and run `docker compose up -d` to recreate the container.

  ```yaml
  devices:
    - /dev/fuse:/dev/fuse
  cap_add:
    - SYS_ADMIN
  ```

These permissions enable TaterMount automatically. Make TCP **445** reachable
on your LAN and turn on **ROM Share** or **MiSTer** under **Game library**.
[SMB setup and port 445](docker/README.md#smb-networking-and-port-445)

### Sonarr or Radarr says “no route to host”

If Tater Tube is on Unraid **Custom: br0** and Sonarr or Radarr uses the
Unraid host's IP, check **Settings → Docker → Host access to custom
networks**. Turn it on for a wired Unraid host and retry the connections.
[Troubleshoot Sonarr and Radarr on Unraid](docker/README.md#sonarr-or-radarr-cant-reach-the-host)

### Add a library and pair a player

1. **Add media.** Open **Media libraries**, turn on **Share media with players**,
   add a folder, and scan it. For Docker, use the path inside the container, such
   as `/media/movies`.
2. **Add games.** Open **Game library → ROM & BIOS folders**, choose your ROM
   folder, and select **Save and scan**. [Game Library guide](docs/GAME-LIBRARY.md)
3. **Pair a player.** Create a code in **Players → Pair player**. Enter the
   server’s LAN URL and the code on your device.
   [Tater Tube Player](https://github.com/TaterTotterson/Tater-Tube-Player) ·
   [Tater Tube Retro](https://github.com/TaterTotterson/Tater-Tube-Retro)

If your player needs video conversion, run **Auto Detect** under
**Settings → Video conversion**. Use **Settings → Dashboard access** to
[require a login](docs/SERVER-GUIDE.md#dashboard-access).

### Install Xbox games

Add and scan your game folders, then pair the updated Tater Tube Retro app
on your console. Both consoles download games from the server over HTTP.

- **Original Xbox** uses **Game Center → Xbox Games** to install compatible
  ISO, XISO, CSO and CCI disc images, including split CCIs and images stored in
  TPAKs. Retro shows install progress, resumes interrupted downloads, and
  launches from the hard drive. [Xbox Download & Play](docs/GAME-LIBRARY.md#xbox-download--play)
- **Xbox 360** uses **Game Center** to install complete Games on Demand and
  Xbox Live Arcade packages to the internal drive or a USB drive. Installed
  Indie games appear separately. [Xbox 360 Downloads](docs/GAME-LIBRARY.md#xbox-360-downloads)

Use **Game library → Switch** to set up Switch downloads through Tater Foil.
[Switch setup](docs/GAME-LIBRARY.md#switch)

<a name="super-famicom-msu-1"></a>

## Guides

| Guide | What it covers |
| --- | --- |
| [Server guide](docs/SERVER-GUIDE.md) | Media, Tube TV, YouTube, Discovery, video conversion and background jobs |
| [Game Library and console setup](docs/GAME-LIBRARY.md) | ROM and BIOS folders, cover art, saves and console-specific setup |
| [TaterPak and ROM Share](TATERPAK.md) | Compression, backups, restoring games and copying playable files over SMB |
| [Docker and Unraid](docker/README.md) | Container setup, TaterMount, GPU access, and network troubleshooting |
| [Standalone Processor](docs/SERVER-GUIDE.md#standalone-processor) | Run media processing jobs on another machine with the same Docker image |
| [Development](docs/SERVER-GUIDE.md#development) | Build and run the server from source |

## Updating

- **Docker Compose** — Run `docker compose pull`, then `docker compose up -d`.
- **Unraid** — Check for container updates and choose **Apply Update**.
- **macOS** — Choose **Check for Updates** from the menu bar icon.

Keep your `/config` volume and the same paths inside the container when you
update. Processor containers also keep `TATER_TUBE_MODE=processor`.

Server 3.1.0 retires the dedicated Xbox NetISO and Xbox 360 ConnectX shares.
If you used Docker mounts at `/xbox` or `/xbox360/games`, make the backing
folders available in your Game Library before removing those mount mappings.
Save and scan, then pair the updated Retro app with the server.

## Credits and License

Tater Tube Server is based on [javi11/altmount](https://github.com/javi11/altmount).
Tube TV logo browsing uses [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos).

The Server is licensed under the [GNU AGPL v3](LICENSE). Portions derived from
AltMount retain the upstream MIT notice in [NOTICE](NOTICE).

## Trademarks

Use of the Tater name and logo is covered by the [Tater Trademark Policy](TRADEMARKS.md).
