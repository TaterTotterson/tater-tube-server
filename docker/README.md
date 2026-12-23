# Tater Tube Server Docker Image

Use this guide to run Tater Tube Server with Docker or Unraid. See the
[quick start](../README.md#quick-start) for first-run setup and the
[Server guide](../docs/SERVER-GUIDE.md) for media and playback settings.

For ROM Share or console sharing, start with [SMB networking and port 445](#smb-networking-and-port-445).

## Image Files

- `Dockerfile` builds the frontend and backend from source.
- `Dockerfile.ci` uses frontend assets produced by the release workflow.
- `root/` contains the s6-overlay service definition.

## Basic Run

```bash
docker run -d \
  --name tater-tube-server \
  -p 8080:8080 \
  -v /path/to/config:/config \
  --restart unless-stopped \
  ghcr.io/tatertotterson/tater-tube-server:latest
```

Open `http://SERVER-IP:8080`. The `/config` volume stores configuration, the
database, logs, metadata, pairing information, imports, and the segment cache.

To update the server and dashboard, recreate the container with the new
image, the same `/config` volume, and the same ROM and BIOS mount paths.
The saved game catalog, settings and TaterPak history stay in the server
data directory under `/config` by default. The first successful scan on a
build with catalog caching creates the saved copy.

## Unraid

Create a container with the settings below. For hardware video conversion,
add the [GPU settings](#gpu-access) for your machine before starting it.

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

For SMB game sharing, see [SMB networking and port 445](#smb-networking-and-port-445).

## Switch

Use **Game library → Switch** to set up [Tater Foil](../docs/GAME-LIBRARY.md#switch).
The catalog uses the Server web port and the scanned ROM library. A single
read-only ROM mount is sufficient. Keep the service on a trusted LAN.

The image includes NSZ for Switch packing. Upload your own `prod.keys` file in
**Settings → Background jobs → TaterPak → Systems → Switch**. The file lives at
`/config/game-library/taterpak/.switch/prod.keys` and survives container
replacements that reuse the `/config` volume. For an environment-based setup,
mount a keys file read-only and set `TATERPAK_SWITCH_KEYS` to its absolute path
inside the container. [Switch packing and backups](../TATERPAK.md#nintendo-switch)

## MiSTer, Xbox and Xbox 360 sharing

Use the Server container to serve a read-only games folder. Each console
has its own switch and login under **Game library**.

- [MiSTer](../docs/GAME-LIBRARY.md#mister-fpga) uses `/mister/games`. Map the folder
  that contains your core directories and download the MiSTer setup file.
- [Xbox NetISO](../docs/GAME-LIBRARY.md#xbox-netiso) uses `/xbox` for disc images.
- [Xbox 360 ConnectX](../docs/GAME-LIBRARY.md#xbox-360-aurora-connectx) uses
  `/xbox360/games` for native packages and extracted games. Only the
  configured console IP can negotiate SMB1. Use a private LAN with a
  reserved console IP and preserve client source addresses.

Mount only the games intended for each console. Keep backup directories
outside all shares. The controller checks the raw mount roots at setup
and when a client connects. If `.TaterPak-Backups` is present there, map
the system's games subfolder instead of the whole ROM library.

The image includes the [TaterPak worker](../TATERPAK.md) for server-side
compression and delivery. HTTP clients need no mount privileges. For virtual
MiSTer and original Xbox shares, see the opt-in FUSE configuration in
[docker-compose.yml](../docker-compose.yml). The server keeps the normal
read-only Samba configuration when TaterMount is off.

Use **Game Library → ROM Share** to share the full ROM library with Finder
or File Explorer. Mount the library at `/media/roms`, enable TaterMount and
publish TCP port 445 on your LAN. A writable ROM mount allows uploads directly
into system folders. [ROM Share guide](../TATERPAK.md#rom-share)

The scanned ROM library can stay read-only for playback and downloads.
For in-place packing, give the server write access to that library. On SMB
shares without hard links, allow temporary space for a verified copy of
the game being processed. Select one system or all systems
under **Settings → Background jobs → TaterPak** and confirm to start packing.
[Managed packing](../TATERPAK.md#manage-games-in-place) keeps originals in a
hidden backup folder unless you choose deletion.

## SMB networking and port 445

ROM Share, MiSTer, Xbox NetISO and Xbox 360 ConnectX use TCP 445. If that
port is free on the Docker host's LAN address, publish it with the Compose
mapping below. Replace the example IP with your host's LAN IP. Keep SMB
accessible only on your private LAN.

```yaml
ports:
  - "192.168.1.10:445:445/tcp"
```

### Free port 445 on Mac or Windows

If the host already serves SMB and you can give up its existing shares,
turn off its SMB server. The computer can still connect to SMB shares
hosted elsewhere.

- **macOS** — Turn off **File Sharing** under **System Settings → General →
  Sharing**. Check for a listener with `sudo lsof -nP -iTCP:445 -sTCP:LISTEN`.
  In Docker Desktop, check **Settings → Advanced → Allow privileged port
  forwarding to external machines** if Docker rejects the LAN port mapping.
  ROM Share reads and uploads have been verified on Docker Desktop for Mac.
  [Apple File Sharing settings](https://support.apple.com/guide/mac-help/set-up-file-sharing-on-mac-mh17131/mac) ·
  [Docker Desktop port permissions](https://docs.docker.com/desktop/setup/install/mac-permission-requirements/#binding-privileged-ports)
- **Windows** — If Windows owns the port, disable the unused **Server**
  service (`LanmanServer`). If port 445 is still listening, restart Windows
  and check again with
  `Get-NetTCPConnection -LocalPort 445 -State Listen -ErrorAction SilentlyContinue`.
  A firewall rule can block incoming SMB while the port remains in use.
  Use Linux containers in Docker Desktop. Windows hosting still needs an
  end-to-end ROM Share test, including FUSE access and LAN port publishing.
  [Microsoft SMB Server guidance](https://learn.microsoft.com/en-us/windows-server/storage/file-server/smb-secure-traffic#disable-smb-server-if-unused) ·
  [Docker Desktop on Windows](https://docs.docker.com/desktop/features/wsl/)

### Keep the host's existing SMB shares

Give Tater Tube a separate LAN IP. Both addresses can then use TCP 445.

- **Unraid or native Linux** — On Unraid, select **Custom: br0** and give the
  container an unused fixed LAN IP. On other Linux hosts, use a Docker
  macvlan or ipvlan network attached to the LAN.
  [Unraid custom networking](https://docs.unraid.net/unraid-os/using-unraid-to/run-docker-containers/managing-and-customizing-containers/) ·
  [Docker macvlan and ipvlan](https://docs.docker.com/engine/network/drivers/macvlan/)
- **Mac or Windows** — Use a Linux VM with bridged networking. Select
  **Bridged** on Mac or an **External** switch in Hyper-V. Make the ROM folder
  available inside the VM, then install Docker and run Tater Tube there.
  Publish TCP 445 on the VM's LAN address and use that address to connect
  to the share.
  [Parallels bridged networking](https://kb.parallels.com/en/4948) ·
  [Hyper-V external switches](https://learn.microsoft.com/en-us/windows-server/virtualization/hyper-v/get-started/create-a-virtual-switch-for-hyper-v-virtual-machines)

## GPU Access

The image includes the supported FFmpeg build. Software transcoding needs no
extra container options.

For NVIDIA NVENC:

```bash
docker run ... \
  --gpus all \
  -e NVIDIA_DRIVER_CAPABILITIES=all \
  ghcr.io/tatertotterson/tater-tube-server:latest
```

For AMD VAAPI or Intel Quick Sync/VAAPI:

```bash
docker run ... \
  --device /dev/dri:/dev/dri \
  ghcr.io/tatertotterson/tater-tube-server:latest
```

After the container starts, open `Configuration -> Hardware Transcoding`, run
**Auto Detect**, confirm the encoder is **Ready**, and select **Save**. The
image automatically grants its service user the mapped DRM device groups for
AMD and Intel hosts.

## Date and Time

The container uses the Docker host's clock. Keep time synchronization enabled
on the host. The optional `TZ` environment variable changes the displayed time
zone but cannot correct an inaccurate host clock.

## Build Locally

From the repository root:

```bash
docker build -f docker/Dockerfile -t tater-tube-server:dev .
```
