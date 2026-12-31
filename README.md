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

Tater Tube Server brings your own movies, shows, music, and games to paired
Tater Tube players. Install it on macOS, Docker, or Unraid, then manage your
libraries and devices from a browser.

With the server you can:

- Watch your library, make **Tube TV** channels, and share YouTube playlists.
- Watch an HDHomeRun through **Over The Air** on supported Retro players.
- Scan games for **Game Center**, find cover art, and use **TaterPak** to pack
  supported games.
- See recent videos and games played on supported players, and prepare video
  for their screens.
- Prepare movies and episodes for Retro's **Sync Offline** feature. The player
  downloads the converted files and can play them when the server is unavailable.
- Connect Tater Core for personalized **Tater's Picks** and voice narration.

## Quick Start

### macOS

On an Apple Silicon Mac with macOS 14 or later, [download the latest DMG](https://github.com/TaterTotterson/tater-tube-server/releases/latest).
Drag **Tater Tube Server** into Applications and open it. The dashboard opens
on first launch; use the menu bar icon to reopen it or check for updates.
[macOS app guide](macos/TaterTubeServer/README.md)

### Docker Compose

Save this as `compose.yml` and replace the example media paths with your own:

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

Run `docker compose up -d`, then open `http://SERVER-IP:8080` from a device
on your network. Keep the `/config` mount when updating; it holds settings
and paired devices. Read-only media mounts work for streaming. Use `:rw` on
folders where you want the server to save artwork or change game files.
[Docker and Unraid guide](docker/README.md)

### Unraid

Add the same image from Unraid's **Docker** tab. **Bridge** networking is a
good starting point for the dashboard and paired players.
[Unraid setup guide](docker/README.md#unraid)

### Add a library and pair a player

1. **Add media.** Open **Media libraries**, turn on **Share media with players**,
   add a folder, and scan it. In Docker, choose the path *inside* the container,
   such as `/media/movies`.
2. **Add games if you have them.** Open **Game library → ROM & BIOS folders**,
   choose your ROM folder, then select **Save and scan**.
   [Game Library guide](docs/GAME-LIBRARY.md)
3. **Pair a player.** In **Players → Pair player**, create a code. Enter the
   server's LAN address (for Docker, `http://SERVER-IP:8080`) and that code in
   [Tater Tube Player](https://github.com/TaterTotterson/Tater-Tube-Player) ·
   [Tater Tube Retro](https://github.com/TaterTotterson/Tater-Tube-Retro)

For Tater's Picks, connect Tater Core on the server's **Tater** page. Retro
shows Picks while Tater Core is linked. If a player needs video conversion,
run **Auto Detect** under **Settings → Video conversion**. To require a
dashboard login, open **Settings → Dashboard access**.

Retro's **Settings → Sync Offline** also works with local movie and TV
libraries shared with players. Prepared videos are cached in the server's data
folder while the player downloads them. Keep free space in your `/config`
volume for this cache and on the player for its offline copies.

## Guides

| Guide | What it covers |
| --- | --- |
| [Server guide](docs/SERVER-GUIDE.md) | Media, Tube TV, Over The Air, video conversion, and background jobs |
| [Game Library and console setup](docs/GAME-LIBRARY.md) | ROMs, cover art, saves, game play history, and console installs |
| [Tater's Picks on Retro](docs/GAME-LIBRARY.md#taters-picks-on-retro) | Link Tater Core and understand Watch and Play recommendations |
| [TaterPak and ROM Share](TATERPAK.md) | Packing, backups, restoring games, and SMB sharing |
| [Docker and Unraid](docker/README.md) | Container setup, GPU and SMB access, and network troubleshooting |
| [Standalone Processor](docs/SERVER-GUIDE.md#standalone-processor) | Run media jobs on another machine |
| [Development](docs/SERVER-GUIDE.md#development) | Build and run the server from source |

## Updating

- **Docker Compose** — Run `docker compose pull`, then `docker compose up -d`.
- **Unraid** — Check for container updates and choose **Apply Update**.
- **macOS** — Choose **Check for Updates** from the menu bar icon.

Keep your `/config` volume and the same paths inside the container when you
update. Processor containers also keep `TATER_TUBE_MODE=processor`.

## Credits and license

Tater Tube Server is based on [javi11/altmount](https://github.com/javi11/altmount).
Tube TV logo browsing uses [tv-logo/tv-logos](https://github.com/tv-logo/tv-logos).

The server is licensed under the [GNU AGPL v3](LICENSE). Portions derived from
AltMount retain the upstream MIT notice in [NOTICE](NOTICE).

Use of the Tater name and logo is covered by the [Tater Trademark Policy](TRADEMARKS.md).
